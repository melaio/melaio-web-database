package s3c

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestPartSize(t *testing.T) {
	for _, size := range []int64{1, MultipartMin + 1, 1 << 30, 160 << 30, 5 << 40} {
		ps := PartSize(size)
		if parts := (size + ps - 1) / ps; ps < MultipartMin || ps%(1<<20) != 0 || parts > maxParts {
			t.Fatalf("PartSize(%d) = %d: %d parts", size, ps, parts)
		}
	}
	if ps := PartSize(1 << 30); ps != MultipartMin {
		t.Fatalf("a 1 GB file goes in 16 MB parts, got %d", ps)
	}
}

// US-P89.2.2 AC1: a folder's structure is kept as prefixes; links and empty folders add nothing.
func TestPlanUpload(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "x.txt"), []byte("x"))
	writeFile(t, filepath.Join(dir, "docs", "a.md"), []byte("aa"))
	writeFile(t, filepath.Join(dir, "docs", "img", "b.png"), []byte("bbb"))
	if err := os.MkdirAll(filepath.Join(dir, "docs", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "x.txt"), filepath.Join(dir, "docs", "link")); err != nil {
		t.Logf("no symlink here: %v", err)
	}
	ups, err := PlanUpload([]string{filepath.Join(dir, "x.txt"), filepath.Join(dir, "docs")}, "")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, u := range ups {
		got[u.Key] = u.Size
	}
	if want := map[string]int64{"x.txt": 1, "docs/a.md": 2, "docs/img/b.png": 3}; !maps.Equal(got, want) {
		t.Fatalf("planned %v, want %v", got, want)
	}
	ups, err = PlanUpload([]string{filepath.Join(dir, "x.txt")}, "a/b")
	if err != nil || len(ups) != 1 || ups[0].Key != "a/b/x.txt" {
		t.Fatalf("into a/b: %+v, %v", ups, err)
	}
	if _, err := PlanUpload([]string{filepath.Join(dir, "gone.txt")}, ""); err == nil {
		t.Fatal("a missing file must fail the plan")
	}
}

