package s3c

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeAWS answers as S3 (s3.test), STS (sts.test) and the SSO portal (sso.test) on one local listener, and keeps
// each request's host and the address it came from.
type fakeAWS struct {
	ln   net.Listener
	mu   sync.Mutex
	reqs []string // "host remoteAddr"
}

func newFakeAWS(t *testing.T) *fakeAWS {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeAWS{ln: ln}
	srv := &http.Server{Handler: http.HandlerFunc(f.serve)}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return f
}

func (f *fakeAWS) serve(w http.ResponseWriter, r *http.Request) {
	host, _, _ := strings.Cut(r.Host, ":")
	f.mu.Lock()
	f.reqs = append(f.reqs, host+" "+r.RemoteAddr)
	f.mu.Unlock()
	exp := time.Now().Add(time.Hour).UTC()
	switch host {
	case "sso.test":
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"roleCredentials":{"accessKeyId":"ASIASSO","secretAccessKey":"sso-secret","sessionToken":"sso-token","expiration":%d}}`, exp.UnixMilli())
	case "sts.test":
		w.Header().Set("Content-Type", "text/xml")
		fmt.Fprintf(w, `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult><Credentials><AccessKeyId>ASIASTS</AccessKeyId><SecretAccessKey>sts-secret</SecretAccessKey><SessionToken>sts-token</SessionToken><Expiration>%s</Expiration></Credentials><AssumedRoleUser><Arn>arn:aws:sts::1:assumed-role/r/melaio</Arn><AssumedRoleId>X:melaio</AssumedRoleId></AssumedRoleUser></AssumeRoleResult><ResponseMetadata><RequestId>1</RequestId></ResponseMetadata></AssumeRoleResponse>`, exp.Format(time.RFC3339))
	default:
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<ListAllMyBucketsResult><Owner><ID>1</ID></Owner><Buckets><Bucket><Name>one</Name></Bucket></Buckets></ListAllMyBucketsResult>`)
	}
}

// awsHome: a home of its own — a profile with keys (static), an SSO profile with its session signed in (a cached
// token), STS and the SSO portal at the fake's names — and a proxy in the environment that must not be used.
func awsHome(t *testing.T) {
	home := t.TempDir()
	start := "https://melaio.awsapps.test/start"
	sum := sha1.Sum([]byte(start))
	cache := filepath.Join(home, ".aws", "sso", "cache")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	tok := fmt.Sprintf(`{"accessToken":"sso-access-token","expiresAt":"%s","region":"us-east-1","startUrl":"%s"}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339), start)
	if err := os.WriteFile(filepath.Join(cache, hex.EncodeToString(sum[:])+".json"), []byte(tok), 0o600); err != nil {
		t.Fatal(err)
	}
	conf := "[profile keys]\naws_access_key_id = AKIAPROFILE\naws_secret_access_key = profile-secret\nregion = us-east-1\n\n" +
		"[profile dev-sso]\nsso_start_url = " + start + "\nsso_region = us-east-1\nsso_account_id = 111111111111\nsso_role_name = Reader\nregion = us-east-1\n"
	cf := filepath.Join(home, ".aws", "config")
	if err := os.WriteFile(cf, []byte(conf), 0o600); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"HOME": home, "AWS_CONFIG_FILE": cf, "AWS_SHARED_CREDENTIALS_FILE": filepath.Join(home, ".aws", "credentials"),
		"AWS_PROFILE": "", "AWS_ACCESS_KEY_ID": "", "AWS_SECRET_ACCESS_KEY": "", "AWS_SESSION_TOKEN": "", "AWS_REGION": "", "AWS_DEFAULT_REGION": "",
		"AWS_ENDPOINT_URL": "", "AWS_ENDPOINT_URL_STS": "http://sts.test", "AWS_ENDPOINT_URL_SSO": "http://sso.test",
		"AWS_EC2_METADATA_DISABLED": "true",
		"HTTP_PROXY":                "http://127.0.0.1:1", "HTTPS_PROXY": "http://127.0.0.1:1", "http_proxy": "http://127.0.0.1:1", "https_proxy": "http://127.0.0.1:1", "NO_PROXY": "", "no_proxy": "",
	} {
		t.Setenv(k, v)
	}
}

// US-P89.1.1 AC4: with a dialer (the SSH tunnel's, or the proxy pool's), every request — S3, STS, SSO — goes
// through it: the fake's names resolve nowhere, the environment's proxy leads nowhere, and each request the fake
// gets came over a connection the dialer made.
func TestEveryRequestGoesThroughDial(t *testing.T) {
	awsHome(t)
	f := newFakeAWS(t)
	for _, tc := range []struct {
		name  string
		cfg   Config
		hosts []string // the services each sign-in must reach
	}{
		{"keys", Config{AccessKey: "AKIA", SecretKey: "secret", SessionToken: "token"}, []string{"s3.test"}},
		{"profile", Config{Auth: AuthProfile, Profile: "keys"}, []string{"s3.test"}},
		{"sso", Config{Auth: AuthSSO, Profile: "dev-sso"}, []string{"sso.test", "s3.test"}},
		{"assume on a profile", Config{Auth: AuthAssume, Source: AuthProfile, Profile: "keys", RoleARN: "arn:aws:iam::1:role/r", ExternalID: "x"}, []string{"sts.test", "s3.test"}},
		{"assume on sso", Config{Auth: AuthAssume, Source: AuthSSO, Profile: "dev-sso", RoleARN: "arn:aws:iam::1:role/r"}, []string{"sso.test", "sts.test", "s3.test"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.mu.Lock()
			f.reqs = nil
			f.mu.Unlock()
			var mu sync.Mutex
			dialed := map[string]bool{} // the local addresses of the connections the dialer made
			var addrs []string
			tc.cfg.Endpoint, tc.cfg.Region, tc.cfg.PathStyle = "http://s3.test", "us-east-1", true
			tc.cfg.Dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
				c, err := (&net.Dialer{}).DialContext(ctx, "tcp", f.ln.Addr().String())
				if err == nil {
					mu.Lock()
					dialed[c.LocalAddr().String()], addrs = true, append(addrs, addr)
					mu.Unlock()
				}
				return c, err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			c, err := New(ctx, tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			info, err := c.Test(ctx)
			if err != nil || len(info.Buckets) != 1 {
				t.Fatalf("test: %+v %v", info, err)
			}
			f.mu.Lock()
			reqs := append([]string(nil), f.reqs...)
			f.mu.Unlock()
			seen := map[string]bool{}
			through := 0
			for _, r := range reqs {
				host, from, _ := strings.Cut(r, " ")
				seen[host] = true
				if dialed[from] {
					through++
				}
			}
			for _, h := range tc.hosts {
				if !seen[h] {
					t.Errorf("no request to %s (got %v)", h, reqs)
				}
			}
			if len(reqs) == 0 || through != len(reqs) {
				t.Fatalf("%d of %d requests came through the dialer: %v", through, len(reqs), reqs)
			}
			t.Logf("%d/%d requests through the dialer (dialed %v)", through, len(reqs), addrs)
		})
	}
}
