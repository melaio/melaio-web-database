// Package s3c talks to S3 and the services that speak its API (MinIO, Cloudflare
// R2, Wasabi…) for the Database tool (P89). A connection signs in with an access
// key and its secret (and a session token), an AWS profile, an SSO profile, a
// role assumed on top of one of those, or the machine's default chain; every
// request it makes — S3, STS, SSO — goes over its dialer (the connection's SSH
// tunnel, or Settings › Network's pool) when it has one. Nothing here logs a
// secret.
package s3c

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"
)

// How a connection signs in (its params' auth).
const (
	AuthKeys    = ""        // an access key ID and its secret (and a session token)
	AuthProfile = "profile" // a profile of ~/.aws/credentials or ~/.aws/config
	AuthSSO     = "sso"     // an SSO profile of ~/.aws/config, its session signed in (aws sso login)
	AuthAssume  = "assume"  // a role assumed with STS, signed in to with Source
	AuthDefault = "default" // the machine's default chain: env, ~/.aws, the instance's or container's role
)

// DefaultRegion is where requests are signed for when nothing says (MinIO takes any).
const DefaultRegion = "us-east-1"

// DialFunc opens a connection, like net.Dialer.DialContext.
type DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error)

// Config is how to reach a bucket service and sign in to it.
type Config struct {
	// Endpoint: the service's URL (http(s)://host[:port]) or host; "" = AWS S3.
	Endpoint  string
	Region    string
	PathStyle bool // endpoint/bucket/key instead of bucket.endpoint/key
	Auth      string
	// AuthKeys: the keys.
	AccessKey, SecretKey, SessionToken string
	// AuthProfile, AuthSSO (or an assumed role's source): the profile.
	Profile string
	// AuthAssume: the role, and how to sign in to assume it (Source: one of the others).
	RoleARN, ExternalID, SessionName, Source string
	// Dial opens every connection the client makes (nil: the system's own).
	Dial DialFunc
	// Buckets: the connection's own bucket list (its buckets param). When set, the
	// browser shows these instead of calling ListBuckets — for a key allowed into
	// some buckets but not to list them all.
	Buckets []string
}

// Parse reads a connection's endpoint (its host field) and parameters
// (region, pathStyle, auth, profile, roleArn, externalId, sessionName, source, buckets).
// The keys aren't there: they come from the vault.
func Parse(endpoint, params string) (Config, error) {
	q, err := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(params), "?"))
	if err != nil {
		return Config{}, fmt.Errorf("the connection parameters should be name=value pairs joined by &: %w", err)
	}
	c := Config{
		Endpoint: strings.TrimSpace(endpoint), Region: q.Get("region"), PathStyle: q.Get("pathStyle") == "true",
		Auth: q.Get("auth"), Profile: q.Get("profile"),
		RoleARN: q.Get("roleArn"), ExternalID: q.Get("externalId"), SessionName: q.Get("sessionName"), Source: q.Get("source"),
		Buckets: BucketNames(q.Get("buckets")),
	}
	if !okAuth(c.Auth) {
		return Config{}, fmt.Errorf("unknown S3 sign-in %q", c.Auth)
	}
	if c.Auth == AuthAssume && (c.Source == AuthAssume || !okAuth(c.Source)) {
		return Config{}, fmt.Errorf("unknown sign-in %q to assume the role with", c.Source)
	}
	return c, nil
}

