package s3c

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var fakeTime = time.Date(2024, 5, 1, 10, 0, 0, 0, time.UTC)

type fakeObj struct {
	body       []byte
	ct         string
	meta, tags map[string]string
}

// fakeS3 is one path-style bucket answering ListObjectsV2 (prefix, delimiter,
// max-keys, continuation-token), HeadObject, GetObjectTagging and GetObject (with Range).
type fakeS3 struct {
	bucket string
	objs   map[string]fakeObj
	keys   []string
	mu     sync.Mutex
	lists  []url.Values
}

func newFakeS3(bucket string, objs map[string]fakeObj) *fakeS3 {
	keys := make([]string, 0, len(objs))
	for k := range objs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return &fakeS3{bucket: bucket, objs: objs, keys: keys}
}

// listed: the listing requests received so far.
func (f *fakeS3) listed() []url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]url.Values(nil), f.lists...)
}

func (f *fakeS3) reset() {
	f.mu.Lock()
	f.lists = nil
	f.mu.Unlock()
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	bucket, key, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	q := r.URL.Query()
	if bucket != f.bucket {
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `<Error><Code>NoSuchBucket</Code><Message>no such bucket</Message></Error>`)
		return
	}
	if key == "" && r.Method == http.MethodGet && q.Get("list-type") == "2" {
		f.list(w, q)
		return
	}
	o, ok := f.objs[key]
	if !ok {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `<Error><Code>NoSuchKey</Code><Message>no such key</Message></Error>`)
		return
	}
	if q.Has("tagging") {
		ks := make([]string, 0, len(o.tags))
		for k := range o.tags {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		var b strings.Builder
		b.WriteString(`<Tagging xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><TagSet>`)
		for _, k := range ks {
			fmt.Fprintf(&b, "<Tag><Key>%s</Key><Value>%s</Value></Tag>", esc(k), esc(o.tags[k]))
		}
		b.WriteString("</TagSet></Tagging>")
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, b.String())
		return
	}
	w.Header().Set("Content-Type", o.ct)
	w.Header().Set("ETag", `"etag-`+key+`"`)
	w.Header().Set("Last-Modified", fakeTime.Format(http.TimeFormat))
	for k, v := range o.meta {
		w.Header().Set("x-amz-meta-"+k, v)
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", strconv.Itoa(len(o.body)))
		return
	}
	http.ServeContent(w, r, "", fakeTime, bytes.NewReader(o.body))
}

func (f *fakeS3) list(w http.ResponseWriter, q url.Values) {
	f.mu.Lock()
	f.lists = append(f.lists, q)
	f.mu.Unlock()
	prefix, delim := q.Get("prefix"), q.Get("delimiter")
	limit, _ := strconv.Atoi(q.Get("max-keys"))
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	type entry struct {
		key string
		dir bool
	}
	var all []entry
	seen := map[string]bool{}
	for _, k := range f.keys {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		if delim != "" {
			if i := strings.Index(k[len(prefix):], delim); i >= 0 {
				d := k[:len(prefix)+i+len(delim)]
				if !seen[d] {
					seen[d] = true
					all = append(all, entry{d, true})
				}
				continue
			}
		}
		all = append(all, entry{k, false})
	}
	start, _ := strconv.Atoi(q.Get("continuation-token"))
	end := min(start+limit, len(all))
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?><ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">`)
	fmt.Fprintf(&b, "<Name>%s</Name><Prefix>%s</Prefix><MaxKeys>%d</MaxKeys><KeyCount>%d</KeyCount>", f.bucket, esc(prefix), limit, end-start)
	if end < len(all) {
		fmt.Fprintf(&b, "<IsTruncated>true</IsTruncated><NextContinuationToken>%d</NextContinuationToken>", end)
	} else {
		b.WriteString("<IsTruncated>false</IsTruncated>")
	}
	for _, e := range all[start:end] {
		if e.dir {
			fmt.Fprintf(&b, "<CommonPrefixes><Prefix>%s</Prefix></CommonPrefixes>", esc(e.key))
			continue
		}
		fmt.Fprintf(&b, `<Contents><Key>%s</Key><LastModified>2024-05-01T10:00:00.000Z</LastModified><ETag>"e"</ETag><Size>%d</Size><StorageClass>STANDARD</StorageClass></Contents>`, esc(e.key), len(f.objs[e.key].body))
	}
	b.WriteString("</ListBucketResult>")
	w.Header().Set("Content-Type", "application/xml")
	fmt.Fprint(w, b.String())
}

