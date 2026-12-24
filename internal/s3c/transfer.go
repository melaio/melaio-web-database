package s3c

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// Uploads and downloads (US-P89.2.2): a file streams from where it is on disk, a
// part at a time, and an object streams to disk — never whole in memory (NFR-P89.3).

// MultipartMin: a file larger than this (16 MB) goes up in parts (a multipart upload); one up to it, in one PutObject.
const MultipartMin = 16 << 20

// maxParts is the most parts one multipart upload takes (S3's limit).
const maxParts = 10000

// PartSize is the size of each part of a size-byte upload: 16 MB, or more (a whole number of MB) when 10,000 parts
// of 16 MB wouldn't hold it.
func PartSize(size int64) int64 {
	ps := int64(MultipartMin)
	if size > ps*maxParts {
		ps = (size + maxParts - 1) / maxParts
		ps = (ps + 1<<20 - 1) &^ (1<<20 - 1)
	}
	return ps
}

// Upload is one file to put: where it is on this Mac, the key it goes to, its size.
type Upload struct {
	Path string `json:"path"`
	Key  string `json:"key"`
	Size int64  `json:"size"`
}

// PlanUpload says what uploading paths (files and folders on this Mac) into prefix puts where: a file goes to
// prefix + its name; a folder's files to prefix + the folder's name + their path inside it, so its structure is kept
// as prefixes. What isn't a regular file inside a folder (links, sockets…) is left out; an empty folder adds nothing.
func PlanUpload(paths []string, prefix string) ([]Upload, error) {
	if prefix != "" && !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	var out []Upload
	for _, p := range paths {
		p = filepath.Clean(p)
		st, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("%s isn't there anymore", filepath.Base(p))
		}
		if !st.IsDir() {
			if !st.Mode().IsRegular() {
				return nil, fmt.Errorf("%s isn't a file", filepath.Base(p))
			}
			out = append(out, Upload{Path: p, Key: prefix + filepath.Base(p), Size: st.Size()})
			continue
		}
		base := prefix + filepath.Base(p) + "/"
		err = filepath.WalkDir(p, func(f string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(p, f)
			if err != nil {
				return err
			}
			out = append(out, Upload{Path: f, Key: base + filepath.ToSlash(rel), Size: info.Size()})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// headMax: up to this many keys, ExistingKeys asks HeadObject for each; more are looked up in one listing.
const headMax = 64

// ExistingKeys says which of keys are objects in bucket already — what an upload would replace (US-P89.2.2 AC4: the
// screen asks before). A few keys get a HeadObject each; many are looked up in one listing under their common prefix.
func (c *Client) ExistingKeys(ctx context.Context, bucket string, keys []string) ([]string, error) {
	var out []string
	if len(keys) <= headMax {
		for _, k := range keys {
			_, err := c.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(k)})
			if err == nil {
				out = append(out, k)
				continue
			}
			var e *Error
			if err = c.Explain(err); errors.As(err, &e) && e.Kind == KindNotFound {
				continue
			}
			return nil, err
		}
		return out, nil
	}
	want := make(map[string]bool, len(keys))
	pre := keys[0]
	for _, k := range keys {
		want[k] = true
		for !strings.HasPrefix(k, pre) {
			pre = pre[:len(pre)-1]
		}
	}
	pg := s3.NewListObjectsV2Paginator(c.S3, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(pre)})
	for pg.HasMorePages() {
		page, err := pg.NextPage(ctx)
		if err != nil {
			return nil, c.Explain(err)
		}
		for _, o := range page.Contents {
			if k := aws.ToString(o.Key); want[k] {
				out = append(out, k)
			}
		}
	}
	return out, nil
}

// Progress is told how many more bytes went up — a negative count when a part is read again (the SDK reads a part
// to sign it, then to send it, and again on a retry).
type Progress func(n int64)

// counted is a part of a file as a request body: what is read is told to add, and taken back when the SDK rewinds it.
type counted struct {
	r   *io.SectionReader
	n   int64 // counted since the last rewind
	add Progress
}

func (c *counted) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 {
		c.n += int64(n)
		c.add(int64(n))
	}
	return n, err
}