// BucketNames reads a buckets param: names separated by commas, semicolons or
// spaces, trimmed, empties and repeats dropped, in the order given.
func BucketNames(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, n := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' || r == '\t' || r == '\n' }) {
		if !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// regionalAWS turns AWS's global endpoint (s3.amazonaws.com, s3-external-1) into
// the region's own, https://s3.<region>.amazonaws.com: the global one refuses the
// buckets of opt-in regions such as ap-east-1 (SDKs like minio-go do the same).
// Any other endpoint is kept as it is.
func regionalAWS(ep, region string) string {
	u, err := url.Parse(ep)
	if ep == "" || err != nil || region == "" {
		return ep
	}
	if h := strings.ToLower(u.Hostname()); h != "s3.amazonaws.com" && h != "s3-external-1.amazonaws.com" {
		return ep
	}
	return "https://s3." + region + ".amazonaws.com"
}

func okAuth(a string) bool {
	switch a {
	case AuthKeys, AuthProfile, AuthSSO, AuthAssume, AuthDefault:
		return true
	}
	return false
}

// EndpointURL is the endpoint as a URL: a host alone is https; "" stays "" (AWS).
func EndpointURL(ep string) string {
	ep = strings.TrimRight(strings.TrimSpace(ep), "/")
	if ep == "" || strings.Contains(ep, "://") {
		return ep
	}
	return "https://" + ep
}

// Client is an open connection to a bucket service.
type Client struct {
	S3       *s3.Client
	cfg      Config
	region   string
	endpoint string
	hc       *http.Client
}

// httpClient: the client every request goes through — over dial when there is one (and then no proxy of the
// environment's: the dialer is the way out).
func httpClient(dial DialFunc) *http.Client {
	t := http.DefaultTransport.(*http.Transport).Clone()
	if dial != nil {
		t.DialContext = dial
		t.Proxy = nil
	}
	t.ResponseHeaderTimeout = 60 * time.Second
	return &http.Client{Transport: t}
}

// New makes a client for c. Nothing is sent yet (Test does).
func New(ctx context.Context, c Config) (*Client, error) {
	if !okAuth(c.Auth) {
		return nil, fmt.Errorf("unknown S3 sign-in %q", c.Auth)
	}
	hc := httpClient(c.Dial)
	base := c.Auth
	if base == AuthAssume {
		base = c.Source
		if strings.TrimSpace(c.RoleARN) == "" {
			return nil, errors.New("assume role needs the role's ARN (arn:aws:iam::<account>:role/<name>)")
		}
		if base == AuthAssume || !okAuth(base) {
			return nil, fmt.Errorf("unknown sign-in %q to assume the role with", base)
		}
	}
	var cfg aws.Config
	switch base {
	case AuthKeys:
		// Only these keys: nothing from the environment or ~/.aws.
		if c.AccessKey == "" || c.SecretKey == "" {
			return nil, errors.New("signing in with keys needs the access key ID and the secret access key")
		}
		cfg = aws.Config{Region: c.Region, HTTPClient: hc, RetryMaxAttempts: 2,
			Credentials: aws.NewCredentialsCache(credentials.NewStaticCredentialsProvider(c.AccessKey, c.SecretKey, c.SessionToken))}
	default:
		opts := []func(*config.LoadOptions) error{config.WithHTTPClient(hc), config.WithRetryMaxAttempts(2)}
		if c.Region != "" {
			opts = append(opts, config.WithRegion(c.Region))
		}
		if base == AuthProfile || base == AuthSSO {
			if strings.TrimSpace(c.Profile) == "" {
				return nil, errors.New("choose the AWS profile to sign in with")
			}
			opts = append(opts, config.WithSharedConfigProfile(c.Profile))
		}
		var err error
		if cfg, err = config.LoadDefaultConfig(ctx, opts...); err != nil {
			return nil, fmt.Errorf("reading the AWS configuration: %w", err)
		}
	}
	if cfg.Region == "" {
		cfg.Region = DefaultRegion
	}
	if c.Auth == AuthAssume {
		name := strings.TrimSpace(c.SessionName)
		if name == "" {
			name = "melaio"
		}
		prov := stscreds.NewAssumeRoleProvider(sts.NewFromConfig(cfg), strings.TrimSpace(c.RoleARN), func(o *stscreds.AssumeRoleOptions) {
			o.RoleSessionName = name
			if x := strings.TrimSpace(c.ExternalID); x != "" {
				o.ExternalID = aws.String(x)
			}
		})
		cfg.Credentials = aws.NewCredentialsCache(prov)
	}
	ep := regionalAWS(EndpointURL(c.Endpoint), cfg.Region)
	cl := s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.UsePathStyle = c.PathStyle
		if ep != "" {
			o.BaseEndpoint = aws.String(ep)
		}
	})
	return &Client{S3: cl, cfg: c, region: cfg.Region, endpoint: ep, hc: hc}, nil
}

