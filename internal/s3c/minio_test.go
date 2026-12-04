package s3c

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// US-P89.2.1 AC2, AC3 (and AC4's head and preview) against a real MinIO. By default the test starts one in Docker
// (skipped without Docker); to use one already running instead:
//
//	MELAIO_S3_MINIO=http://127.0.0.1:9000 go test ./internal/s3c -run TestMinIO -count=1 -v
//
// Keys: MELAIO_S3_MINIO_KEY / MELAIO_S3_MINIO_SECRET (default minioadmin / minioadmin).
func TestMinIOBrowse(t *testing.T) {
	ep, key, secret := os.Getenv("MELAIO_S3_MINIO"), envOr("MELAIO_S3_MINIO_KEY", "minioadmin"), envOr("MELAIO_S3_MINIO_SECRET", "minioadmin")
	if ep == "" {
		ep, key, secret = minio(t)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cl, err := New(ctx, Config{Endpoint: ep, Region: DefaultRegion, PathStyle: true, AccessKey: key, SecretKey: secret})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)

	bucket := fmt.Sprintf("melaio-p89-%d", time.Now().UnixNano())
	if _, err := cl.S3.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)}); err != nil {
		t.Fatalf("create bucket: %v", err)
	}
	keys := make([]string, 0, 10002)
	for i := 0; i < 10000; i++ {
		keys = append(keys, fmt.Sprintf("part-%05d.csv", i))
	}
	keys = append(keys, "img/a.txt", "img/b.txt")
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		_ = each(len(keys), func(i int) error {
			_, err := cl.S3.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(keys[i])})
			return err
		})
		_, _ = cl.S3.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	})
	if err := each(len(keys), func(i int) error {
		in := &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(keys[i]), Body: strings.NewReader("day,orders\n1,2\n"), ContentType: aws.String("text/csv")}
		if keys[i] == "img/a.txt" {
			in.Body, in.ContentType = strings.NewReader("hello\n"), aws.String("text/plain")
			in.Metadata = map[string]string{"owner": "data-team"}
			in.Tagging = aws.String("env=prod")
		}
		_, err := cl.S3.PutObject(ctx, in)
		return err
	}); err != nil {
		t.Fatalf("put objects: %v", err)
	}

	checkBigListing(t, ctx, cl, bucket)

	h, err := cl.HeadObject(ctx, bucket, "img/a.txt")
	if err != nil {
		t.Fatalf("HeadObject: %v", err)
	}
	if !strings.HasPrefix(h.ContentType, "text/plain") || h.ETag == "" || h.Metadata["owner"] != "data-team" || len(h.Tags) != 1 || h.Tags[0] != (Tag{Key: "env", Value: "prod"}) {
		t.Fatalf("AC4: head %+v", h)
	}
	p, err := cl.Preview(ctx, bucket, "img/a.txt")
	if err != nil || p.Kind != "text" || p.Text != "hello\n" {
		t.Fatalf("AC4: preview %+v, %v", p, err)
	}
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// each runs f(0..n-1) on 32 workers and returns the first error.
func each(n int, f func(i int) error) error {
	var next atomic.Int64
	next.Store(-1)
	var wg sync.WaitGroup
	var once sync.Once
	var first error
	for w := 0; w < 32; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				i := int(next.Add(1))
				if i >= n {
					return
				}
				if err := f(i); err != nil {
					once.Do(func() { first = err })
					return
				}
			}
		}()
	}
	wg.Wait()
	return first
}
