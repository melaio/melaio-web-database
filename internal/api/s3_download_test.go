// SPDX-License-Identifier: Apache-2.0

package api

import (
	"archive/zip"
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// API-DB-S3-DOWNLOAD: one object comes as it is, a folder as a zip, and an
// object that isn't there is a JSON error, not a file.
func TestS3Download(t *testing.T) {
	objs := map[string]string{"/b/a.txt": "alpha", "/b/docs/x.txt": "docs x"}
	bucket := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("list-type") == "2" {
			w.Header().Set("Content-Type", "application/xml")
			fmt.Fprint(w, `<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Name>b</Name><IsTruncated>false</IsTruncated>`)
			if r.URL.Query().Get("prefix") == "docs/" {
				fmt.Fprint(w, `<Contents><Key>docs/x.txt</Key><Size>6</Size></Contents>`)
			}
			fmt.Fprint(w, `</ListBucketResult>`)
			return
		}
		body, ok := objs[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		if r.Method != http.MethodHead {
			fmt.Fprint(w, body)
		}
	}))
	t.Cleanup(bucket.Close)
	host, port := smokeAddr(t, strings.TrimPrefix(bucket.URL, "http://"))
	e, member, c := smokeFixture(t, t.TempDir(), "s3", host, port, "", "key", "secret", "region=us-east-1&pathStyle=true")
	get := func(keys ...string) *httptest.ResponseRecorder {
		return e.request("POST", "/api/db/s3/download", map[string]any{"connection": c, "bucket": "b", "keys": keys}, member, nil)
	}

	w := get("a.txt")
	if w.Code != 200 || w.Body.String() != "alpha" || w.Header().Get("Content-Length") != "5" || w.Header().Get("X-Download-Total") != "5" {
		t.Errorf("one object: %d %q %v", w.Code, w.Body, w.Header())
	}

	w = get("docs/")
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if w.Code != 200 || err != nil {
		t.Fatalf("a folder: %d %v", w.Code, err)
	}
	if len(zr.File) != 1 || zr.File[0].Name != "docs/x.txt" {
		t.Errorf("a folder's zip: %v", zr.File)
	}

	for _, keys := range [][]string{{"gone.txt"}, {"empty/"}, {}} {
		w = get(keys...)
		if w.Code != 400 || w.Header().Get("Content-Disposition") != "" || !strings.Contains(w.Body.String(), `"error"`) {
			t.Errorf("%v: %d %s", keys, w.Code, w.Body)
		}
	}
}