func (c *counted) Seek(off int64, whence int) (int64, error) {
	pos, err := c.r.Seek(off, whence)
	if err == nil && pos == 0 && c.n > 0 {
		c.add(-c.n)
		c.n = 0
	}
	return pos, err
}

// UploadFile puts the file at file as bucket/key: in one PutObject up to MultipartMin, in parts above it. parts: how
// many parts it went in (0: one PutObject). An unfinished multipart upload is aborted, its parts dropped.
func (c *Client) UploadFile(ctx context.Context, bucket, key, file string, progress Progress) (parts int, err error) {
	if progress == nil {
		progress = func(int64) {}
	}
	f, err := os.Open(file)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !st.Mode().IsRegular() {
		return 0, fmt.Errorf("%s isn't a file", filepath.Base(file))
	}
	size := st.Size()
	ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(file)))
	if size > MultipartMin {
		return c.putParts(ctx, bucket, key, f, size, ct, progress)
	}
	in := &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), ContentLength: aws.Int64(size),
		Body: &counted{r: io.NewSectionReader(f, 0, size), add: progress}}
	if ct != "" {
		in.ContentType = aws.String(ct)
	}
	_, err = c.S3.PutObject(ctx, in)
	return 0, c.Explain(err)
}

// putParts uploads f in PartSize parts, one after the other, each read from the file as it is sent.
func (c *Client) putParts(ctx context.Context, bucket, key string, f *os.File, size int64, ct string, progress Progress) (int, error) {
	in := &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(key), ChecksumAlgorithm: types.ChecksumAlgorithmCrc32}
	if ct != "" {
		in.ContentType = aws.String(ct)
	}
	up, err := c.S3.CreateMultipartUpload(ctx, in)
	if err != nil {
		return 0, c.Explain(err)
	}
	ps := PartSize(size)
	var done []types.CompletedPart
	for n, off := int32(1), int64(0); off < size; n, off = n+1, off+ps {
		l := min(ps, size-off)
		r, err := c.S3.UploadPart(ctx, &s3.UploadPartInput{Bucket: in.Bucket, Key: in.Key, UploadId: up.UploadId, PartNumber: aws.Int32(n),
			Body: &counted{r: io.NewSectionReader(f, off, l), add: progress}, ContentLength: aws.Int64(l), ChecksumAlgorithm: types.ChecksumAlgorithmCrc32})
		if err != nil {
			c.abortUpload(ctx, bucket, key, up.UploadId)
			return 0, c.Explain(err)
		}
		done = append(done, types.CompletedPart{PartNumber: aws.Int32(n), ETag: r.ETag, ChecksumCRC32: r.ChecksumCRC32})
	}
	_, err = c.S3.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: in.Bucket, Key: in.Key, UploadId: up.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: done}})
	if err != nil {
		c.abortUpload(ctx, bucket, key, up.UploadId)
		return 0, c.Explain(err)
	}
	return len(done), nil
}

// Download is one object to get: its key, where it goes on this Mac, its size.
type Download struct {
	Key  string `json:"key"`
	Path string `json:"path"`
	Size int64  `json:"size"`
}

