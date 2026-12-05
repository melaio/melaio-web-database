// SPDX-License-Identifier: AGPL-3.0-only

package esc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/elastic/products/_search" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.RawQuery != "size=2" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		if u, p, ok := r.BasicAuth(); !ok || u != "demo" || p != "secret" {
			t.Errorf("auth = %q/%q/%v", u, p, ok)
		}
		if r.Method != http.MethodPost {
			t.Errorf("method = %q", r.Method)
		}
		_, _ = w.Write([]byte(`{"hits":{"total":0}}`))
	}))
	defer srv.Close()
	cl, err := Open(Spec{Endpoint: srv.URL, Prefix: "/elastic/", User: "demo", Password: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	res, err := cl.Request(context.Background(), http.MethodPost, "/products/_search?size=2", []byte(`{"query":{"match_all":{}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusOK || !strings.Contains(res.Body, `"total":0`) {
		t.Fatalf("response = %+v", res)
	}
}

func TestRequestAnswersAnErrorStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"no such index"}`))
	}))
	defer srv.Close()
	cl, err := Open(Spec{Endpoint: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	res, err := cl.Request(context.Background(), http.MethodGet, "/nope", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != http.StatusNotFound || !strings.Contains(res.Body, "no such index") {
		t.Fatalf("response = %+v", res)
	}
}

func TestOpenRejectsABadEndpoint(t *testing.T) {
	for _, ep := range []string{"", "demo:9200", "ftp://demo:9200"} {
		if _, err := Open(Spec{Endpoint: ep}); err == nil {
			t.Errorf("Open(%q) accepted it", ep)
		}
	}
}
