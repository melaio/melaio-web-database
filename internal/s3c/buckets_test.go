package s3c

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

// A connection's buckets param becomes its fixed bucket list (no ListBuckets needed).
func TestBucketsParam(t *testing.T) {
	c, err := Parse("http://localhost:9000", "region=ap-southeast-1&buckets="+url.QueryEscape(" logs, reports ;logs "))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(c.Buckets, "|"); got != "logs|reports" {
		t.Fatalf("buckets = %q", got)
	}
	c.AccessKey, c.SecretKey = "AKIA", "secret"
	cl, err := New(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	bs := cl.KnownBuckets()
	if len(bs) != 2 || bs[0].Name != "logs" || bs[1].Region != "ap-southeast-1" {
		t.Fatalf("known = %+v", bs)
	}

	none, _ := Parse("http://localhost:9000", "region=us-east-1")
	none.AccessKey, none.SecretKey = "AKIA", "secret"
	cn, err := New(context.Background(), none)
	if err != nil {
		t.Fatal(err)
	}
	defer cn.Close()
	if cn.KnownBuckets() != nil {
		t.Fatal("no buckets param should mean no fixed list")
	}
}