func fakeClient(t *testing.T, f *fakeS3) (context.Context, *Client) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	cl, err := New(ctx, Config{Endpoint: srv.URL, Region: "us-east-1", PathStyle: true, AccessKey: "AKIA", SecretKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return ctx, cl
}

type listing struct {
	pages, first int
	objects      []Object
	prefixes     []string
}

// pageAll follows Next to the end, checking no page holds more than PageSize entries.
func pageAll(t *testing.T, ctx context.Context, cl *Client, bucket, prefix string) listing {
	t.Helper()
	var out listing
	token := ""
	for {
		l, err := cl.ListObjects(ctx, bucket, prefix, token, PageSize)
		if err != nil {
			t.Fatalf("ListObjects page %d: %v", out.pages+1, err)
		}
		n := len(l.Objects) + len(l.Prefixes)
		if n > PageSize {
			t.Fatalf("page %d holds %d entries, over %d", out.pages+1, n, PageSize)
		}
		out.pages++
		if out.pages == 1 {
			out.first = n
		}
		out.objects = append(out.objects, l.Objects...)
		out.prefixes = append(out.prefixes, l.Prefixes...)
		if l.Next == "" {
			return out
		}
		if out.pages > 50 {
			t.Fatal("the listing never ends")
		}
		token = l.Next
	}
}

// checkBigListing: 10,000 part-NNNNN.csv objects and an img/ folder, paged 1,000 at
// a time (AC2); the prefix part-0001 lists 10 (AC3); img/ lists its 2 objects.
func checkBigListing(t *testing.T, ctx context.Context, cl *Client, bucket string) {
	t.Helper()
	all := pageAll(t, ctx, cl, bucket, "")
	if all.pages != 11 || all.first != PageSize || len(all.objects) != 10000 || len(all.prefixes) != 1 || all.prefixes[0] != "img/" {
		t.Fatalf("AC2: want 11 pages (first of 1000), 10000 objects and the img/ folder; got %d pages (first %d), %d objects, folders %v",
			all.pages, all.first, len(all.objects), all.prefixes)
	}
	if o := all.objects[0]; o.Key != "part-00000.csv" || o.Size <= 0 || o.Modified == "" || o.StorageClass == "" {
		t.Fatalf("AC2: an object should carry its size, date and storage class: %+v", o)
	}
	f := pageAll(t, ctx, cl, bucket, "part-0001")
	if len(f.objects) != 10 || f.pages != 1 {
		t.Fatalf("AC3: prefix part-0001 should list 10 objects in 1 page, got %d in %d", len(f.objects), f.pages)
	}
	img := pageAll(t, ctx, cl, bucket, "img/")
	if len(img.objects) != 2 || img.objects[0].Key != "img/a.txt" || len(img.prefixes) != 0 {
		t.Fatalf("img/ should list its 2 objects: %+v %v", img.objects, img.prefixes)
	}
}

func bigObjects() map[string]fakeObj {
	objs := map[string]fakeObj{}
	for i := 0; i < 10000; i++ {
		objs[fmt.Sprintf("part-%05d.csv", i)] = fakeObj{body: []byte("day,orders\n1,2\n"), ct: "text/csv"}
	}
	objs["img/a.txt"] = fakeObj{body: []byte("a"), ct: "text/plain"}
	objs["img/b.txt"] = fakeObj{body: []byte("b"), ct: "text/plain"}
	return objs
}

// US-P89.2.1 AC2, AC3: pages of at most 1,000 by continuation token; the prefix (and
// the delimiter) reach the server, nothing is filtered on the client.
func TestListObjectsPagesAndPrefix(t *testing.T) {
	f := newFakeS3("big", bigObjects())
	ctx, cl := fakeClient(t, f)
	checkBigListing(t, ctx, cl, "big")

	f.reset()
	if _, err := cl.ListObjects(ctx, "big", "part-0001", "", PageSize); err != nil {
		t.Fatal(err)
	}
	sent := f.listed()
	if len(sent) != 1 || sent[0].Get("prefix") != "part-0001" || sent[0].Get("delimiter") != "/" || sent[0].Get("max-keys") != "1000" {
		t.Fatalf("AC3: the prefix should be sent to the server: %v", sent)
	}

	var se *Error
	if _, err := cl.ListObjects(ctx, "nope", "", "", PageSize); !errors.As(err, &se) || se.Kind != KindNotFound {
		t.Fatalf("a missing bucket should be KindNotFound, got %v", err)
	}
}

// US-P89.2.1 AC4: HeadObject's content-type, ETag, metadata and tags; text and
// images up to 1 MB preview, bigger or binary objects don't.
func TestHeadObjectAndPreview(t *testing.T) {
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("rest-of-png")...)
	f := newFakeS3("b", map[string]fakeObj{
		"notes/readme.md": {body: []byte("# Hello\n"), ct: "text/markdown", meta: map[string]string{"owner": "data-team"}, tags: map[string]string{"env": "prod"}},
		"img/logo.png":    {body: png, ct: "image/png"},
		"bin/blob.bin":    {body: []byte{0, 1, 2, 0xff}, ct: "application/octet-stream"},
		"big/huge.log":    {body: bytes.Repeat([]byte("x"), PreviewMax+10), ct: "text/plain"},
	})
	ctx, cl := fakeClient(t, f)

	h, err := cl.HeadObject(ctx, "b", "notes/readme.md")
	if err != nil {
		t.Fatalf("HeadObject: %v", err)
	}
	if h.ContentType != "text/markdown" || h.ETag != "etag-notes/readme.md" || h.Size != 8 || h.Modified == "" || h.StorageClass != "STANDARD" {
		t.Fatalf("AC4: head %+v", h)
	}
	if h.Metadata["owner"] != "data-team" {
		t.Fatalf("AC4: metadata %v", h.Metadata)
	}
	if len(h.Tags) != 1 || h.Tags[0] != (Tag{Key: "env", Value: "prod"}) || h.TagsError != "" {
		t.Fatalf("AC4: tags %+v (%s)", h.Tags, h.TagsError)
	}

	p, err := cl.Preview(ctx, "b", "notes/readme.md")
	if err != nil || p.Kind != "text" || p.Text != "# Hello\n" {
		t.Fatalf("AC4: text preview %+v, %v", p, err)
	}
	p, err = cl.Preview(ctx, "b", "img/logo.png")
	if err != nil || p.Kind != "image" || p.ContentType != "image/png" || p.Data != base64.StdEncoding.EncodeToString(png) {
		t.Fatalf("AC4: image preview %+v, %v", p, err)
	}
	p, err = cl.Preview(ctx, "b", "bin/blob.bin")
	if err != nil || p.Kind != "" || p.Why == "" {
		t.Fatalf("binary data shouldn't preview: %+v, %v", p, err)
	}
	p, err = cl.Preview(ctx, "b", "big/huge.log")
	if err != nil || p.Kind != "" || !strings.Contains(p.Why, "1 MB") {
		t.Fatalf("AC4: over 1 MB shouldn't preview: kind %q why %q, %v", p.Kind, p.Why, err)
	}

	var se *Error
	if _, err := cl.HeadObject(ctx, "b", "missing.txt"); !errors.As(err, &se) || se.Kind != KindNotFound {
		t.Fatalf("a missing object should be KindNotFound, got %v", err)
	}
}