// Close lets go of the client's idle connections.
func (c *Client) Close() { c.hc.CloseIdleConnections() }

// Region is the region requests are signed for.
func (c *Client) Region() string { return c.region }

// Service names where it connects: the endpoint's host, or AWS S3.
func (c *Client) Service() string {
	if c.endpoint == "" {
		return "AWS S3"
	}
	if u, err := url.Parse(c.endpoint); err == nil && u.Host != "" {
		return u.Host
	}
	return c.endpoint
}

// Info is what a connection test finds.
type Info struct {
	Service string   `json:"service"`
	Region  string   `json:"region"`
	Buckets []string `json:"buckets"`
}

// Test signs in and lists the buckets.
func (c *Client) Test(ctx context.Context) (Info, error) {
	b, err := c.Buckets(ctx)
	if err != nil {
		return Info{}, err
	}
	return Info{Service: c.Service(), Region: c.region, Buckets: b}, nil
}

// Bucket is one bucket returned by ListBuckets (or verified by CheckBucket).
type Bucket struct {
	Name    string `json:"name"`
	Region  string `json:"region,omitempty"`
	Created string `json:"created,omitempty"`
}

// BucketList is what listing buckets returns. When the sign-in isn't allowed to
// call ListBuckets (AccessDenied), ListDenied is true and Error says why — the
// user can still type a bucket name and open it.
type BucketList struct {
	Buckets    []Bucket `json:"buckets"`
	ListDenied bool     `json:"listDenied,omitempty"`
	Error      string   `json:"error,omitempty"`
	// Fixed: the list is the connection's own (its buckets param), not ListBuckets.
	Fixed bool `json:"fixed,omitempty"`
}

// KnownBuckets is the connection's own bucket list (its buckets param), nil when it has none.
func (c *Client) KnownBuckets() []Bucket {
	if len(c.cfg.Buckets) == 0 {
		return nil
	}
	out := make([]Bucket, len(c.cfg.Buckets))
	for i, n := range c.cfg.Buckets {
		out[i] = Bucket{Name: n, Region: c.region}
	}
	return out
}

// ListBuckets lists the buckets the sign-in can see, with each bucket's region and creation date.
func (c *Client) ListBuckets(ctx context.Context) ([]Bucket, error) {
	out := []Bucket{}
	var next *string
	for {
		r, err := c.S3.ListBuckets(ctx, &s3.ListBucketsInput{ContinuationToken: next})
		if err != nil {
			return nil, c.Explain(err)
		}
		for _, b := range r.Buckets {
			reg := aws.ToString(b.BucketRegion)
			if reg == "" {
				reg = c.region
			}
			var created string
			if b.CreationDate != nil && !b.CreationDate.IsZero() {
				created = b.CreationDate.UTC().Format(time.RFC3339)
			}
			out = append(out, Bucket{Name: aws.ToString(b.Name), Region: reg, Created: created})
		}
		if r.ContinuationToken == nil || *r.ContinuationToken == "" {
			return out, nil
		}
		next = r.ContinuationToken
	}
}

// Buckets lists the names of the buckets the sign-in can see.
func (c *Client) Buckets(ctx context.Context) ([]string, error) {
	bs, err := c.ListBuckets(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(bs))
	for i, b := range bs {
		out[i] = b.Name
	}
	return out, nil
}

// CheckBucket verifies that bucket exists and the sign-in can access it (HeadBucket).
func (c *Client) CheckBucket(ctx context.Context, bucket string) (Bucket, error) {
	bucket = strings.TrimSpace(bucket)
	if bucket == "" {
		return Bucket{}, errors.New("enter a bucket name")
	}
	r, err := c.S3.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(bucket)})
	if err != nil {
		if where := bucketRegion(err); where != "" && where != c.region {
			return Bucket{}, &Error{Kind: KindRegion, Err: err, Msg: fmt.Sprintf("bucket %s is in %s, but the connection signs for %s: set Region to %s", bucket, where, c.region, where)}
		}
		return Bucket{}, c.Explain(err)
	}
	reg := aws.ToString(r.BucketRegion)
	if reg == "" {
		reg = c.region
	}
	return Bucket{Name: bucket, Region: reg}, nil
}

