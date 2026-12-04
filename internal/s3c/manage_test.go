package s3c

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// US-P89.2.4 AC1 on MinIO: a 5 minute GET link downloads the object and a 7 day
// PUT link writes another, both without the client's sign-in; a link shorter
// than a minute or longer than 7 days is refused.
func TestMinIOPresign(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	putText(t, ctx, cl, bucket, "share/report.txt", "hello from a presigned link\n")

	link, err := cl.Presign(ctx, bucket, "share/report.txt", "GET", 5*time.Minute)
	if err != nil {
		t.Fatalf("AC1: presign GET: %v", err)
	}
	if !strings.Contains(link, "X-Amz-Signature=") || !strings.Contains(link, "X-Amz-Expires=300") {
		t.Fatalf("AC1: the GET link isn't signed for 5 minutes: %s", link)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	res, err := cl.hc.Do(req)
	if err != nil {
		t.Fatalf("AC1: GET the link: %v", err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || string(b) != "hello from a presigned link\n" {
		t.Fatalf("AC1: the GET link answered %d %q", res.StatusCode, b)
	}

	put, err := cl.Presign(ctx, bucket, "share/upload.bin", "PUT", 7*24*time.Hour)
	if err != nil {
		t.Fatalf("AC1: presign PUT: %v", err)
	}
	req, _ = http.NewRequestWithContext(ctx, http.MethodPut, put, strings.NewReader("put by a link\n"))
	res, err = cl.hc.Do(req)
	if err != nil {
		t.Fatalf("AC1: PUT the link: %v", err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("AC1: the PUT link answered %d", res.StatusCode)
	}
	if got := bodyOf(t, ctx, cl, bucket, "share/upload.bin"); got != "put by a link\n" {
		t.Fatalf("AC1: what the PUT link wrote is %q", got)
	}

	for _, tc := range []struct {
		what string
		ttl  time.Duration
	}{{"30 seconds", 30 * time.Second}, {"8 days", 8 * 24 * time.Hour}} {
		if _, err := cl.Presign(ctx, bucket, "share/report.txt", "GET", tc.ttl); err == nil {
			t.Fatalf("AC1: a link for %s was made", tc.what)
		}
	}
	if _, err := cl.Presign(ctx, bucket, "share/report.txt", "DELETE", time.Hour); err == nil {
		t.Fatal("AC1: a DELETE link was made")
	}
	t.Logf("AC1: a 5 minute GET link downloaded the object; a 7 day PUT link wrote one; 30 s, 8 days and DELETE were refused")
}

// US-P89.2.4 AC2 on MinIO: a copy in place with MetadataDirective REPLACE sets
// the content type, Cache-Control and user metadata, drops the keys left out,
// keeps the object's bytes and the headers the screen doesn't edit.
func TestMinIOMetadata(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	if _, err := cl.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("docs/page.txt"), Body: strings.NewReader("kept bytes\n"),
		ContentType: aws.String("text/plain; charset=utf-8"), CacheControl: aws.String("no-cache"), ContentEncoding: aws.String("gzip"),
		Metadata: map[string]string{"owner": "docs-team", "dropped": "yes"},
	}); err != nil {
		t.Fatalf("put: %v", err)
	}
	h, err := cl.SetObjectMeta(ctx, bucket, "docs/page.txt", ObjectMeta{
		ContentType: "application/json", CacheControl: "max-age=60",
		Metadata: map[string]string{"x-amz-meta-Owner": "web-team", "team": "core"},
	})
	if err != nil {
		t.Fatalf("AC2: SetObjectMeta: %v", err)
	}
	if h.ContentType != "application/json" || h.CacheControl != "max-age=60" {
		t.Fatalf("AC2: content type %q, cache-control %q", h.ContentType, h.CacheControl)
	}
	if h.Metadata["owner"] != "web-team" || h.Metadata["team"] != "core" || h.Metadata["dropped"] != "" {
		t.Fatalf("AC2: metadata wasn't replaced: %+v", h.Metadata)
	}
	if h.ContentEncoding != "gzip" {
		t.Fatalf("AC2: content-encoding was dropped: %q", h.ContentEncoding)
	}
	if got := bodyOf(t, ctx, cl, bucket, "docs/page.txt"); got != "kept bytes\n" {
		t.Fatalf("AC2: the bytes changed: %q", got)
	}
	h, err = cl.SetObjectMeta(ctx, bucket, "docs/page.txt", ObjectMeta{ContentType: "text/plain"})
	if err != nil {
		t.Fatalf("AC2: clear Cache-Control: %v", err)
	}
	if h.CacheControl != "" {
		t.Fatalf("AC2: Cache-Control stayed %q", h.CacheControl)
	}
	if _, err := cl.SetObjectMeta(ctx, bucket, "docs/page.txt", ObjectMeta{ContentType: "  "}); err == nil {
		t.Fatal("AC2: an empty content type was saved")
	}
	t.Logf("AC2: content type, Cache-Control and metadata were replaced with the bytes kept; the key left out was dropped")
}

// US-P89.2.4 AC2: above copyPartMin a copy in place goes in parts and still
// sets the headers, keeping every byte (the branch is proved by lowering the
// threshold to 16 MB and using a 20 MB object).
func TestMinIOMetadataInParts(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	old := copyPartMin
	copyPartMin = MultipartMin
	t.Cleanup(func() { copyPartMin = old })
	body := strings.Repeat("0123456789abcdef", (20<<20)/16)
	if _, err := cl.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String("big/blob.bin"), Body: strings.NewReader(body), ContentType: aws.String("application/octet-stream"),
	}); err != nil {
		t.Fatalf("put: %v", err)
	}
	h, err := cl.SetObjectMeta(ctx, bucket, "big/blob.bin", ObjectMeta{ContentType: "application/x-custom", Metadata: map[string]string{"shard": "7"}})
	if err != nil {
		t.Fatalf("AC2: SetObjectMeta in parts: %v", err)
	}
	if h.Size != int64(len(body)) || h.ContentType != "application/x-custom" || h.Metadata["shard"] != "7" {
		t.Fatalf("AC2: after a multipart copy: size %d, type %q, metadata %+v", h.Size, h.ContentType, h.Metadata)
	}
	if got := bodyOf(t, ctx, cl, bucket, "big/blob.bin"); got != body {
		t.Fatalf("AC2: the multipart copy changed the bytes (%d, want %d)", len(got), len(body))
	}
	t.Logf("AC2: a 20 MB object's headers were replaced in %d parts, its bytes kept", (int64(len(body))+MultipartMin-1)/MultipartMin)
}

