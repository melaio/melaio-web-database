package s3c

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// minio starts a MinIO in Docker for the test (skipped without Docker) and gives its endpoint and root keys.
func minio(t *testing.T) (endpoint, user, pass string) {
	t.Helper()
	if testing.Short() {
		t.Skip("MinIO in Docker: not in -short")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no Docker: the MinIO test is skipped")
	}
	if err := exec.Command("docker", "info").Run(); err != nil {
		t.Skip("Docker isn't running: the MinIO test is skipped")
	}
	image := os.Getenv("MINIO_IMAGE")
	if image == "" {
		image = "minio/minio:latest"
	}
	user, pass = "melaio", "melaio-secret-key"
	out, err := exec.Command("docker", "run", "-d", "--rm", "-p", "127.0.0.1::9000", "-e", "MINIO_ROOT_USER="+user, "-e", "MINIO_ROOT_PASSWORD="+pass, image, "server", "/data").Output()
	if err != nil {
		t.Skipf("can't start MinIO (%s): %v", image, err)
	}
	id := strings.TrimSpace(string(out))
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", id).Run() })
	port, err := exec.Command("docker", "port", id, "9000/tcp").Output()
	if err != nil {
		t.Fatalf("docker port: %v", err)
	}
	first, _ := bufio.NewReader(strings.NewReader(string(port))).ReadString('\n')
	endpoint = "http://" + strings.TrimSpace(first)
	hc := &http.Client{Timeout: 2 * time.Second}
	for end := time.Now().Add(60 * time.Second); ; {
		if r, err := hc.Get(endpoint + "/minio/health/live"); err == nil {
			r.Body.Close()
			if r.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(end) {
			t.Fatalf("MinIO at %s didn't start", endpoint)
		}
		time.Sleep(300 * time.Millisecond)
	}
	// The health endpoint answers before the S3 API is initialized: until it
	// is, requests fail with 503 XMinioServerNotInitialized. Wait for a real
	// call so a test's first CreateBucket isn't the one that races.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cl, err := New(ctx, Config{Endpoint: endpoint, Region: DefaultRegion, PathStyle: true, AccessKey: user, SecretKey: pass})
	if err != nil {
		t.Fatalf("MinIO client: %v", err)
	}
	defer cl.Close()
	for end := time.Now().Add(60 * time.Second); ; {
		if _, err := cl.ListBuckets(ctx); err == nil {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("MinIO at %s never answered an S3 call", endpoint)
		}
		time.Sleep(300 * time.Millisecond)
	}
	return endpoint, user, pass
}

// US-P89.1.1 AC3: testing a connection to MinIO (path-style, key and secret) says it worked and how many buckets;
// a wrong secret says the sign-in was refused; an endpoint out of reach says so, in other words.
func TestConnectionTestOnMinIO(t *testing.T) {
	ep, user, pass := minio(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cfg, err := Parse(ep, "region=us-east-1&pathStyle=true")
	if err != nil {
		t.Fatal(err)
	}
	cfg.AccessKey, cfg.SecretKey = user, pass
	c, err := New(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, b := range []string{"melaio-a", "melaio-b"} {
		if _, err := c.S3.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(b)}); err != nil {
			t.Fatalf("create %s: %v", b, err)
		}
	}
	info, err := c.Test(ctx)
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	if len(info.Buckets) != 2 || info.Region != "us-east-1" || !strings.HasPrefix(info.Service, "127.0.0.1:") {
		t.Fatalf("info: %+v", info)
	}
	t.Logf("ok: %s · %s · %d buckets %v", info.Service, info.Region, len(info.Buckets), info.Buckets)

	bad := cfg
	bad.SecretKey = "not-the-secret"
	cb, err := New(ctx, bad)
	if err != nil {
		t.Fatal(err)
	}
	_, authErr := cb.Test(ctx)
	var e *Error
	if !errors.As(authErr, &e) || e.Kind != KindAuth || !strings.Contains(authErr.Error(), "refused the sign-in") {
		t.Fatalf("wrong secret: %v", authErr)
	}
	if strings.Contains(authErr.Error(), "not-the-secret") {
		t.Fatalf("the error shows the secret: %v", authErr)
	}
	t.Logf("wrong secret: %v", authErr)

	off := cfg
	off.Endpoint = "http://127.0.0.1:1"
	co, err := New(ctx, off)
	if err != nil {
		t.Fatal(err)
	}
	_, netErr := co.Test(ctx)
	if !errors.As(netErr, &e) || e.Kind != KindNetwork || !strings.Contains(netErr.Error(), "can't reach http://127.0.0.1:1") {
		t.Fatalf("unreachable endpoint: %v", netErr)
	}
	if netErr.Error() == authErr.Error() || strings.Contains(netErr.Error(), "sign-in") {
		t.Fatalf("network and sign-in failures read the same: %q / %q", netErr, authErr)
	}
	t.Logf("unreachable: %v", netErr)
}

func TestParse(t *testing.T) {
	c, err := Parse(" https://s3.eu.wasabisys.com ", "region=eu-central-1&auth=assume&source=sso&profile=dev&roleArn=arn:aws:iam::1:role/r&externalId=x&sessionName=s")
	if err != nil {
		t.Fatal(err)
	}
	if c.Endpoint != "https://s3.eu.wasabisys.com" || c.Region != "eu-central-1" || c.PathStyle || c.Auth != AuthAssume || c.Source != AuthSSO || c.Profile != "dev" || c.RoleARN != "arn:aws:iam::1:role/r" || c.ExternalID != "x" || c.SessionName != "s" {
		t.Fatalf("%+v", c)
	}
	if _, err := Parse("", "auth=nope"); err == nil {
		t.Fatal("an unknown sign-in passed")
	}
	if _, err := Parse("", "auth=assume&source=assume"); err == nil {
		t.Fatal("a role assumed with a role passed")
	}
	if EndpointURL("minio.local:9000") != "https://minio.local:9000" || EndpointURL("http://x/") != "http://x" || EndpointURL("") != "" {
		t.Fatal("EndpointURL")
	}
}
