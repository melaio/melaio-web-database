package s3c

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// Browsing a bucket (US-P89.2.1): one page of its folders and objects at a time,
// an object's HeadObject answer with its tags, and a preview of a small object.

// PageSize is the most entries (folders and objects) one listing page holds: S3's own limit.
const PageSize = 1000

// PreviewMax is the largest object Preview shows (1 MB).
const PreviewMax = 1 << 20

// Object is one object of a listing.
type Object struct {
	Key          string `json:"key"`
	Size         int64  `json:"size"`
	Modified     string `json:"modified,omitempty"`
	StorageClass string `json:"storageClass,omitempty"`
	ETag         string `json:"etag,omitempty"`
}

// ObjectList is one page of a listing under Prefix: its folders (common prefixes,
// ending in "/") and its objects; Next is the token of the page after ("" at the end).
type ObjectList struct {
	Bucket   string   `json:"bucket"`
	Prefix   string   `json:"prefix"`
	Prefixes []string `json:"prefixes"`
	Objects  []Object `json:"objects"`
	Next     string   `json:"next,omitempty"`
}

// ListObjects lists one page (at most limit entries, up to PageSize) of the folders
// and objects under prefix, from token (the previous page's Next). S3 matches the
// prefix: a filter typed in the browser is sent as part of it, never applied here.
func (c *Client) ListObjects(ctx context.Context, bucket, prefix, token string, limit int32) (ObjectList, error) {
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		return ObjectList{}, errors.New("choose a bucket")
	}
	if limit <= 0 || limit > PageSize {
		limit = PageSize
	}
	in := &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Delimiter: aws.String("/"), MaxKeys: aws.Int32(limit)}
	if prefix != "" {
		in.Prefix = aws.String(prefix)
	}
	if token != "" {
		in.ContinuationToken = aws.String(token)
	}
	r, err := c.S3.ListObjectsV2(ctx, in)
	if err != nil {
		return ObjectList{}, c.Explain(err)
	}
	out := ObjectList{Bucket: bucket, Prefix: prefix, Prefixes: []string{}, Objects: []Object{}}
	for _, p := range r.CommonPrefixes {
		out.Prefixes = append(out.Prefixes, aws.ToString(p.Prefix))
	}
	for _, o := range r.Contents {
		key := aws.ToString(o.Key)
		if key == prefix && strings.HasSuffix(key, "/") {
			continue // the folder's own marker object
		}
		out.Objects = append(out.Objects, Object{
			Key: key, Size: aws.ToInt64(o.Size), Modified: stamp(o.LastModified),
			StorageClass: string(o.StorageClass), ETag: strings.Trim(aws.ToString(o.ETag), `"`),
		})
	}
	if aws.ToBool(r.IsTruncated) {
		out.Next = aws.ToString(r.NextContinuationToken)
	}
	return out, nil
}

func stamp(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// Tag is one of an object's tags.
type Tag struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// ObjectHead is what HeadObject says of an object, with its tags. Metadata keys
// are lower case, without x-amz-meta-; TagsError: the tags couldn't be read;
// TagsSupported false: the service doesn't implement object tags at all.
type ObjectHead struct {
	Bucket          string            `json:"bucket"`
	Key             string            `json:"key"`
	Size            int64             `json:"size"`
	Modified        string            `json:"modified,omitempty"`
	ContentType     string            `json:"contentType,omitempty"`
	ETag            string            `json:"etag,omitempty"`
	StorageClass    string            `json:"storageClass,omitempty"`
	VersionID       string            `json:"versionId,omitempty"`
	CacheControl    string            `json:"cacheControl,omitempty"`
	ContentEncoding string            `json:"contentEncoding,omitempty"`
	Metadata        map[string]string `json:"metadata"`
	Tags            []Tag             `json:"tags"`
	// TagsSupported is false when the service doesn't implement object tags (US-P89.2.4 AC3).
	TagsSupported bool   `json:"tagsSupported"`
	TagsError     string `json:"tagsError,omitempty"`
}

// HeadObject reads an object's properties and user metadata (HeadObject) and its
// tags (GetObjectTagging). Tags it isn't allowed to read leave TagsError, not a failure.
func (c *Client) HeadObject(ctx context.Context, bucket, key string) (ObjectHead, error) {
	if strings.TrimSpace(bucket) == "" || key == "" {
		return ObjectHead{}, errors.New("choose an object")
	}
	r, err := c.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return ObjectHead{}, c.Explain(err)
	}
	h := ObjectHead{
		Bucket: bucket, Key: key, Size: aws.ToInt64(r.ContentLength), Modified: stamp(r.LastModified),
		ContentType: aws.ToString(r.ContentType), ETag: strings.Trim(aws.ToString(r.ETag), `"`),
		StorageClass: string(r.StorageClass), VersionID: aws.ToString(r.VersionId),
		CacheControl: aws.ToString(r.CacheControl), ContentEncoding: aws.ToString(r.ContentEncoding),
		Metadata: map[string]string{}, Tags: []Tag{}, TagsSupported: true,
	}
	if h.StorageClass == "" {
		h.StorageClass = "STANDARD" // S3 leaves it out for STANDARD
	}
	for k, v := range r.Metadata {
		h.Metadata[strings.ToLower(k)] = v
	}
	t, err := c.S3.GetObjectTagging(ctx, &s3.GetObjectTaggingInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		if ctx.Err() != nil {
			return ObjectHead{}, ctx.Err()
		}
		if noTagSupport(err) {
			h.TagsSupported = false
		}
		h.TagsError = c.tagErr(err).Error()
		return h, nil
	}
	for _, x := range t.TagSet {
		h.Tags = append(h.Tags, Tag{Key: aws.ToString(x.Key), Value: aws.ToString(x.Value)})
	}
	return h, nil
}

