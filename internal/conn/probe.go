// SPDX-License-Identifier: Apache-2.0

package conn

import (
	"bufio"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
	"github.com/melaio/melaio-web-db/internal/esc"
	"github.com/melaio/melaio-web-db/internal/s3c"
)

// emptyPayloadSHA is SHA-256 of an empty body, the payload hash of every
// request the S3 probe signs.
const emptyPayloadSHA = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

func dialAddr(ctx context.Context, dial dbc.DialFunc, addr string) (net.Conn, error) {
	if dial == nil {
		var d net.Dialer
		return d.DialContext(ctx, "tcp", addr)
	}
	return dial(ctx, "tcp", addr)
}

func schemeOf(c Connection) string {
	q, _ := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(c.Params), "?"))
	if q.Get("tls") == "true" || q.Get("scheme") == "https" || q.Get("https") == "true" {
		return "https"
	}
	return "http"
}

// s3Endpoint is an S3 connection's base URL. An AWS host (*.amazonaws.com) is
// always https on its own port, and AWS's global endpoint (s3.amazonaws.com)
// becomes the region's (s3.<region>.amazonaws.com): the global one refuses the
// buckets of opt-in regions such as ap-east-1 — SDKs like minio-go do the same.
// Any other host (MinIO, R2…) keeps its scheme and port.
func s3Endpoint(c Connection) string {
	host := strings.ToLower(strings.TrimSpace(c.Host))
	if !strings.HasSuffix(host, ".amazonaws.com") {
		return schemeOf(c) + "://" + c.Addr()
	}
	if host == "s3.amazonaws.com" || host == "s3-external-1.amazonaws.com" {
		q, _ := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(c.Params), "?"))
		if reg := strings.TrimSpace(q.Get("region")); reg != "" {
			host = "s3." + reg + ".amazonaws.com"
		}
	}
	return "https://" + host
}

// probeRedis signs in, answers PING and lists the numbered databases Redis
// offers.
func probeRedis(ctx context.Context, c Connection, p Profile, dial dbc.DialFunc) (string, []string, error) {
	conn, err := dialAddr(ctx, dial, c.Addr())
	if err != nil {
		return "", nil, err
	}
	defer conn.Close()
	if d, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(d)
	}
	rd := bufio.NewReader(conn)
	if p.Secret != "" {
		args := []string{"AUTH", p.Secret}
		if p.User != "" {
			args = []string{"AUTH", p.User, p.Secret}
		}
		if _, err := redisDo(conn, rd, args...); err != nil {
			return "", nil, fmt.Errorf("AUTH: %w", err)
		}
	}
	pong, err := redisDo(conn, rd, "PING")
	if err != nil {
		return "", nil, err
	}
	if s, _ := pong.(string); !strings.EqualFold(s, "PONG") {
		return "", nil, fmt.Errorf("PING answered %v, not PONG", pong)
	}
	version := ""
	if info, err := redisDo(conn, rd, "INFO", "server"); err == nil {
		if v := fmt.Sprint(info); v != "" {
			version = infoLine(v, "redis_version")
		}
	}
	count := 16
	if v, err := redisDo(conn, rd, "CONFIG", "GET", "databases"); err == nil {
		if arr, ok := v.([]any); ok && len(arr) == 2 {
			if n, err := strconv.Atoi(fmt.Sprint(arr[1])); err == nil && n > 0 {
				count = n
			}
		}
	} else {
		count = 1
	}
	dbs := make([]string, count)
	for i := range dbs {
		dbs[i] = strconv.Itoa(i)
	}
	return version, dbs, nil
}

func infoLine(info, key string) string {
	for _, line := range strings.Split(info, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), key+":"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func redisDo(conn net.Conn, rd *bufio.Reader, args ...string) (any, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(&b, "$%d\r\n%s\r\n", len(a), a)
	}
	if _, err := io.WriteString(conn, b.String()); err != nil {
		return nil, err
	}
	return redisReply(rd)
}

func redisReply(rd *bufio.Reader) (any, error) {
	line, err := rd.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
	if line == "" {
		return nil, errors.New("an empty Redis reply")
	}
	switch line[0] {
	case '+':
		return line[1:], nil
	case '-':
		return nil, errors.New(line[1:])
	case ':':
		n, err := strconv.ParseInt(line[1:], 10, 64)
		return n, err
	case '$':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(rd, buf); err != nil {
			return nil, err
		}
		return string(buf[:n]), nil
	case '*':
		n, err := strconv.Atoi(line[1:])
		if err != nil {
			return nil, err
		}
		if n < 0 {
			return nil, nil
		}
		out := make([]any, n)
		for i := range out {
			if out[i], err = redisReply(rd); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown Redis reply %q", line)
}

// elasticSpec is where probeElastic and the API's requests reach the cluster:
// the endpoint, its TLS, a proxy's prefix and the SSH tunnel's dialer.
func elasticSpec(c Connection, p Profile, dial dbc.DialFunc) esc.Spec {
	q, _ := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(c.Params), "?"))
	return esc.Spec{
		Endpoint:   schemeOf(c) + "://" + c.Addr(),
		Prefix:     q.Get("prefix"),
		User:       p.User,
		Password:   p.Secret,
		Insecure:   q.Get("insecure") == "true",
		CAFile:     q.Get("ca"),
		ServerName: q.Get("servername"),
		Dial:       dial,
	}
}