// Kinds of failure.
const (
	KindAuth     = "auth"      // the service refused the sign-in
	KindDenied   = "denied"    // signed in, not allowed
	KindNotFound = "not_found" // bucket or object not found
	KindNetwork  = "network"   // the endpoint couldn't be reached
	// KindUnsupported: the service doesn't implement the feature (object tags, say).
	KindUnsupported = "unsupported"
	// KindRegion: the bucket is in another region than the connection signs for.
	KindRegion = "region"
)

// bucketRegion is the region S3 names in a refusal's x-amz-bucket-region ("" when none).
func bucketRegion(err error) string {
	var re *awshttp.ResponseError
	if errors.As(err, &re) && re.Response != nil && re.Response.Response != nil {
		return re.Response.Header.Get("x-amz-bucket-region")
	}
	return ""
}

// Error is a failure said plainly; Kind tells which.
type Error struct {
	Kind string
	Msg  string
	Err  error
}

func (e *Error) Error() string { return e.Msg }
func (e *Error) Unwrap() error { return e.Err }

var authCodes = map[string]bool{
	"InvalidAccessKeyId": true, "SignatureDoesNotMatch": true, "InvalidToken": true, "ExpiredToken": true, "TokenRefreshRequired": true,
	"InvalidClientTokenId": true, "UnrecognizedClientException": true, "AuthorizationHeaderMalformed": true, "InvalidSecurity": true,
}

// Explain says what went wrong: a refused sign-in, a refusal, or an endpoint out of reach — each in its own words.
func (c *Client) Explain(err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) {
		return err
	}
	var api smithy.APIError
	if errors.As(err, &api) {
		code, msg := api.ErrorCode(), strings.TrimSpace(api.ErrorMessage())
		if msg != "" {
			msg = " — " + msg
		}
		switch {
		case authCodes[code]:
			return &Error{Kind: KindAuth, Err: err, Msg: fmt.Sprintf("%s refused the sign-in (%s): check the access key ID, the secret access key and the session token%s", c.Service(), code, msg)}
		case code == "AccessDenied" || code == "AllAccessDisabled" || code == "Forbidden":
			return &Error{Kind: KindDenied, Err: err, Msg: fmt.Sprintf("signed in to %s, but not allowed (%s)%s", c.Service(), code, msg)}
		case code == "NotFound" || code == "NoSuchBucket" || code == "NoSuchKey":
			return &Error{Kind: KindNotFound, Err: err, Msg: fmt.Sprintf("%s answered %s%s", c.Service(), code, msg)}
		}
		return fmt.Errorf("%s answered %s%s", c.Service(), code, msg)
	}
	var dns *net.DNSError
	var op *net.OpError
	var ne net.Error
	switch {
	case errors.As(err, &dns):
		return &Error{Kind: KindNetwork, Err: err, Msg: fmt.Sprintf("can't reach %s: the name %s isn't found (DNS) — check the endpoint", c.where(), dns.Name)}
	case errors.As(err, &op):
		return &Error{Kind: KindNetwork, Err: err, Msg: fmt.Sprintf("can't reach %s: %v — check the endpoint, the network, the proxy or the SSH tunnel", c.where(), op.Err)}
	case errors.As(err, &ne) && ne.Timeout(), errors.Is(err, context.DeadlineExceeded):
		return &Error{Kind: KindNetwork, Err: err, Msg: fmt.Sprintf("can't reach %s: no answer in time — check the endpoint, the network, the proxy or the SSH tunnel", c.where())}
	}
	return err
}

func (c *Client) where() string {
	if c.endpoint == "" {
		return "AWS S3 (" + c.region + ")"
	}
	return c.endpoint
}