// US-P89.2.2 AC1 on a real MinIO: a file and a whole folder go up, the folder's structure kept as prefixes; a file
// over 16 MB goes in parts (its ETag ends in -<parts>), one of exactly 16 MB in one PutObject; what went up is what
// was on disk; progress adds up to every byte. MinIO: MELAIO_S3_MINIO, or one started in Docker (see TestMinIOBrowse).
func TestMinIOUpload(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	dir := t.TempDir()
	files := map[string][]byte{
		"note.txt":         []byte("hello s3\n"),
		"site/index.html":  []byte("<h1>hi</h1>\n"),
		"site/css/app.css": []byte("h1{color:red}\n"),
		"edge.bin":         pattern(MultipartMin),               // exactly 16 MB: still one PutObject
		"big.bin":          pattern(MultipartMin + 5<<20 + 123), // over 16 MB: 2 parts
	}
	var total int64
	for rel, b := range files {
		writeFile(t, filepath.Join(dir, filepath.FromSlash(rel)), b)
		total += int64(len(b))
	}
	ups, err := PlanUpload([]string{filepath.Join(dir, "note.txt"), filepath.Join(dir, "site"), filepath.Join(dir, "edge.bin"), filepath.Join(dir, "big.bin")}, "in")
	if err != nil {
		t.Fatal(err)
	}
	if len(ups) != len(files) {
		t.Fatalf("planned %d uploads, want %d: %+v", len(ups), len(files), ups)
	}
	var sent atomic.Int64
	for _, u := range ups {
		b, ok := files[strings.TrimPrefix(u.Key, "in/")]
		if !ok || u.Size != int64(len(b)) {
			t.Fatalf("unexpected upload %+v", u)
		}
		parts, err := cl.UploadFile(ctx, bucket, u.Key, u.Path, func(n int64) { sent.Add(n) })
		if err != nil {
			t.Fatalf("upload %s: %v", u.Key, err)
		}
		want := 0
		if len(b) > MultipartMin {
			want = int((int64(len(b)) + MultipartMin - 1) / MultipartMin)
		}
		if parts != want {
			t.Fatalf("%s (%d bytes): %d parts, want %d", u.Key, len(b), parts, want)
		}
		t.Logf("AC1: %s ← %s, %d bytes, %d parts", u.Key, filepath.Base(u.Path), u.Size, parts)
	}
	if sent.Load() != total {
		t.Fatalf("progress counted %d bytes, want %d", sent.Load(), total)
	}

	// The folder's structure is there as prefixes.
	top, err := cl.ListObjects(ctx, bucket, "in/", "", PageSize)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(top.Prefixes, []string{"in/site/"}) || !slices.Equal(keysOf(top.Objects), []string{"in/big.bin", "in/edge.bin", "in/note.txt"}) {
		t.Fatalf("in/: folders %v, objects %v", top.Prefixes, keysOf(top.Objects))
	}
	site, err := cl.ListObjects(ctx, bucket, "in/site/", "", PageSize)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(site.Prefixes, []string{"in/site/css/"}) || !slices.Equal(keysOf(site.Objects), []string{"in/site/index.html"}) {
		t.Fatalf("in/site/: folders %v, objects %v", site.Prefixes, keysOf(site.Objects))
	}

	// What went up is what was on disk; only the file over 16 MB went in parts.
	for rel, b := range files {
		key := "in/" + rel
		h, err := cl.HeadObject(ctx, bucket, key)
		if err != nil {
			t.Fatalf("head %s: %v", key, err)
		}
		if h.Size != int64(len(b)) || strings.Contains(h.ETag, "-") != (len(b) > MultipartMin) {
			t.Fatalf("%s: size %d, ETag %s", key, h.Size, h.ETag)
		}
		out, err := cl.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
		if err != nil {
			t.Fatalf("get %s: %v", key, err)
		}
		sum := sha256.New()
		_, err = io.Copy(sum, out.Body)
		out.Body.Close()
		want := sha256.Sum256(b)
		if err != nil || !bytes.Equal(sum.Sum(nil), want[:]) {
			t.Fatalf("%s: what came back isn't what went up (%v)", key, err)
		}
		t.Logf("AC1: %s %d bytes, ETag %s, content-type %s, sha256 matches", key, h.Size, h.ETag, h.ContentType)
	}
	if h, _ := cl.HeadObject(ctx, bucket, "in/site/index.html"); !strings.HasPrefix(h.ContentType, "text/html") {
		t.Fatalf("index.html went up as %q", h.ContentType)
	}
}

// US-P89.2.2 AC2 on a real MinIO: one object, several objects, and a whole prefix go into the chosen folder, the
// prefix's structure kept as folders; a name already there is kept (the download gets " (1)"); folder markers are
// skipped; progress adds up to every byte; nothing is left under a temporary name.
func TestMinIODownload(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	objs := map[string][]byte{
		"a.txt":          []byte("alpha\n"),
		"b.bin":          pattern(3 << 20),
		"docs/readme.md": []byte("# docs\n"),
		"docs/img/x.png": pattern(1000),
		"docs/img/":      {}, // a folder marker
		"other/c.txt":    []byte("c"),
	}
	for k, b := range objs {
		if _, err := cl.S3.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(k), Body: bytes.NewReader(b)}); err != nil {
			t.Fatalf("put %s: %v", k, err)
		}
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.txt"), []byte("already here"))
	var got, want atomic.Int64
	get := func(keys ...string) []string {
		plan, err := cl.PlanDownload(ctx, bucket, keys, dir)
		if err != nil {
			t.Fatalf("plan %v: %v", keys, err)
		}
		var rels []string
		for _, d := range plan {
			if err := cl.DownloadFile(ctx, bucket, d.Key, d.Path, func(n int64) { got.Add(n) }); err != nil {
				t.Fatalf("download %s: %v", d.Key, err)
			}
			b, err := os.ReadFile(d.Path)
			if err != nil || !bytes.Equal(b, objs[d.Key]) || d.Size != int64(len(b)) {
				t.Fatalf("%s → %s: %d bytes on disk (want %d), %v", d.Key, d.Path, len(b), len(objs[d.Key]), err)
			}
			want.Add(d.Size)
			rel, _ := filepath.Rel(dir, d.Path)
			rels = append(rels, filepath.ToSlash(rel))
		}
		slices.Sort(rels)
		t.Logf("AC2: %v → %v", keys, rels)
		return rels
	}
	if r := get("b.bin"); !slices.Equal(r, []string{"b.bin"}) {
		t.Fatalf("one object: %v", r)
	}
	if r := get("a.txt", "other/c.txt"); !slices.Equal(r, []string{"a (1).txt", "c.txt"}) {
		t.Fatalf("several objects: %v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "already here" {
		t.Fatalf("the file already there was replaced: %q", b)
	}
	if r := get("docs/"); !slices.Equal(r, []string{"docs/img/x.png", "docs/readme.md"}) {
		t.Fatalf("a whole prefix: %v", r)
	}
	if got.Load() != want.Load() {
		t.Fatalf("progress counted %d bytes, want %d", got.Load(), want.Load())
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".part") {
			t.Errorf("a temporary file is left: %s", p)
		}
		return nil
	})
}

