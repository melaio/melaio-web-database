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
}

// AWS's global endpoint goes to the region's; other endpoints stay.
func TestRegionalAWS(t *testing.T) {
	for _, tc := range []struct{ ep, region, want string }{
		{"https://s3.amazonaws.com", "ap-east-1", "https://s3.ap-east-1.amazonaws.com"},
		{"http://S3.amazonaws.com:80", "ap-east-1", "https://s3.ap-east-1.amazonaws.com"},
		{"https://s3-external-1.amazonaws.com", "eu-west-1", "https://s3.eu-west-1.amazonaws.com"},
		{"https://s3.ap-east-1.amazonaws.com", "ap-east-1", "https://s3.ap-east-1.amazonaws.com"},
		{"http://localhost:9000", "us-east-1", "http://localhost:9000"},
		{"", "ap-east-1", ""},
	} {
		if got := regionalAWS(tc.ep, tc.region); got != tc.want {
			t.Errorf("regionalAWS(%q, %q) = %q, want %q", tc.ep, tc.region, got, tc.want)
		}
	}
	c, _ := Parse("s3.amazonaws.com", "region=ap-east-1")
	c.AccessKey, c.SecretKey = "AKIA", "secret"
	cl, err := New(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	if got := cl.Service(); got != "s3.ap-east-1.amazonaws.com" {
		t.Fatalf("service = %s", got)
	}
}
