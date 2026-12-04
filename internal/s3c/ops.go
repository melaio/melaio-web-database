package s3c

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// Changing a bucket (US-P89.2.3): deleting objects in batches of 1,000, copying
// and moving objects and prefixes (a multipart copy above 5 GB), renaming one
// object, folder markers, and buckets. Nothing here logs a secret.

// DeleteMax is the most keys one DeleteObjects call takes: S3's limit.
const DeleteMax = 1000

// copyPartMin: a copy above this size goes in parts (CopyObject's 5 GB limit).
// It is a variable so a test can lower it and prove the multipart path, which
// would otherwise need a 5 GB object.
var copyPartMin int64 = 5 << 30

// PlanDelete is what deleting keys would delete: an object as itself, a prefix
// (a key ending in /) with every object under it. Duplicates are dropped; the
// list is sorted, so the screen can say how many objects it is (AC1).
func (c *Client) PlanDelete(ctx context.Context, bucket string, keys []string) ([]string, error) {
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		return nil, errors.New(`choose a bucket`)
	}
	if len(keys) == 0 {
		return nil, errors.New(`nothing to delete`)
	}
	seen := map[string]bool{}
	var out []string
	add := func(k string) {
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for _, k := range keys {
		if !strings.HasSuffix(k, "/") {
			add(k)
			continue
		}
		pg := s3.NewListObjectsV2Paginator(c.S3, &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(k)})
		for pg.HasMorePages() {
			page, err := pg.NextPage(ctx)
			if err != nil {
				return nil, c.Explain(err)
			}
			for _, o := range page.Contents {
				add(aws.ToString(o.Key))
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

// DeleteObjects deletes keys from bucket, DeleteMax at a time, and says what the
// service refused: S3 answers 200 even when some keys failed (AC1).
func (c *Client) DeleteObjects(ctx context.Context, bucket string, keys []string) (int, error) {
	if len(keys) == 0 {
		return 0, nil
	}
	deleted := 0
	var failed []string
	var first error
	for start := 0; start < len(keys); start += DeleteMax {
		end := min(start+DeleteMax, len(keys))
		ids := make([]types.ObjectIdentifier, 0, end-start)
		for _, k := range keys[start:end] {
			ids = append(ids, types.ObjectIdentifier{Key: aws.String(k)})
		}
		r, err := c.S3.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: aws.String(bucket), Delete: &types.Delete{
			Objects: ids, Quiet: aws.Bool(false),
		}})
		if err != nil {
			return deleted, c.Explain(err)
		}
		deleted += len(ids) - len(r.Errors)
		for _, e := range r.Errors {
			failed = append(failed, aws.ToString(e.Key))
			if first == nil {
				first = fmt.Errorf(`%s: %s`, aws.ToString(e.Code), aws.ToString(e.Message))
			}
		}
	}
	if len(failed) > 0 {
		return deleted, fmt.Errorf(`%d of %d objects weren't deleted, starting with %s: %v`, len(failed), len(keys), failed[0], first)
	}
	return deleted, nil
}

// CopyTarget is where a copy or move puts what it takes.
type CopyTarget struct {
	Bucket string
	Prefix string
}

type copyItem struct{ src, dst string }

// copyPlan says where each object of keys goes: an object keeps its name under
// dst.Prefix; a prefix keeps its last folder's name and everything under it
// keeps its path below it. Two sources that would land on one key are refused
// rather than one silently replacing the other (AC2).
func (c *Client) copyPlan(ctx context.Context, srcBucket string, keys []string, dst CopyTarget) ([]copyItem, error) {
	if strings.TrimSpace(dst.Bucket) == "" {
		return nil, errors.New(`choose the bucket to copy to`)
	}
	pre := strings.TrimSpace(dst.Prefix)
	if pre != "" && !strings.HasSuffix(pre, "/") {
		pre += "/"
	}
	seen := map[string]string{}
	var out []copyItem
	add := func(src, d string) error {
		if srcBucket == dst.Bucket && src == d {
			return fmt.Errorf(`%s is already there — pick another name or prefix`, src)
		}
		if prev, ok := seen[d]; ok && prev != src {
			return fmt.Errorf(`%s and %s would both go to %s — pick another prefix`, prev, src, d)
		}
		seen[d] = src
		out = append(out, copyItem{src: src, dst: d})
		return nil
	}
	for _, k := range keys {
		if !strings.HasSuffix(k, "/") {
			if err := add(k, pre+path.Base(k)); err != nil {
				return nil, err
			}
			continue
		}
		dir := path.Base(strings.TrimSuffix(k, "/")) + "/"
		pg := s3.NewListObjectsV2Paginator(c.S3, &s3.ListObjectsV2Input{Bucket: aws.String(srcBucket), Prefix: aws.String(k)})
		for pg.HasMorePages() {
			page, err := pg.NextPage(ctx)
			if err != nil {
				return nil, c.Explain(err)
			}
			for _, o := range page.Contents {
				key := aws.ToString(o.Key)
				if err := add(key, pre+dir+strings.TrimPrefix(key, k)); err != nil {
					return nil, err
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].src < out[j].src })
	return out, nil
}

// CopyObjects copies keys (objects, and prefixes ending in / with everything
// under them) from srcBucket to dst; move deletes the sources once every copy is
// done. It returns how many objects were copied. An object over copyPartMin goes
// in parts (UploadPartCopy), so a 5 GB object never passes through memory (AC2).
func (c *Client) CopyObjects(ctx context.Context, srcBucket string, keys []string, dst CopyTarget, move bool) (int, error) {
	if len(keys) == 0 {
		return 0, errors.New(`nothing to copy`)
	}
	plan, err := c.copyPlan(ctx, srcBucket, keys, dst)
	if err != nil {
		return 0, err
	}
	if len(plan) == 0 {
		return 0, errors.New(`nothing to copy: the folders hold no objects`)
	}
	done := 0
	for _, it := range plan {
		if err := c.copyKey(ctx, srcBucket, it.src, dst.Bucket, it.dst); err != nil {
			return done, fmt.Errorf(`%s → %s: %w`, it.src, it.dst, err)
		}
		done++
	}
	if move {
		src := make([]string, len(plan))
		for i, it := range plan {
			src[i] = it.src
		}
		if _, err := c.DeleteObjects(ctx, srcBucket, src); err != nil {
			return done, fmt.Errorf(`copied to %s, but not every source was deleted: %w`, dst.Bucket, err)
		}
	}
	return done, nil
}

// copyKey copies one object (its content type, metadata and headers kept) to
// dstBucket/dstKey; above copyPartMin it is a multipart copy.
func (c *Client) copyKey(ctx context.Context, srcBucket, srcKey, dstBucket, dstKey string) error {
	if srcBucket == dstBucket && srcKey == dstKey {
		return errors.New(`that's where it already is`)
	}
	h, err := c.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(srcBucket), Key: aws.String(srcKey)})
	if err != nil {
		return c.Explain(err)
	}
	src := aws.String(copySource(srcBucket, srcKey))
	size := aws.ToInt64(h.ContentLength)
	if size <= copyPartMin {
		_, err := c.S3.CopyObject(ctx, &s3.CopyObjectInput{
			Bucket: aws.String(dstBucket), Key: aws.String(dstKey), CopySource: src,
		})
		return c.Explain(err)
	}
	up, err := c.S3.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(dstBucket), Key: aws.String(dstKey),
		ContentType: h.ContentType, Metadata: h.Metadata, CacheControl: h.CacheControl,
		ContentEncoding: h.ContentEncoding, ContentDisposition: h.ContentDisposition, ContentLanguage: h.ContentLanguage,
	})
	if err != nil {
		return c.Explain(err)
	}
	part := PartSize(size)
	var done []types.CompletedPart
	for n, off := int32(1), int64(0); off < size; n, off = n+1, off+part {
		end := min(off+part, size)
		r, err := c.S3.UploadPartCopy(ctx, &s3.UploadPartCopyInput{
			Bucket: aws.String(dstBucket), Key: aws.String(dstKey), UploadId: up.UploadId,
			PartNumber: aws.Int32(n), CopySource: src,
			CopySourceRange: aws.String(fmt.Sprintf(`bytes=%d-%d`, off, end-1)),
		})
		if err != nil {
			c.abortUpload(ctx, dstBucket, dstKey, up.UploadId)
			return c.Explain(err)
		}
		var etag *string
		if r.CopyPartResult != nil {
			etag = r.CopyPartResult.ETag
		}
		done = append(done, types.CompletedPart{PartNumber: aws.Int32(n), ETag: etag})
	}
	_, err = c.S3.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: aws.String(dstBucket), Key: aws.String(dstKey), UploadId: up.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: done},
	})
	if err != nil {
		c.abortUpload(ctx, dstBucket, dstKey, up.UploadId)
		return c.Explain(err)
	}
	return nil
}

