// SPDX-License-Identifier: Apache-2.0

package conn

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
	"github.com/melaio/melaio-web-db/internal/s3c"
)

// AWS hosts go https to the region's endpoint; other hosts keep their scheme and port.
func TestS3Endpoint(t *testing.T) {
	for _, tc := range []struct {
		host   string
		port   int
		params string
		want   string
	}{
		{"s3.amazonaws.com", 80, "region=ap-east-1", "https://s3.ap-east-1.amazonaws.com"},
		{"S3.amazonaws.com", 443, "region=ap-east-1&tls=true", "https://s3.ap-east-1.amazonaws.com"},
		{"s3-external-1.amazonaws.com", 443, "region=eu-west-1", "https://s3.eu-west-1.amazonaws.com"},
		{"s3.amazonaws.com", 443, "", "https://s3.amazonaws.com"},
		{"s3.ap-east-1.amazonaws.com", 443, "region=ap-east-1", "https://s3.ap-east-1.amazonaws.com"},
		{"localhost", 9000, "pathStyle=true", "http://localhost:9000"},
		{"minio.internal", 443, "tls=true", "https://minio.internal:443"},
	} {
		c := Connection{Driver: dbc.S3, Host: tc.host, Port: tc.port, Params: tc.params}
		if got := s3Endpoint(c); got != tc.want {
			t.Errorf("s3Endpoint(%s:%d %s) = %s, want %s", tc.host, tc.port, tc.params, got, tc.want)
		}
	}
}

// With a buckets param the test HEADs each bucket: 200 is in, and a wrong region
// (400 with x-amz-bucket-region) says which Region to set.
func TestProbeS3Buckets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("method = %s, want HEAD (no ListBuckets)", r.Method)
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential=AKIA/") {
			t.Errorf("unsigned request: %q", r.Header.Get("Authorization"))
		}
		switch r.URL.Path {
		case "/open":
			w.WriteHeader(http.StatusOK)
		case "/far":
			w.Header().Set("x-amz-bucket-region", "ap-east-1")
			w.WriteHeader(http.StatusBadRequest)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	host, port, _ := net.SplitHostPort(u.Host)
	n, _ := strconv.Atoi(port)
	p := Profile{User: "AKIA", Secret: "secret"}
	connFor := func(buckets string) Connection {
		return Connection{Driver: dbc.S3, Host: host, Port: n, Params: "region=us-east-1&pathStyle=true&buckets=" + url.QueryEscape(buckets)}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	_, dbs, err := probeS3(ctx, connFor("far,open,locked"), p, nil)
	if err != nil {
		t.Fatalf("one bucket is open, the test should pass: %v", err)
	}
	if strings.Join(dbs, ",") != "open" {
		t.Fatalf("databases = %v, want [open]", dbs)
	}

	_, _, err = probeS3(ctx, connFor("far"), p, nil)
	if err == nil || !strings.Contains(err.Error(), "set Region to ap-east-1") {
		t.Fatalf("wrong region should name the bucket's region, got %v", err)
	}

	_, _, err = probeS3(ctx, connFor("locked"), p, nil)
	if err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("a refused bucket should fail with its status, got %v", err)
	}
}

// TestS3Live checks a real bucket the way the server does (connection test, open
// the bucket, list a page), with the same S3_* variables a Go app (minio-go) uses:
// S3_ENDPOINT, S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY, S3_BUCKET_NAME, S3_REGION.
// Skipped unless they are set; nothing of the keys is logged.
func TestS3Live(t *testing.T) {
	key, secret, bucket := os.Getenv("S3_ACCESS_KEY_ID"), os.Getenv("S3_SECRET_ACCESS_KEY"), os.Getenv("S3_BUCKET_NAME")
	if key == "" || secret == "" || bucket == "" {
		t.Skip("set S3_ACCESS_KEY_ID, S3_SECRET_ACCESS_KEY and S3_BUCKET_NAME (and S3_ENDPOINT, S3_REGION) to run it")
	}
	host := os.Getenv("S3_ENDPOINT")
	if host == "" {
		host = "s3.amazonaws.com"
	}
	params := url.Values{"region": {os.Getenv("S3_REGION")}, "buckets": {bucket}}
	port := 80
	if os.Getenv("S3_USE_SSL") != "false" {
		params.Set("tls", "true")
		port = 443
	}
	if h, pt, err := net.SplitHostPort(host); err == nil {
		host = h
		port, _ = strconv.Atoi(pt)
	}
	c := Connection{Driver: dbc.S3, Host: host, Port: port, Params: params.Encode()}
	p := Profile{User: key, Secret: secret}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	t.Logf("endpoint %s", s3Endpoint(c))

	// 1. Test connection (HEAD the bucket, no ListBuckets).
	if _, dbs, err := probeS3(ctx, c, p, nil); err != nil {
		t.Fatalf("connection test: %v", err)
	} else {
		t.Logf("connection test: %v", dbs)
	}

	// 2. The browser's client, built like OpenS3Profile.
	cfg, err := s3c.Parse(s3Endpoint(c), c.Params)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AccessKey, cfg.SecretKey = key, secret
	cl, err := s3c.New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if bs := cl.KnownBuckets(); len(bs) != 1 || bs[0].Name != bucket {
		t.Fatalf("bucket list = %+v, want just %s", bs, bucket)
	}
	b, err := cl.CheckBucket(ctx, bucket)
	if err != nil {
		t.Fatalf("open bucket: %v", err)
	}
	t.Logf("bucket %s in %s", b.Name, b.Region)

	// 3. One page of objects.
	l, err := cl.ListObjects(ctx, bucket, "", "", 5)
	if err != nil {
		t.Fatalf("list objects: %v", err)
	}
	t.Logf("%d folders, %d objects on the first page", len(l.Prefixes), len(l.Objects))
}
