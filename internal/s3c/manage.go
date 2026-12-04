package s3c

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// Sharing and changing an object (US-P89.2.4): a presigned link that reads or
// replaces it, its content type, Cache-Control and user metadata (a copy in
// place with REPLACE), and its tags (PutObjectTagging, at most ten).

// How long a presigned link lasts: S3's own limits, a minute to 7 days.
const (
	PresignMin = time.Minute
	PresignMax = 7 * 24 * time.Hour
)

// Presign makes a link that reads (GET) or replaces (PUT) an object for ttl
// without a sign-in. It is signed here: nothing is sent.
func (c *Client) Presign(ctx context.Context, bucket, key, method string, ttl time.Duration) (string, error) {
	bucket, key = strings.TrimSpace(bucket), strings.TrimSpace(key)
	if bucket == "" || key == "" {
		return "", errors.New("choose an object")
	}
	m := strings.ToUpper(strings.TrimSpace(method))
	if m != "GET" && m != "PUT" {
		return "", fmt.Errorf("a presigned link reads (GET) or replaces (PUT) an object — not %q", method)
	}
	if ttl < PresignMin || ttl > PresignMax {
		return "", errors.New("a presigned link lasts from 1 minute to 7 days")
	}
	pc := s3.NewPresignClient(c.S3)
	opt := func(o *s3.PresignOptions) { o.Expires = ttl }
	if m == "PUT" {
		r, err := pc.PresignPutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}, opt)
		if err != nil {
			return "", c.Explain(err)
		}
		return r.URL, nil
	}
	r, err := pc.PresignGetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)}, opt)
	if err != nil {
		return "", c.Explain(err)
	}
	return r.URL, nil
}

// ObjectMeta is what an object's headers become: its content type, its
// Cache-Control ("" = none) and its user metadata (keys without x-amz-meta-).
type ObjectMeta struct {
	ContentType  string            `json:"contentType"`
	CacheControl string            `json:"cacheControl"`
	Metadata     map[string]string `json:"metadata"`
}

// metaMax is the most user metadata S3 keeps on an object: 2 KB, keys and values together.
const metaMax = 2048

// cleanMeta lower-cases the keys, drops x-amz-meta- (the API adds it back) and
// refuses an empty key or metadata over S3's 2 KB.
func cleanMeta(in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(in))
	total := 0
	for k, v := range in {
		k = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(k)), "x-amz-meta-")
		if k == "" {
			if strings.TrimSpace(v) == "" {
				continue
			}
			return nil, errors.New("a metadata key can't be empty")
		}
		out[k] = v
		total += len(k) + len(v)
	}
	if total > metaMax {
		return nil, fmt.Errorf("user metadata holds at most 2 KB — this is %d bytes", total)
	}
	return out, nil
}

// SetObjectMeta replaces an object's content type, Cache-Control and user
// metadata — a copy in place with MetadataDirective REPLACE, so its bytes stay
// as they are and the headers the screen doesn't edit (encoding, disposition,
// language) are kept. Above copyPartMin it goes in parts.
func (c *Client) SetObjectMeta(ctx context.Context, bucket, key string, m ObjectMeta) (ObjectHead, error) {
	bucket, key = strings.TrimSpace(bucket), strings.TrimSpace(key)
	if bucket == "" || key == "" {
		return ObjectHead{}, errors.New("choose an object")
	}
	ct := strings.TrimSpace(m.ContentType)
	if ct == "" {
		return ObjectHead{}, errors.New("enter the object's content type")
	}
	meta, err := cleanMeta(m.Metadata)
	if err != nil {
		return ObjectHead{}, err
	}
	h, err := c.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return ObjectHead{}, c.Explain(err)
	}
	var cache *string
	if cc := strings.TrimSpace(m.CacheControl); cc != "" {
		cache = aws.String(cc)
	}
	if size := aws.ToInt64(h.ContentLength); size > copyPartMin {
		if err := c.copyMetaParts(ctx, bucket, key, size, ct, cache, meta, h); err != nil {
			return ObjectHead{}, err
		}
	} else if _, err := c.S3.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), CopySource: aws.String(copySource(bucket, key)),
		MetadataDirective: types.MetadataDirectiveReplace,
		ContentType:       aws.String(ct), CacheControl: cache, Metadata: meta,
		ContentEncoding: h.ContentEncoding, ContentDisposition: h.ContentDisposition, ContentLanguage: h.ContentLanguage,
	}); err != nil {
		return ObjectHead{}, c.Explain(err)
	}
	return c.HeadObject(ctx, bucket, key)
}