// US-P89.2.4 AC3 on MinIO: tags are added, changed and removed with
// PutObjectTagging; an object takes at most 10 and each key once.
func TestMinIOTags(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	putText(t, ctx, cl, bucket, "tagged.txt", "tag me\n")
	tagsOf := func() []Tag {
		h, err := cl.HeadObject(ctx, bucket, "tagged.txt")
		if err != nil {
			t.Fatalf("HeadObject: %v", err)
		}
		if !h.TagsSupported {
			t.Fatalf("AC3: MinIO says it doesn't support tags: %s", h.TagsError)
		}
		out := append([]Tag{}, h.Tags...)
		sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
		return out
	}
	if err := cl.SetObjectTags(ctx, bucket, "tagged.txt", []Tag{{Key: "team", Value: "web"}, {Key: "env", Value: "prod"}}); err != nil {
		t.Fatalf("AC3: add tags: %v", err)
	}
	if got := tagsOf(); len(got) != 2 || got[0] != (Tag{Key: "env", Value: "prod"}) || got[1] != (Tag{Key: "team", Value: "web"}) {
		t.Fatalf("AC3: after adding %+v", got)
	}
	if err := cl.SetObjectTags(ctx, bucket, "tagged.txt", []Tag{{Key: "env", Value: "staging"}}); err != nil {
		t.Fatalf("AC3: change a tag: %v", err)
	}
	if got := tagsOf(); len(got) != 1 || got[0] != (Tag{Key: "env", Value: "staging"}) {
		t.Fatalf("AC3: after changing %+v", got)
	}
	ten := make([]Tag, TagMax)
	for i := range ten {
		ten[i] = Tag{Key: fmt.Sprintf("k%d", i), Value: "v"}
	}
	if err := cl.SetObjectTags(ctx, bucket, "tagged.txt", ten); err != nil {
		t.Fatalf("AC3: ten tags: %v", err)
	}
	if got := tagsOf(); len(got) != TagMax {
		t.Fatalf("AC3: %d tags after saving ten", len(got))
	}
	if err := cl.SetObjectTags(ctx, bucket, "tagged.txt", append(ten, Tag{Key: "extra", Value: "x"})); err == nil {
		t.Fatal("AC3: eleven tags were saved")
	}
	if got := tagsOf(); len(got) != TagMax {
		t.Fatalf("AC3: a refused eleven-tag set changed the object: %d tags", len(got))
	}
	if err := cl.SetObjectTags(ctx, bucket, "tagged.txt", []Tag{{Key: "a", Value: "1"}, {Key: "a", Value: "2"}}); err == nil {
		t.Fatal("AC3: two tags with one key were saved")
	}
	if err := cl.SetObjectTags(ctx, bucket, "tagged.txt", nil); err != nil {
		t.Fatalf("AC3: remove every tag: %v", err)
	}
	if got := tagsOf(); len(got) != 0 {
		t.Fatalf("AC3: after removing every tag %+v", got)
	}
	t.Logf("AC3: tags were added, changed and removed; ten went up, eleven and a repeated key were refused")
}

// US-P89.2.4 AC3: a service that doesn't implement object tags says so — the
// screen turns tag editing off with that reason — and a tag write says the same.
func TestTagsUnsupported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Content-Length", "5")
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotImplemented)
		fmt.Fprint(w, `<Error><Code>NotImplemented</Code><Message>tags are not implemented</Message></Error>`)
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cl, err := New(ctx, Config{Endpoint: srv.URL, Region: DefaultRegion, PathStyle: true, AccessKey: "AKIA", SecretKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	h, err := cl.HeadObject(ctx, "b", "k")
	if err != nil {
		t.Fatalf("AC3: HeadObject: %v", err)
	}
	if h.TagsSupported || !strings.Contains(h.TagsError, "doesn't support object tags") {
		t.Fatalf("AC3: head says tags supported=%v (%s)", h.TagsSupported, h.TagsError)
	}
	err = cl.SetObjectTags(ctx, "b", "k", []Tag{{Key: "env", Value: "prod"}})
	if err == nil || !strings.Contains(err.Error(), "doesn't support object tags") {
		t.Fatalf("AC3: a tag write to a service without tags: %v", err)
	}
	t.Logf("AC3: NotImplemented turned tag editing off (%s)", h.TagsError)
}
