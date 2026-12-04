package s3c

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// US-P89.2.1 AC1: ListBuckets returns name, region (from BucketRegion or the client's region) and creation date;
// AccessDenied classifies as KindDenied; CheckBucket verifies a bucket by name via HeadBucket.
func TestListBucketsAndCheckBucket(t *testing.T) {
	var mode string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			switch r.URL.Path {
			case "/allowed-bucket":
				w.Header().Set("x-amz-bucket-region", "ap-southeast-1")
				w.WriteHeader(http.StatusOK)
			case "/forbidden-bucket":
				w.WriteHeader(http.StatusForbidden)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
			return
		}
		if mode == "denied" {
			w.Header().Set("Content-Type", "application/xml")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, `<Error><Code>AccessDenied</Code><Message>User is not authorized to perform: s3:ListAllMyBuckets</Message></Error>`)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<ListAllMyBucketsResult><Owner><ID>1</ID></Owner><Buckets>`+
			`<Bucket><Name>alpha</Name><BucketRegion>eu-west-1</BucketRegion><CreationDate>2024-03-14T08:20:00Z</CreationDate></Bucket>`+
			`<Bucket><Name>beta</Name><CreationDate>2025-01-19T11:05:00Z</CreationDate></Bucket>`+
			`</Buckets></ListAllMyBucketsResult>`)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cl, err := New(ctx, Config{Endpoint: srv.URL, Region: "us-east-1", PathStyle: true, AccessKey: "AKIA", SecretKey: "secret"})
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()

	bs, err := cl.ListBuckets(ctx)
	if err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}
	if len(bs) != 2 {
		t.Fatalf("got %d buckets: %+v", len(bs), bs)
	}
	if bs[0].Name != "alpha" || bs[0].Region != "eu-west-1" || bs[0].Created != "2024-03-14T08:20:00Z" {
		t.Fatalf("bucket 0: %+v", bs[0])
	}
	if bs[1].Name != "beta" || bs[1].Region != "us-east-1" || bs[1].Created != "2025-01-19T11:05:00Z" {
		t.Fatalf("bucket 1: %+v", bs[1])
	}

	mode = "denied"
	_, err = cl.ListBuckets(ctx)
	var se *Error
	if !errors.As(err, &se) || se.Kind != KindDenied {
		t.Fatalf("expected KindDenied, got: %v", err)
	}

	b, err := cl.CheckBucket(ctx, "allowed-bucket")
	if err != nil {
		t.Fatalf("CheckBucket allowed: %v", err)
	}
	if b.Name != "allowed-bucket" || b.Region != "ap-southeast-1" {
		t.Fatalf("CheckBucket got %+v", b)
	}

	_, err = cl.CheckBucket(ctx, "forbidden-bucket")
	if !errors.As(err, &se) || se.Kind != KindDenied {
		t.Fatalf("expected KindDenied for forbidden-bucket, got: %v", err)
	}

	_, err = cl.CheckBucket(ctx, "missing-bucket")
	if !errors.As(err, &se) || se.Kind != KindNotFound {
		t.Fatalf("expected KindNotFound for missing-bucket, got: %v", err)
	}
}
