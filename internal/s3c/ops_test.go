package s3c

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// deleteCountRT counts DeleteObjects' POST ?delete requests, so the test shows the
// batching rather than taking it on faith.
type deleteCountRT struct {
	base http.RoundTripper
	n    atomic.Int32
}

func (c *deleteCountRT) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPost && strings.Contains(r.URL.RawQuery, "delete") {
		c.n.Add(1)
	}
	return c.base.RoundTrip(r)
}

// createCapture keeps the body of each CreateBucket request, so a test can see the region that was sent.
type createCapture struct {
	base http.RoundTripper
	mu   sync.Mutex
	body map[string]string
}

func (c *createCapture) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodPut && r.Body != nil && r.URL.RawQuery == "" {
		b, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(b))
		c.mu.Lock()
		if c.body == nil {
			c.body = map[string]string{}
		}
		c.body[strings.TrimPrefix(r.URL.Path, "/")] = string(b)
		c.mu.Unlock()
	}
	return c.base.RoundTrip(r)
}

// bodyFor is the CreateBucket body sent for bucket.
func (c *createCapture) bodyFor(bucket string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.body[bucket]
}

func putText(t *testing.T, ctx context.Context, cl *Client, bucket, key, body string) {
	t.Helper()
	_, err := cl.S3.PutObject(ctx, &s3.PutObjectInput{
		Bucket: aws.String(bucket), Key: aws.String(key), Body: strings.NewReader(body),
		ContentType: aws.String(`text/plain`),
	})
	if err != nil {
		t.Fatalf(`put %s: %v`, key, err)
	}
}

func bodyOf(t *testing.T, ctx context.Context, cl *Client, bucket, key string) string {
	t.Helper()
	r, err := cl.S3.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		t.Fatalf(`get %s: %v`, key, err)
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// US-P89.2.3 AC1 on MinIO: the preview lists what a delete removes (a prefix
// with everything under it), and 2,500 keys go in 3 DeleteObjects calls of at
// most 1,000 — what is outside the prefix stays.
func TestMinIODeleteObjects(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	const n = 2500
	keys := make([]string, 0, n+1)
	for i := 0; i < n; i++ {
		keys = append(keys, fmt.Sprintf(`logs/%05d.txt`, i))
	}
	keys = append(keys, `keep.txt`)
	if err := each(len(keys), func(i int) error {
		_, err := cl.S3.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(keys[i]), Body: strings.NewReader(`x`)})
		return err
	}); err != nil {
		t.Fatalf(`put objects: %v`, err)
	}
	counter := &deleteCountRT{base: cl.hc.Transport}
	cl.hc.Transport = counter

	plan, err := cl.PlanDelete(ctx, bucket, []string{`logs/`})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan) != n {
		t.Fatalf(`AC1: the preview counted %d objects, want %d`, len(plan), n)
	}
	deleted, err := cl.DeleteObjects(ctx, bucket, plan)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != n || counter.n.Load() != 3 {
		t.Fatalf(`AC1: deleted %d in %d calls, want %d in 3`, deleted, counter.n.Load(), n)
	}
	l, err := cl.ListObjects(ctx, bucket, `logs/`, "", PageSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Objects) != 0 {
		t.Fatalf(`AC1: %d objects left under logs/`, len(l.Objects))
	}
	if _, err := cl.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(`keep.txt`)}); err != nil {
		t.Fatalf(`AC1: keep.txt was deleted too: %v`, err)
	}
	t.Logf(`AC1: %d objects deleted in %d DeleteObjects calls; keep.txt stayed`, deleted, counter.n.Load())
}