// US-P89.2.2 AC3 on a real MinIO: cancelling a multipart upload mid-way aborts it — MinIO listed it unfinished while
// it ran and lists nothing after (AbortMultipartUpload), and no object is there; cancelling a download leaves nothing
// under the real name and no temporary ".part" file.
func TestMinIOCancel(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	dir := t.TempDir()
	big := filepath.Join(dir, "big.bin")
	size := int64(3 * MultipartMin) // 48 MB: 3 parts
	writeFile(t, big, pattern(int(size)))
	const key = "up/big.bin"
	unfinished := func() (int, error) {
		l, err := cl.S3.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{Bucket: aws.String(bucket), Prefix: aws.String(key)})
		if err != nil {
			return 0, err
		}
		return len(l.Uploads), nil
	}

	uctx, cancel := context.WithCancel(ctx)
	var sent, at atomic.Int64
	var during atomic.Int32
	var duringErr atomic.Value
	var once sync.Once
	during.Store(-1)
	_, err := cl.UploadFile(uctx, bucket, key, big, func(n int64) {
		if sent.Add(n) > MultipartMin+(1<<20) { // in part 2: part 1 is up
			once.Do(func() {
				n, err := unfinished()
				if err != nil {
					duringErr.Store(err.Error())
				}
				during.Store(int32(n))
				at.Store(sent.Load())
				cancel()
			})
		}
	})
	cancel()
	if err == nil {
		t.Fatal("a cancelled upload must fail")
	}
	if e, _ := duringErr.Load().(string); e != "" {
		t.Fatalf("list unfinished uploads while it ran: %s", e)
	}
	if during.Load() != 1 {
		t.Fatalf("while it ran MinIO listed %d unfinished uploads of %s, want 1", during.Load(), key)
	}
	after, lerr := unfinished()
	if lerr != nil {
		t.Fatal(lerr)
	}
	if after != 0 {
		t.Fatalf("after the cancel %d unfinished uploads remain: AbortMultipartUpload wasn't called", after)
	}
	if _, herr := cl.HeadObject(ctx, bucket, key); herr == nil {
		t.Fatal("the cancelled upload left an object")
	}
	t.Logf("AC3: upload of %d bytes cancelled at %d bytes (%v): %d unfinished upload while it ran, %d after, no object", size, at.Load(), err, during.Load(), after)

	const dkey = "down/big.bin"
	dsize := 32 << 20
	if _, err := cl.S3.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(dkey), Body: bytes.NewReader(pattern(dsize))}); err != nil {
		t.Fatalf("put %s: %v", dkey, err)
	}
	out := t.TempDir()
	dst := filepath.Join(out, "big.bin")
	dctx, dcancel := context.WithCancel(ctx)
	var got atomic.Int64
	err = cl.DownloadFile(dctx, bucket, dkey, dst, func(n int64) {
		if got.Add(n) > 1<<20 {
			dcancel()
		}
	})
	dcancel()
	if err == nil {
		t.Fatal("a cancelled download must fail")
	}
	if got.Load() >= int64(dsize) {
		t.Fatalf("the download went to the end (%d bytes) before the cancel", got.Load())
	}
	if _, serr := os.Lstat(dst); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("a cancelled download left %s (%v)", dst, serr)
	}
	left, rerr := os.ReadDir(out)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if len(left) != 0 {
		t.Fatalf("a cancelled download left %d files, e.g. %s", len(left), left[0].Name())
	}
	t.Logf("AC3: download of %d bytes cancelled at %d bytes (%v): no %s, no .part, the folder is empty", dsize, got.Load(), err, filepath.Base(dst))
}