// copySource is the x-amz-copy-source value: each segment of bucket/key URL-encoded, the "/" between them kept.
func copySource(bucket, key string) string {
	parts := strings.Split(bucket+"/"+key, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// RenameObject renames one object of bucket: copied to newKey (the full new key),
// then the old key deleted (AC3).
func (c *Client) RenameObject(ctx context.Context, bucket, oldKey, newKey string) error {
	oldKey, newKey = strings.TrimSpace(oldKey), strings.TrimSpace(newKey)
	if oldKey == "" || newKey == "" {
		return errors.New(`enter the new name`)
	}
	if oldKey == newKey {
		return errors.New(`that's the same name`)
	}
	if err := c.copyKey(ctx, bucket, oldKey, bucket, newKey); err != nil {
		return err
	}
	if _, err := c.DeleteObjects(ctx, bucket, []string{oldKey}); err != nil {
		return fmt.Errorf(`copied to %s, but the old object wasn't deleted: %w`, newKey, err)
	}
	return nil
}

// CreateFolder puts an empty object whose key ends in / — how S3 keeps a folder
// that holds nothing yet (AC3).
func (c *Client) CreateFolder(ctx context.Context, bucket, key string) (string, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return "", errors.New(`enter the folder's name`)
	}
	if !strings.HasSuffix(key, "/") {
		key += "/"
	}
	_, err := c.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader(``),
		ContentType: aws.String(`application/x-directory`),
	})
	if err != nil {
		return "", c.Explain(err)
	}
	return key, nil
}