// PlanDownload says where getting keys into dir puts each object: an object goes to dir/<its name>; a prefix (a key
// ending in "/") brings every object under it, to dir/<the prefix's last folder>/<their path under the prefix>. A
// name already in dir gets " (1)", " (2)"…: nothing on this Mac is replaced. Folder markers (keys ending in "/")
// hold nothing to get; a key whose path would leave its folder ("..") is refused. With dir "" the paths are relative
// (a zip's names) and nothing on disk is looked at.
func (c *Client) PlanDownload(ctx context.Context, bucket string, keys []string, dir string) ([]Download, error) {
	var out []Download
	taken := map[string]bool{}
	top := func(name string) (string, error) {
		if !filepath.IsLocal(name) {
			return "", fmt.Errorf("%q can't be saved under that name", name)
		}
		p := freePath(filepath.Join(dir, name), taken, dir != "")
		taken[p] = true
		return p, nil
	}
	for _, k := range keys {
		if k == "" || k == "/" {
			return nil, errors.New("not something to download")
		}
		if !strings.HasSuffix(k, "/") {
			h, err := c.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(k)})
			if err != nil {
				return nil, c.Explain(err)
			}
			p, err := top(path.Base(k))
			if err != nil {
				return nil, err
			}
			out = append(out, Download{Key: k, Path: p, Size: aws.ToInt64(h.ContentLength)})
			continue
		}
		root, err := top(path.Base(strings.TrimSuffix(k, "/")))
		if err != nil {
			return nil, err
		}
		pg := s3.NewListObjectsV2Paginator(c.S3, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(k)})
		for pg.HasMorePages() {
			page, err := pg.NextPage(ctx)
			if err != nil {
				return nil, c.Explain(err)
			}
			for _, o := range page.Contents {
				key := aws.ToString(o.Key)
				rel := strings.TrimPrefix(key, k)
				if rel == "" || strings.HasSuffix(rel, "/") {
					continue // a folder marker
				}
				local := filepath.FromSlash(rel)
				if !filepath.IsLocal(local) {
					return nil, fmt.Errorf("%s can't be saved: its name leaves the folder", key)
				}
				out = append(out, Download{Key: key, Path: filepath.Join(root, local), Size: aws.ToInt64(o.Size)})
			}
		}
	}
	return out, nil
}

// freePath is p, or p with " (1)", " (2)"… before its extension when p is taken or, with onDisk, on disk already.
func freePath(p string, taken map[string]bool, onDisk bool) string {
	ext := filepath.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	free := func(p string) bool {
		if taken[p] {
			return false
		}
		if !onDisk {
			return true
		}
		_, err := os.Lstat(p)
		return errors.Is(err, fs.ErrNotExist)
	}
	for n := 1; ; n++ {
		if free(p) {
			return p
		}
		p = fmt.Sprintf("%s (%d)%s", stem, n, ext)
	}
}

// WriteObject streams bucket/key to w (never whole in memory). Nothing is written when the object can't be opened.
func (c *Client) WriteObject(ctx context.Context, w io.Writer, bucket, key string) error {
	out, err := c.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return c.Explain(err)
	}
	defer out.Body.Close()
	_, err = io.Copy(w, out.Body)
	return c.Explain(err)
}

// WriteZip streams items to w as a zip, each under its Path (PlanDownload with dir ""), stored as they are: what is
// big in a bucket is mostly compressed already. Nothing is written when the first object can't be opened; after any
// error the zip is left without its end, so it never passes for a whole one.
func (c *Client) WriteZip(ctx context.Context, w io.Writer, bucket string, items []Download) error {
	zw := zip.NewWriter(w)
	add := func(d Download) error {
		out, err := c.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(d.Key)})
		if err != nil {
			return c.Explain(err)
		}
		defer out.Body.Close()
		f, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(d.Path), Method: zip.Store, Modified: aws.ToTime(out.LastModified)})
		if err != nil {
			return err
		}
		_, err = io.Copy(f, out.Body)
		return c.Explain(err)
	}
	for _, d := range items {
		if err := add(d); err != nil {
			return err
		}
	}
	return zw.Close()
}

// DownloadFile gets bucket/key into the file dst, streamed (never whole in memory). It is written under a temporary
// name next to dst and renamed only once it is whole: a failed or cancelled download leaves nothing under dst's name.
func (c *Client) DownloadFile(ctx context.Context, bucket, key, dst string, progress Progress) error {
	if progress == nil {
		progress = func(int64) {}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := c.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return c.Explain(err)
	}
	defer out.Body.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), "."+filepath.Base(dst)+".*.part")
	if err != nil {
		return err
	}
	_, err = io.Copy(tmp, &reading{r: out.Body, add: progress})
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return c.Explain(err)
	}
	if err := os.Rename(tmp.Name(), dst); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}

// reading tells add what is read from r.
type reading struct {
	r   io.Reader
	add Progress
}

func (r *reading) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if n > 0 {
		r.add(int64(n))
	}
	return n, err
}

// abortUpload drops an unfinished multipart upload's parts — on a context of its own, so a cancelled transfer's
// upload is aborted too.
func (c *Client) abortUpload(ctx context.Context, bucket, key string, id *string) {
	actx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	_, _ = c.S3.AbortMultipartUpload(actx, &s3.AbortMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(key), UploadId: id})
}