// US-P89.2.3 AC2 on MinIO: an object and a whole prefix copy to another bucket,
// keeping their names and paths; a move leaves nothing at the source; a copy
// above the threshold goes in parts (ETag -2), proven with a 20 MB object.
func TestMinIOCopyMove(t *testing.T) {
	ctx, cl, a := minioBucket(t)
	b := fmt.Sprintf(`melaio-p89-cp-%d`, time.Now().UnixNano())
	if _, err := cl.S3.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(b)}); err != nil {
		t.Fatalf(`create bucket: %v`, err)
	}
	t.Cleanup(func() { emptyBucket(cl, b) })
	putText(t, ctx, cl, a, `note.txt`, "hello\n")
	putText(t, ctx, cl, a, `dir/x.txt`, "x\n")
	putText(t, ctx, cl, a, `dir/sub/y.txt`, "y\n")

	n, err := cl.CopyObjects(ctx, a, []string{`note.txt`}, CopyTarget{Bucket: b, Prefix: `in`}, false)
	if err != nil || n != 1 {
		t.Fatalf(`AC2: copy object: %d, %v`, n, err)
	}
	if got := bodyOf(t, ctx, cl, b, `in/note.txt`); got != "hello\n" {
		t.Fatalf(`AC2: copied body %q`, got)
	}
	h, err := cl.HeadObject(ctx, b, `in/note.txt`)
	if err != nil || h.ContentType != `text/plain` {
		t.Fatalf(`AC2: copied content-type %q, %v`, h.ContentType, err)
	}
	if strings.Contains(h.ETag, "-") {
		t.Fatalf(`AC2: a small copy went in parts (ETag %q); at or below copyPartMin it is one CopyObject`, h.ETag)
	}

	n, err = cl.CopyObjects(ctx, a, []string{`dir/`}, CopyTarget{Bucket: b, Prefix: `copy/`}, false)
	if err != nil || n != 2 {
		t.Fatalf(`AC2: copy prefix: %d, %v`, n, err)
	}
	for key, want := range map[string]string{`copy/dir/x.txt`: "x\n", `copy/dir/sub/y.txt`: "y\n"} {
		if got := bodyOf(t, ctx, cl, b, key); got != want {
			t.Fatalf(`AC2: %s = %q, want %q`, key, got, want)
		}
	}

	if _, err := cl.CopyObjects(ctx, a, []string{`dir/`}, CopyTarget{Bucket: a, Prefix: `moved`}, true); err != nil {
		t.Fatalf(`AC2: move: %v`, err)
	}
	l, err := cl.ListObjects(ctx, a, `dir/`, "", PageSize)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Objects) != 0 || len(l.Prefixes) != 0 {
		t.Fatalf(`AC2: move left %d objects and %d folders at the source`, len(l.Objects), len(l.Prefixes))
	}
	if got := bodyOf(t, ctx, cl, a, `moved/dir/x.txt`); got != "x\n" {
		t.Fatalf(`AC2: moved body %q`, got)
	}

	old := copyPartMin
	copyPartMin = MultipartMin
	t.Cleanup(func() { copyPartMin = old })
	big := strings.Repeat(`m`, 20<<20)
	putText(t, ctx, cl, a, `big.txt`, big)
	if _, err := cl.CopyObjects(ctx, a, []string{`big.txt`}, CopyTarget{Bucket: b, Prefix: `big/`}, false); err != nil {
		t.Fatalf(`AC2: multipart copy: %v`, err)
	}
	h, err = cl.HeadObject(ctx, b, `big/big.txt`)
	if err != nil || h.Size != int64(len(big)) {
		t.Fatalf(`AC2: multipart copy size %d, %v`, h.Size, err)
	}
	if !strings.HasSuffix(h.ETag, `-2`) {
		t.Fatalf(`AC2: ETag %q doesn't say 2 parts`, h.ETag)
	}
	t.Logf(`AC2: object, prefix and move copied; the 20 MB copy went in 2 parts (ETag %s)`, h.ETag)
}

// US-P89.2.3 AC3 on MinIO: renaming copies and deletes the old key; a new folder
// is an empty object whose key ends in /, listed as a prefix.
func TestMinIORenameFolder(t *testing.T) {
	ctx, cl, bucket := minioBucket(t)
	putText(t, ctx, cl, bucket, `docs/old.txt`, "hi\n")
	if err := cl.RenameObject(ctx, bucket, `docs/old.txt`, `docs/new.txt`); err != nil {
		t.Fatalf(`AC3: rename: %v`, err)
	}
	if got := bodyOf(t, ctx, cl, bucket, `docs/new.txt`); got != "hi\n" {
		t.Fatalf(`AC3: renamed body %q`, got)
	}
	if _, err := cl.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(`docs/old.txt`)}); err == nil {
		t.Fatal(`AC3: the old key is still there`)
	}
	key, err := cl.CreateFolder(ctx, bucket, `empty`)
	if err != nil || key != `empty/` {
		t.Fatalf(`AC3: folder %q, %v`, key, err)
	}
	l, err := cl.ListObjects(ctx, bucket, "", "", PageSize)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(l.Prefixes, `empty/`) {
		t.Fatalf(`AC3: empty/ isn't listed as a folder: %v`, l.Prefixes)
	}
	// The folder is a real object, not just a name ListObjects synthesises: it is there by its key, and empty.
	marker, err := cl.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(`empty/`)})
	if err != nil {
		t.Fatalf(`AC3: no object under the key empty/: %v`, err)
	}
	if size := aws.ToInt64(marker.ContentLength); size != 0 {
		t.Fatalf(`AC3: the folder marker holds %d bytes, want 0 — a folder is an empty object`, size)
	}
	// Renaming to a key under another prefix moves it there, the old path gone.
	if err := cl.RenameObject(ctx, bucket, `docs/new.txt`, `moved/relocated.txt`); err != nil {
		t.Fatalf(`AC3: rename into another prefix: %v`, err)
	}
	if got := bodyOf(t, ctx, cl, bucket, `moved/relocated.txt`); got != "hi\n" {
		t.Fatalf(`AC3: body after the second rename %q`, got)
	}
	if _, err := cl.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(`docs/new.txt`)}); err == nil {
		t.Fatal(`AC3: docs/new.txt is still there after the rename into moved/`)
	}
	t.Logf(`AC3: docs/old.txt → docs/new.txt → moved/relocated.txt; empty/ is an empty object whose key ends in /`)
}