// CreateBucket makes a bucket, in region when it isn't us-east-1 (AC4).
func (c *Client) CreateBucket(ctx context.Context, name, region string) (Bucket, error) {
	name, region = strings.TrimSpace(name), strings.TrimSpace(region)
	if err := checkBucketName(name); err != nil {
		return Bucket{}, err
	}
	in := &s3.CreateBucketInput{Bucket: aws.String(name)}
	if region != "" && region != "us-east-1" {
		in.CreateBucketConfiguration = &types.CreateBucketConfiguration{LocationConstraint: types.BucketLocationConstraint(region)}
	}
	if _, err := c.S3.CreateBucket(ctx, in); err != nil {
		return Bucket{}, c.Explain(err)
	}
	if region == "" {
		region = c.region
	}
	return Bucket{Name: name, Region: region, Created: time.Now().UTC().Format(time.RFC3339)}, nil
}

// checkBucketName says why name can't be a bucket name (S3's rules).
func checkBucketName(name string) error {
	if len(name) < 3 || len(name) > 63 {
		return errors.New(`a bucket name is 3 to 63 characters`)
	}
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' {
			continue
		}
		return fmt.Errorf(`a bucket name has only lower-case letters, digits, dots and hyphens — %q has %q`, name, r)
	}
	first, last := name[0], name[len(name)-1]
	if !(first >= 'a' && first <= 'z' || first >= '0' && first <= '9') || !(last >= 'a' && last <= 'z' || last >= '0' && last <= '9') {
		return errors.New(`a bucket name starts and ends with a letter or a digit`)
	}
	return nil
}

// DeleteBucket deletes an empty bucket. A bucket with objects is refused, in
// words that say nothing was deleted — its content is never removed for it (AC4).
func (c *Client) DeleteBucket(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New(`choose a bucket`)
	}
	if _, err := c.S3.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(name)}); err != nil {
		var api smithy.APIError
		if errors.As(err, &api) {
			switch api.ErrorCode() {
			case "BucketNotEmpty", "XMinioBucketNotEmpty", "BucketHasObjects":
				return fmt.Errorf(`bucket %s isn't empty — empty it first; nothing was deleted`, name)
			}
		}
		return c.Explain(err)
	}
	return nil
}