// probeElastic answers GET / and lists the indices as databases.
func probeElastic(ctx context.Context, c Connection, p Profile, dial dbc.DialFunc) (string, []string, error) {
	cl, err := esc.Open(elasticSpec(c, p, dial))
	if err != nil {
		return "", nil, err
	}
	defer cl.Close()
	info, err := cl.Request(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return "", nil, err
	}
	if info.Status != http.StatusOK {
		return "", nil, fmt.Errorf("the Elasticsearch endpoint answered %d %s", info.Status, http.StatusText(info.Status))
	}
	var got struct {
		Version struct {
			Number string `json:"number"`
		} `json:"version"`
	}
	if err := json.Unmarshal([]byte(info.Body), &got); err != nil {
		return "", nil, fmt.Errorf("reading the Elasticsearch answer: %w", err)
	}
	dbs := []string{}
	if r, err := cl.Request(ctx, http.MethodGet, "/_cat/indices?format=json&h=index", nil); err == nil && r.Status == http.StatusOK {
		var rows []struct {
			Index string `json:"index"`
		}
		if json.Unmarshal([]byte(r.Body), &rows) == nil {
			for _, row := range rows {
				if row.Index != "" {
					dbs = append(dbs, row.Index)
				}
			}
		}
	}
	return got.Version.Number, dbs, nil
}

// probeS3 signs a ListBuckets and lists the buckets as databases. A connection
// that names its buckets (buckets param) checks each with a HEAD instead: its key
// may be allowed into them without being allowed to list them all.
func probeS3(ctx context.Context, c Connection, p Profile, dial dbc.DialFunc) (string, []string, error) {
	if p.User == "" || p.Secret == "" {
		return "", nil, errors.New("an S3 profile needs an access key in user and a secret key in secret")
	}
	q, _ := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(c.Params), "?"))
	region := q.Get("region")
	if region == "" {
		region = "us-east-1"
	}
	if names := s3c.BucketNames(q.Get("buckets")); len(names) > 0 {
		return probeS3Buckets(ctx, c, p, dial, region, names)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s3Endpoint(c)+"/", nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("x-amz-content-sha256", emptyPayloadSHA)
	signS3(req, p.User, p.Secret, region, time.Now().UTC())
	resp, err := probeClient(dial, 20*time.Second).Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", nil, fmt.Errorf("the S3 endpoint answered %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	var out struct {
		Buckets []struct {
			Name string `xml:"Name"`
		} `xml:"Buckets>Bucket"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", nil, fmt.Errorf("reading the bucket list: %w", err)
	}
	dbs := make([]string, 0, len(out.Buckets))
	for _, b := range out.Buckets {
		if b.Name != "" {
			dbs = append(dbs, b.Name)
		}
	}
	return "S3", dbs, nil
}

// probeS3Buckets signs a HeadBucket (path-style) for each name: the ones that
// answer 200 are the databases; none of them means the test fails with the first refusal.
// A bucket in another region than the connection's is refused (400 or 301, no body
// on a HEAD) with x-amz-bucket-region saying where it is: the error names it.
func probeS3Buckets(ctx context.Context, c Connection, p Profile, dial dbc.DialFunc, region string, names []string) (string, []string, error) {
	cl := probeClient(dial, 20*time.Second)
	dbs := make([]string, 0, len(names))
	var first error
	for _, b := range names {
		req, err := http.NewRequestWithContext(ctx, http.MethodHead, s3Endpoint(c)+"/"+url.PathEscape(b), nil)
		if err != nil {
			return "", nil, err
		}
		req.Header.Set("x-amz-content-sha256", emptyPayloadSHA)
		signS3(req, p.User, p.Secret, region, time.Now().UTC())
		resp, err := cl.Do(req)
		if err != nil {
			return "", nil, err
		}
		_ = resp.Body.Close()
		where := resp.Header.Get("x-amz-bucket-region")
		switch {
		case resp.StatusCode == http.StatusOK:
			dbs = append(dbs, b)
		case first != nil:
		case where != "" && where != region:
			first = fmt.Errorf("bucket %s is in %s, but the connection signs for %s: set Region to %s", b, where, region, where)
		default:
			first = fmt.Errorf("bucket %s: the S3 endpoint answered %s (400: usually the wrong Region, or an endpoint that doesn't take path-style; 403: the key isn't allowed into it; 301: it is in another region)", b, resp.Status)
		}
	}
	if len(dbs) == 0 {
		return "", nil, first
	}
	return "S3", dbs, nil
}

func probeClient(dial dbc.DialFunc, timeout time.Duration) *http.Client {
	return &http.Client{Transport: &http.Transport{DialContext: dial}, Timeout: timeout}
}

// signS3 signs req with AWS Signature Version 4 for a GET with an empty body.
func signS3(req *http.Request, access, secret, region string, now time.Time) {
	amzDate := now.UTC().Format("20060102T150405Z")
	day := now.UTC().Format("20060102")
	req.Header.Set("x-amz-date", amzDate)
	host := req.Host
	if host == "" {
		host = req.URL.Host
	}
	canonicalHeaders := "host:" + host + "\n" + "x-amz-content-sha256:" + emptyPayloadSHA + "\n" + "x-amz-date:" + amzDate + "\n"
	signed := "host;x-amz-content-sha256;x-amz-date"
	canonical := req.Method + "\n" + req.URL.EscapedPath() + "\n\n" + canonicalHeaders + "\n" + signed + "\n" + emptyPayloadSHA
	sum := sha256.Sum256([]byte(canonical))
	scope := day + "/" + region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])
	key := hmacSHA256([]byte("AWS4"+secret), day)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(key, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+access+"/"+scope+", SignedHeaders="+signed+", Signature="+sig)
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}