// copyMetaParts rewrites the headers of an object too large for one CopyObject:
// a multipart upload to its own key, its parts copied from the object itself;
// the old object stays until CompleteMultipartUpload.
func (c *Client) copyMetaParts(ctx context.Context, bucket, key string, size int64, ct string, cache *string, meta map[string]string, h *s3.HeadObjectOutput) error {
	up, err := c.S3.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String(key),
		ContentType: aws.String(ct), CacheControl: cache, Metadata: meta,
		ContentEncoding: h.ContentEncoding, ContentDisposition: h.ContentDisposition, ContentLanguage: h.ContentLanguage,
	})
	if err != nil {
		return c.Explain(err)
	}
	part := PartSize(size)
	done := make([]types.CompletedPart, 0, (size+part-1)/part)
	for n, off := int32(1), int64(0); off < size; n, off = n+1, off+part {
		end := min(off+part, size)
		r, err := c.S3.UploadPartCopy(ctx, &s3.UploadPartCopyInput{
			Bucket: aws.String(bucket), Key: aws.String(key), UploadId: up.UploadId,
			PartNumber: aws.Int32(n), CopySource: aws.String(copySource(bucket, key)),
			CopySourceRange: aws.String(fmt.Sprintf("bytes=%d-%d", off, end-1)),
		})
		if err != nil {
			c.abortUpload(ctx, bucket, key, up.UploadId)
			return c.Explain(err)
		}
		var etag *string
		if r.CopyPartResult != nil {
			etag = r.CopyPartResult.ETag
		}
		done = append(done, types.CompletedPart{PartNumber: aws.Int32(n), ETag: etag})
	}
	if _, err := c.S3.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{
		Bucket: aws.String(bucket), Key: aws.String(key), UploadId: up.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{Parts: done},
	}); err != nil {
		c.abortUpload(ctx, bucket, key, up.UploadId)
		return c.Explain(err)
	}
	return nil
}

// TagMax is the most tags an object holds: S3's limit.
const TagMax = 10

// SetObjectTags replaces an object's tags (PutObjectTagging); an empty list
// removes every tag. S3 keeps ten, each key once.
func (c *Client) SetObjectTags(ctx context.Context, bucket, key string, tags []Tag) error {
	bucket, key = strings.TrimSpace(bucket), strings.TrimSpace(key)
	if bucket == "" || key == "" {
		return errors.New("choose an object")
	}
	if len(tags) > TagMax {
		return fmt.Errorf("an object holds at most %d tags — this is %d", TagMax, len(tags))
	}
	seen := make(map[string]bool, len(tags))
	set := make([]types.Tag, 0, len(tags))
	for _, t := range tags {
		k := strings.TrimSpace(t.Key)
		if k == "" {
			return errors.New("enter a tag's key")
		}
		if seen[k] {
			return fmt.Errorf("tag %s is there twice", k)
		}
		seen[k] = true
		if len(k) > 128 {
			return fmt.Errorf("a tag key holds at most 128 characters — %s is longer", k)
		}
		v := strings.TrimSpace(t.Value)
		if len(v) > 256 {
			return fmt.Errorf("tag %s's value holds at most 256 characters", k)
		}
		set = append(set, types.Tag{Key: aws.String(k), Value: aws.String(v)})
	}
	if len(set) == 0 {
		if _, err := c.S3.DeleteObjectTagging(ctx, &s3.DeleteObjectTaggingInput{Bucket: aws.String(bucket), Key: aws.String(key)}); err != nil {
			return c.tagErr(err)
		}
		return nil
	}
	if _, err := c.S3.PutObjectTagging(ctx, &s3.PutObjectTaggingInput{Bucket: aws.String(bucket), Key: aws.String(key), Tagging: &types.Tagging{TagSet: set}}); err != nil {
		return c.tagErr(err)
	}
	return nil
}

// noTagSupport says whether err means the service doesn't implement object tags
// at all (not that this sign-in may not touch them).
func noTagSupport(err error) bool {
	var api smithy.APIError
	if !errors.As(err, &api) {
		return false
	}
	switch api.ErrorCode() {
	case "NotImplemented", "MethodNotAllowed", "UnsupportedOperation", "NotSupported", "XMinioNotImplemented", "XMinioMethodNotAllowed":
		return true
	}
	return false
}

// tagErr says a service without tagging support so, in words.
func (c *Client) tagErr(err error) error {
	if noTagSupport(err) {
		return &Error{Kind: KindUnsupported, Err: err, Msg: fmt.Sprintf("%s doesn't support object tags", c.Service())}
	}
	return c.Explain(err)
}