// Preview is what an object shows: Kind "text" (Text) or "image" (Data, base64);
// no Kind: no preview, and Why says why.
type Preview struct {
	Kind        string `json:"kind,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Text        string `json:"text,omitempty"`
	Data        string `json:"data,omitempty"`
	Why         string `json:"why,omitempty"`
}

// Preview reads an object of at most PreviewMax bytes (a ranged GET, so a bigger
// one is never downloaded whole) and shows it as UTF-8 text or an image.
func (c *Client) Preview(ctx context.Context, bucket, key string) (Preview, error) {
	if strings.TrimSpace(bucket) == "" || key == "" {
		return Preview{}, errors.New("choose an object")
	}
	r, err := c.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Range: aws.String(fmt.Sprintf("bytes=0-%d", PreviewMax))})
	if err != nil {
		var ae smithy.APIError
		if errors.As(err, &ae) && ae.ErrorCode() == "InvalidRange" { // an empty object
			return Preview{Kind: "text"}, nil
		}
		return Preview{}, c.Explain(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, PreviewMax+1))
	if err != nil {
		return Preview{}, c.Explain(err)
	}
	ct := aws.ToString(r.ContentType)
	if len(b) > PreviewMax {
		return Preview{ContentType: ct, Why: "larger than 1 MB — no preview"}, nil
	}
	kind, typ := previewKind(ct, key, b)
	p := Preview{Kind: kind, ContentType: typ}
	switch kind {
	case "text":
		p.Text = string(b)
	case "image":
		p.Data = base64.StdEncoding.EncodeToString(b)
	default:
		what := typ
		if what == "" {
			what = "binary data"
		}
		p.Why = what + " isn't text or an image — no preview"
	}
	return p, nil
}

// PutText uploads body to bucket/key as text (contentType "" = text/plain).
func (c *Client) PutText(ctx context.Context, bucket, key, body, contentType string) (int64, error) {
	bucket, key = strings.TrimSpace(bucket), strings.TrimSpace(key)
	if bucket == "" || key == "" {
		return 0, errors.New("choose an object")
	}
	if contentType == "" {
		contentType = "text/plain; charset=utf-8"
	}
	if _, err := c.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader(body), ContentType: aws.String(contentType),
	}); err != nil {
		return 0, c.Explain(err)
	}
	return int64(len(body)), nil
}

// TextObject reads at most max bytes of an object (a ranged GET, never the whole
// object) and says whether they are text. isText is false for binary data.
func (c *Client) TextObject(ctx context.Context, bucket, key string, max int64) (text, contentType string, isText bool, err error) {
	bucket, key = strings.TrimSpace(bucket), strings.TrimSpace(key)
	if bucket == "" || key == "" {
		return "", "", false, errors.New("choose an object")
	}
	if max <= 0 {
		max = PreviewMax
	}
	r, err := c.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Range: aws.String(fmt.Sprintf("bytes=0-%d", max-1))})
	if err != nil {
		var ae smithy.APIError
		if errors.As(err, &ae) && ae.ErrorCode() == "InvalidRange" { // an empty object
			return "", "", true, nil
		}
		return "", "", false, c.Explain(err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, max))
	if err != nil {
		return "", "", false, c.Explain(err)
	}
	ct := aws.ToString(r.ContentType)
	if kind, _ := previewKind(ct, key, b); kind != "text" {
		return "", ct, false, nil
	}
	return string(b), ct, true, nil
}

var imageTypes = map[string]bool{
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true, "image/bmp": true,
	"image/svg+xml": true, "image/x-icon": true, "image/vnd.microsoft.icon": true, "image/avif": true,
}

var textTypes = map[string]bool{
	"application/json": true, "application/xml": true, "application/javascript": true, "application/x-javascript": true,
	"application/yaml": true, "application/x-yaml": true, "application/toml": true, "application/sql": true,
	"application/x-sh": true, "application/x-ndjson": true, "application/graphql": true,
}

func baseType(ct string) string {
	t, _, _ := strings.Cut(ct, ";")
	return strings.ToLower(strings.TrimSpace(t))
}

// previewKind says how to show b: "text", "image" or "" (none), and its type. A
// missing or generic type is guessed from the key's extension, then the bytes.
func previewKind(ct, key string, b []byte) (string, string) {
	t := baseType(ct)
	if t == "" || t == "application/octet-stream" || t == "binary/octet-stream" {
		if e := baseType(mime.TypeByExtension(strings.ToLower(path.Ext(key)))); e != "" {
			t = e
		} else if len(b) > 0 {
			t = baseType(http.DetectContentType(b))
		}
	}
	switch {
	case imageTypes[t]:
		return "image", t
	case strings.HasPrefix(t, "text/") || textTypes[t] || strings.HasSuffix(t, "+json") || strings.HasSuffix(t, "+xml"):
		if utf8.Valid(b) {
			return "text", t
		}
	}
	return "", t
}