// US-P89.2.3 AC4 on MinIO: a bucket is made with a region; a bucket with objects
// is refused in words that say nothing was deleted, its object still there; once
// empty it is deleted.
func TestMinIOBuckets(t *testing.T) {
	ctx, cl, _ := minioBucket(t)
	name := fmt.Sprintf(`melaio-p89-new-%d`, time.Now().UnixNano())
	b, err := cl.CreateBucket(ctx, name, `us-east-1`)
	if err != nil || b.Name != name || b.Region == "" {
		t.Fatalf(`AC4: create %+v, %v`, b, err)
	}
	// A bucket made here is dropped even when a later step fails, so a red run leaves nothing behind.
	t.Cleanup(func() { emptyBucket(cl, name) })
	// The region is sent with the create, and only when it isn't us-east-1 (which S3 refuses as a
	// LocationConstraint). MinIO normalises every bucket to us-east-1, so the request is what is measured.
	cap := &createCapture{base: cl.hc.Transport}
	cl.hc.Transport = cap
	inName := fmt.Sprintf(`melaio-p89-eu-%d`, time.Now().UnixNano())
	eu, err := cl.CreateBucket(ctx, inName, `eu-west-1`)
	if err != nil {
		t.Fatalf(`AC4: create in eu-west-1: %v`, err)
	}
	t.Cleanup(func() { emptyBucket(cl, inName) })
	if eu.Region != `eu-west-1` {
		t.Fatalf(`AC4: the made bucket says its region is %q, want eu-west-1 (what the screen shows)`, eu.Region)
	}
	body := cap.bodyFor(inName)
	if !strings.Contains(body, `<LocationConstraint>eu-west-1</LocationConstraint>`) {
		t.Fatalf(`AC4: the create for eu-west-1 sent %q, want a LocationConstraint of eu-west-1`, body)
	}
	usName := fmt.Sprintf(`melaio-p89-us-%d`, time.Now().UnixNano())
	if _, err := cl.CreateBucket(ctx, usName, `us-east-1`); err != nil {
		t.Fatalf(`AC4: create in us-east-1: %v`, err)
	}
	t.Cleanup(func() { emptyBucket(cl, usName) })
	if body := cap.bodyFor(usName); strings.Contains(body, `LocationConstraint`) {
		t.Fatalf(`AC4: the create for us-east-1 sent %q, want no LocationConstraint (S3 refuses it there)`, body)
	}
	cl.hc.Transport = cap.base
	// A name S3 can't take is refused before anything is sent.
	if _, err := cl.CreateBucket(ctx, `Bad_Name`, `us-east-1`); err == nil {
		t.Fatal(`AC4: an invalid bucket name was accepted`)
	}
	got, err := cl.CheckBucket(ctx, name)
	if err != nil || got.Name != name {
		t.Fatalf(`AC4: check %+v, %v`, got, err)
	}
	putText(t, ctx, cl, name, `a.txt`, `a`)
	err = cl.DeleteBucket(ctx, name)
	if err == nil || !strings.Contains(err.Error(), `isn't empty`) || !strings.Contains(err.Error(), `nothing was deleted`) {
		t.Fatalf(`AC4: deleting a full bucket: %v`, err)
	}
	if _, err := cl.S3.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(name), Key: aws.String(`a.txt`)}); err != nil {
		t.Fatalf(`AC4: a.txt was deleted: %v`, err)
	}
	if _, err := cl.DeleteObjects(ctx, name, []string{`a.txt`}); err != nil {
		t.Fatal(err)
	}
	if err := cl.DeleteBucket(ctx, name); err != nil {
		t.Fatalf(`AC4: delete the empty bucket: %v`, err)
	}
	if _, err := cl.CheckBucket(ctx, name); err == nil {
		t.Fatal(`AC4: the bucket is still there`)
	}
	t.Logf(`AC4: %s made; %s sent LocationConstraint eu-west-1 and us-east-1 sent none; a full bucket refused without touching it; then deleted empty`, name, inName)
}

// US-P89.2.3 AC2: a copy goes in parts only above 5 GB — the default threshold is measured here, so
// TestMinIOCopyMove can prove the multipart branch with a 20 MB object by lowering it.
func TestCopyPartThreshold(t *testing.T) {
	const fiveGB = int64(5 << 30)
	if copyPartMin != fiveGB {
		t.Fatalf(`AC2: the multipart copy threshold is %d bytes, want %d (5 GB)`, copyPartMin, fiveGB)
	}
	t.Logf(`AC2: copies over %d bytes (5 GB) go in parts; TestMinIOCopyMove lowers it to prove that branch`, copyPartMin)
}
