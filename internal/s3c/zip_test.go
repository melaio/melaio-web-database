package s3c

import (
	"archive/zip"
	"bytes"
	"io"
	"testing"
)

// A zip holds the objects and folders picked, under relative names: a folder's structure is kept, its markers are
// left out, and two objects of the same name both stay.
func TestWriteZip(t *testing.T) {
	ctx, cl := fakeClient(t, newFakeS3("b", map[string]fakeObj{
		"a.txt":          {body: []byte("alpha")},
		"other/a.txt":    {body: []byte("other")},
		"docs/":          {},
		"docs/readme.md": {body: []byte("# docs")},
		"docs/img/x.png": {body: []byte("png")},
	}))
	plan, err := cl.PlanDownload(ctx, "b", []string{"a.txt", "other/a.txt", "docs/"}, "")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := cl.WriteZip(ctx, &buf, "b", plan); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"a.txt": "alpha", "a (1).txt": "other", "docs/readme.md": "# docs", "docs/img/x.png": "png"}
	if len(zr.File) != len(want) {
		t.Errorf("%d files in the zip, want %d", len(zr.File), len(want))
	}
	for _, f := range zr.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		_ = r.Close()
		if body, ok := want[f.Name]; err != nil || !ok || string(b) != body {
			t.Errorf("%s: %q, %v (want %q)", f.Name, b, err, body)
		}
	}
}

// An object that can't be opened first leaves nothing written, so the caller can still answer an error.
func TestWriteZipFirstObjectMissing(t *testing.T) {
	ctx, cl := fakeClient(t, newFakeS3("b", map[string]fakeObj{}))
	var buf bytes.Buffer
	if err := cl.WriteZip(ctx, &buf, "b", []Download{{Key: "gone", Path: "gone"}}); err == nil || buf.Len() != 0 {
		t.Fatalf("err %v, %d bytes written", err, buf.Len())
	}
}