// US-P89.2.2 AC4 on a real MinIO: ExistingKeys finds the objects an upload would replace — by HeadObject for a few
// keys, by one listing for many — and nothing for new names.
func TestMinIOExistingKeys(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	put := func(k string) {
		if _, err := cl.S3.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(k), Body: bytes.NewReader([]byte(k))}); err != nil {
			t.Fatalf("put %s: %v", k, err)
		}
	}
	put("a.txt")
	put("site/index.html")
	for i := 0; i < 80; i += 2 {
		put(fmt.Sprintf("many/f%03d.txt", i))
	}
	few, err := cl.ExistingKeys(ctx, bucket, []string{"a.txt", "b.txt", "site/index.html", "site/new.css"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(few, []string{"a.txt", "site/index.html"}) {
		t.Fatalf("4 keys (HeadObject each): %v, want [a.txt site/index.html]", few)
	}
	var keys, want []string
	for i := 0; i < 80; i++ {
		k := fmt.Sprintf("many/f%03d.txt", i)
		keys = append(keys, k)
		if i%2 == 0 {
			want = append(want, k)
		}
	}
	many, err := cl.ExistingKeys(ctx, bucket, keys)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(many)
	if !slices.Equal(many, want) {
		t.Fatalf("80 keys (one listing): %d found, want %d", len(many), len(want))
	}
	none, err := cl.ExistingKeys(ctx, bucket, []string{"new/x.txt"})
	if err != nil || len(none) != 0 {
		t.Fatalf("a new name: %v, %v", none, err)
	}
	t.Logf("AC4: 4 keys → %v (HeadObject); 80 keys → %d already there, %s…%s (one listing); a new name → none", few, len(many), many[0], many[len(many)-1])
}

// US-P89.2.2 AC5 (NFR-P89.3) on a real MinIO: a 1 GB file goes up (64 parts of 16 MB) and comes back down while the
// process's memory, as runtime.MemStats says, grows by no more than 64 MB: Sys (all the runtime took from the OS,
// which it hardly gives back, so its peak is the most the process held) and HeapInuse, sampled every 20 ms, against
// a baseline taken after a GC. What comes back is what went up (SHA-256, both hashed as streams). Needs Docker and
// ~1 GB of temp space; skipped in -short.
func TestMinIOMemory1GB(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	const size = 1 << 30
	const limit = 64 << 20
	dir := t.TempDir()
	src := filepath.Join(dir, "1gb.bin")
	want := writeBig(t, src, size)
	watch := func(what string, run func() error) {
		runtime.GC()
		var base runtime.MemStats
		runtime.ReadMemStats(&base)
		var mu sync.Mutex
		topSys, topHeap := base.Sys, base.HeapInuse
		stop, done := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(done)
			tk := time.NewTicker(20 * time.Millisecond)
			defer tk.Stop()
			var m runtime.MemStats
			for {
				runtime.ReadMemStats(&m)
				mu.Lock()
				topSys, topHeap = max(topSys, m.Sys), max(topHeap, m.HeapInuse)
				mu.Unlock()
				select {
				case <-stop:
					return
				case <-tk.C:
				}
			}
		}()
		began := time.Now()
		err := run()
		took := time.Since(began)
		close(stop)
		<-done
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		sys, heap := topSys-base.Sys, topHeap-base.HeapInuse
		const mb = float64(1 << 20)
		t.Logf("AC5: %s 1 GB in %s (%.0f MB/s): Sys %.1f → %.1f MB (+%.1f MB), HeapInuse %.1f → peak %.1f MB (+%.1f MB); limit +64 MB",
			what, took.Round(time.Millisecond), float64(size)/mb/took.Seconds(), float64(base.Sys)/mb, float64(topSys)/mb, float64(sys)/mb,
			float64(base.HeapInuse)/mb, float64(topHeap)/mb, float64(heap)/mb)
		if sys > limit || heap > limit {
			t.Fatalf("%s: memory grew by %.1f MB (Sys) / %.1f MB (HeapInuse), over 64 MB", what, float64(sys)/mb, float64(heap)/mb)
		}
	}
	const key = "big/1gb.bin"
	watch("upload", func() error {
		parts, err := cl.UploadFile(ctx, bucket, key, src, nil)
		if err == nil && parts != size/MultipartMin {
			err = fmt.Errorf("went in %d parts, want %d", parts, size/MultipartMin)
		}
		return err
	})
	if err := os.Remove(src); err != nil { // room for the download
		t.Fatal(err)
	}
	back := filepath.Join(dir, "back.bin")
	watch("download", func() error { return cl.DownloadFile(ctx, bucket, key, back, nil) })
	f, err := os.Open(back)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil || n != size || !bytes.Equal(h.Sum(nil), want) {
		t.Fatalf("what came back (%d bytes, %v) isn't what went up", n, err)
	}
	t.Logf("AC5: %s: %d bytes back, sha256 matches", key, n)
}

// writeBig writes size bytes of a pattern to name, 1 MB at a time, and returns their SHA-256.
func writeBig(t *testing.T, name string, size int) []byte {
	t.Helper()
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for off := 0; off < size; off += len(buf) {
		for i := range buf {
			buf[i] = byte((off+i)*131 + (off+i)>>13)
		}
		if _, err := f.Write(buf); err != nil {
			t.Fatal(err)
		}
		h.Write(buf)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return h.Sum(nil)
}

// minioBucket: a client of the MinIO the tests use (MELAIO_S3_MINIO, or one started in Docker) and a new bucket on
// it, emptied and dropped at the end.
func minioBucket(t *testing.T) (context.Context, *Client, string) {
	t.Helper()
	ep, key, secret := os.Getenv("MELAIO_S3_MINIO"), envOr("MELAIO_S3_MINIO_KEY", "minioadmin"), envOr("MELAIO_S3_MINIO_SECRET", "minioadmin")
	if ep == "" {
		ep, key, secret = minio(t)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	t.Cleanup(cancel)
	cl, err := New(ctx, Config{Endpoint: ep, Region: DefaultRegion, PathStyle: true, AccessKey: key, SecretKey: secret})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	bucket := fmt.Sprintf("melaio-p89-up-%d", time.Now().UnixNano())
	if _, err := cl.S3.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	t.Cleanup(func() { emptyBucket(cl, bucket) })
	return ctx, cl, bucket
}

// emptyBucket deletes a test bucket's objects and unfinished uploads, then the bucket.
func emptyBucket(cl *Client, bucket string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	p := s3.NewListObjectsV2Paginator(cl.S3, &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			break
		}
		for _, o := range page.Contents {
			_, _ = cl.S3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: o.Key})
		}
	}
	if l, err := cl.S3.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{Bucket: aws.String(bucket)}); err == nil {
		for _, u := range l.Uploads {
			_, _ = cl.S3.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: aws.String(bucket), Key: u.Key, UploadId: u.UploadId})
		}
	}
	_, _ = cl.S3.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
}

func writeFile(t *testing.T, name string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// pattern: n bytes that differ along the way (a part sent twice or out of order would show).
func pattern(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*131 + i>>13)
	}
	return b
}

func keysOf(objs []Object) []string {
	out := make([]string, len(objs))
	for i, o := range objs {
		out[i] = o.Key
	}
	return out
}
