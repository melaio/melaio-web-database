// SPDX-License-Identifier: AGPL-3.0-only

// Package config reads melaio-web-db's settings from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// MasterKeySize is the AES-256 key length MASTER_KEY must decode to.
const MasterKeySize = 32

const keyHint = "generate one with `openssl rand -base64 32` and keep a copy: losing it loses every stored credential"

// Config holds the server's settings.
type Config struct {
	Addr        string         // LISTEN_ADDR, default :8083
	DataDir     string         // DATA_DIR, default /data (SQLite file lives here)
	WebDir      string         // WEB_DIR, default /app/web (web UI build)
	SQLiteRoot  string         // SQLITE_ROOT, default /data/sqlite: SQLite connections only open files under it
	DatabaseURL string         // DATABASE_URL: postgres://… to use Postgres instead of SQLite
	MasterKey   []byte         // MASTER_KEY or MASTER_KEY_FILE, 32 bytes
	PublicURL   *url.URL       // PUBLIC_URL, nil when unset
	TrustProxy  []netip.Prefix // TRUST_PROXY: proxies whose X-Forwarded-* headers are trusted

	AuditRetentionDays int // AUDIT_RETENTION_DAYS, default 365: audit rows older than this are purged

	MaxRows       int           // MAX_ROWS, default 10000: the most rows one database answer carries
	MaxUploadMB   int           // MAX_UPLOAD_MB, default 256: the largest file a request may upload
	DBSessionIdle time.Duration // DB_SESSION_IDLE, default 15m: an unused database session closes after this

	AdminEmail          string // ADMIN_EMAIL: first admin's email when the store is empty
	AdminPasswordFile   string // ADMIN_PASSWORD_FILE: file holding that admin's password
	SeedConnectionsFile string // SEED_CONNECTIONS_FILE: connections created at startup from this JSON file

	SMTPHost        string // SMTP_HOST: mail server that sends invites; unset turns email off
	SMTPPort        int    // SMTP_PORT, default 587; 465 uses TLS from the first byte
	SMTPUser        string // SMTP_USER: login for that server, empty for a relay without one
	SMTPPassword    string // SMTP_PASSWORD or SMTP_PASSWORD_FILE
	SMTPFrom        string // SMTP_FROM: the address invites come from
	SMTPTLSInsecure bool   // SMTP_TLS_INSECURE: accept a certificate that does not verify

	OIDCIssuer         string   // OIDC_ISSUER: provider's issuer URL; OIDC is on when set
	OIDCClientID       string   // OIDC_CLIENT_ID
	OIDCClientSecret   string   // OIDC_CLIENT_SECRET
	OIDCAllowedDomains []string // OIDC_ALLOWED_DOMAINS: email domains that may get a new account
	OIDCOnly           bool     // OIDC_ONLY: password login only for the first admin
}

// FromEnv loads the config from the process environment.
func FromEnv() (*Config, error) { return Load(os.Getenv, os.ReadFile) }

// Load builds a Config from getenv; readFile reads MASTER_KEY_FILE.
// Every error is one sentence that says what to set.
func Load(getenv func(string) string, readFile func(string) ([]byte, error)) (*Config, error) {
	c := &Config{
		Addr:        envOr(getenv, "LISTEN_ADDR", ":8083"),
		DataDir:     envOr(getenv, "DATA_DIR", "/data"),
		WebDir:      envOr(getenv, "WEB_DIR", "/app/web"),
		SQLiteRoot:  envOr(getenv, "SQLITE_ROOT", "/data/sqlite"),
		DatabaseURL: strings.TrimSpace(getenv("DATABASE_URL")),
	}
	key, err := masterKey(getenv, readFile)
	if err != nil {
		return nil, err
	}
	c.MasterKey = key
	if c.DatabaseURL != "" && !strings.HasPrefix(c.DatabaseURL, "postgres://") && !strings.HasPrefix(c.DatabaseURL, "postgresql://") {
		return nil, errors.New("DATABASE_URL must be a postgres:// or postgresql:// URL; leave it unset to use SQLite in DATA_DIR")
	}
	c.AdminEmail = strings.TrimSpace(getenv("ADMIN_EMAIL"))
	c.AdminPasswordFile = strings.TrimSpace(getenv("ADMIN_PASSWORD_FILE"))
	c.SeedConnectionsFile = strings.TrimSpace(getenv("SEED_CONNECTIONS_FILE"))
	c.SMTPHost = strings.TrimSpace(getenv("SMTP_HOST"))
	c.SMTPPort = 587
	if s := strings.TrimSpace(getenv("SMTP_PORT")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 65535 {
			return nil, errors.New("SMTP_PORT must be a port number, 1 to 65535")
		}
		c.SMTPPort = n
	}
	c.SMTPUser = strings.TrimSpace(getenv("SMTP_USER"))
	c.SMTPPassword = getenv("SMTP_PASSWORD")
	if f := strings.TrimSpace(getenv("SMTP_PASSWORD_FILE")); f != "" {
		if c.SMTPPassword != "" {
			return nil, errors.New("SMTP_PASSWORD and SMTP_PASSWORD_FILE are both set: keep only one")
		}
		b, err := readFile(f)
		if err != nil {
			return nil, fmt.Errorf("SMTP_PASSWORD_FILE %q cannot be read (%v): point it to a readable file that holds the SMTP password", f, err)
		}
		c.SMTPPassword = strings.TrimRight(string(b), "\r\n")
	}
	c.SMTPFrom = strings.TrimSpace(getenv("SMTP_FROM"))
	if s := strings.TrimSpace(getenv("SMTP_TLS_INSECURE")); s != "" {
		b, err := strconv.ParseBool(s)
		if err != nil {
			return nil, errors.New("SMTP_TLS_INSECURE must be true or false")
		}
		c.SMTPTLSInsecure = b
	}
	if err := c.checkSMTP(); err != nil {
		return nil, err
	}
	if (c.AdminEmail == "") != (c.AdminPasswordFile == "") {
		return nil, errors.New("ADMIN_EMAIL and ADMIN_PASSWORD_FILE must be set together: ADMIN_EMAIL names the first admin and ADMIN_PASSWORD_FILE holds its password")
	}
	c.OIDCIssuer = strings.TrimSpace(getenv("OIDC_ISSUER"))
	c.OIDCClientID = strings.TrimSpace(getenv("OIDC_CLIENT_ID"))
	c.OIDCClientSecret = strings.TrimSpace(getenv("OIDC_CLIENT_SECRET"))
	if s := strings.TrimSpace(getenv("OIDC_ALLOWED_DOMAINS")); s != "" {
		domains, err := parseDomains(s)
		if err != nil {
			return nil, err
		}
		c.OIDCAllowedDomains = domains
	}
	if s := strings.TrimSpace(getenv("OIDC_ONLY")); s != "" {
		only, err := strconv.ParseBool(s)
		if err != nil {
			return nil, errors.New("OIDC_ONLY must be true or false")
		}
		c.OIDCOnly = only
	}
	if s := strings.TrimSpace(getenv("PUBLIC_URL")); s != "" {
		u, err := parsePublicURL(s)
		if err != nil {
			return nil, err
		}
		c.PublicURL = u
	}
	if err := c.checkOIDC(); err != nil {
		return nil, err
	}
	if s := strings.TrimSpace(getenv("TRUST_PROXY")); s != "" {
		p, err := parseTrustProxy(s)
		if err != nil {
			return nil, err
		}
		c.TrustProxy = p
	}
	c.AuditRetentionDays = 365
	if s := strings.TrimSpace(getenv("AUDIT_RETENTION_DAYS")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return nil, errors.New("AUDIT_RETENTION_DAYS must be a whole number of days, 1 or more")
		}
		c.AuditRetentionDays = n
	}
	c.MaxRows = 10000
	if s := strings.TrimSpace(getenv("MAX_ROWS")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return nil, errors.New("MAX_ROWS must be a whole number of rows, 1 or more")
		}
		c.MaxRows = n
	}
	c.MaxUploadMB = 256
	if s := strings.TrimSpace(getenv("MAX_UPLOAD_MB")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 {
			return nil, errors.New("MAX_UPLOAD_MB must be a whole number of megabytes, 1 or more")
		}
		c.MaxUploadMB = n
	}
	c.DBSessionIdle = 15 * time.Minute
	if s := strings.TrimSpace(getenv("DB_SESSION_IDLE")); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil || d < time.Second {
			return nil, errors.New("DB_SESSION_IDLE must be a duration of at least 1s, e.g. 15m")
		}
		c.DBSessionIdle = d
	}
	return c, nil
}

// SecureCookies reports whether cookies must carry the Secure flag.
func (c *Config) SecureCookies() bool {
	return c.PublicURL != nil && c.PublicURL.Scheme == "https"
}

// PublicOrigin is scheme://host of PUBLIC_URL, or "" when it is unset.
func (c *Config) PublicOrigin() string {
	if c.PublicURL == nil {
		return ""
	}
	return c.PublicURL.Scheme + "://" + c.PublicURL.Host
}

// OIDCRedirectURL is the callback URL given to the OIDC provider, or ""
// when PUBLIC_URL is unset.
func (c *Config) OIDCRedirectURL() string {
	if o := c.PublicOrigin(); o != "" {
		return o + "/auth/oidc/callback"
	}
	return ""
}

// OIDCEnabled reports whether an identity provider is configured.
func (c *Config) OIDCEnabled() bool { return c.OIDCIssuer != "" }

// checkSMTP keeps the mail settings together: a host, a login with its
// password or neither, and the address invites come from.
func (c *Config) checkSMTP() error {
	if c.SMTPHost == "" {
		if c.SMTPUser != "" || c.SMTPPassword != "" || c.SMTPFrom != "" {
			return errors.New("SMTP_HOST is not set: set it to the mail server that sends invites, or leave every SMTP_* setting unset")
		}
		if c.SMTPTLSInsecure {
			return errors.New("SMTP_TLS_INSECURE needs SMTP_HOST")
		}
		return nil
	}
	if (c.SMTPUser == "") != (c.SMTPPassword == "") {
		return errors.New("SMTP_USER and SMTP_PASSWORD must be set together: leave both unset for a relay without a login")
	}
	if c.SMTPFrom == "" {
		if c.SMTPUser == "" {
			return errors.New("SMTP_FROM is not set: set it to the address invites are sent from, e.g. no-reply@example.com")
		}
		c.SMTPFrom = c.SMTPUser
	}
	if _, err := mail.ParseAddress(c.SMTPFrom); err != nil {
		return fmt.Errorf("SMTP_FROM %q is not an email address, e.g. \"Melaio Web Database <no-reply@example.com>\"", c.SMTPFrom)
	}
	return nil
}

// SMTPEnabled reports whether a mail server is configured: invites are emailed.
func (c *Config) SMTPEnabled() bool { return c.SMTPHost != "" }

// checkOIDC keeps the three OIDC settings together and gives the provider a
// callback URL to come back to.
func (c *Config) checkOIDC() error {
	set := 0
	for _, v := range []string{c.OIDCIssuer, c.OIDCClientID, c.OIDCClientSecret} {
		if v != "" {
			set++
		}
	}
	if set == 0 {
		if c.OIDCOnly {
			return errors.New("OIDC_ONLY=true needs OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET: otherwise only the first admin could sign in")
		}
		return nil
	}
	if set != 3 {
		return errors.New("OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET must be set together")
	}
	if c.PublicURL == nil {
		return errors.New("OIDC needs PUBLIC_URL: the provider sends the browser back to PUBLIC_URL/auth/oidc/callback")
	}
	u, err := url.Parse(c.OIDCIssuer)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("OIDC_ISSUER %q must be the provider's absolute URL, e.g. https://accounts.example.com", c.OIDCIssuer)
	}
	return nil
}

func parseDomains(s string) ([]string, error) {
	var out []string
	for _, d := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
		if d == "" {
			continue
		}
		if strings.ContainsAny(d, "@/") || !strings.Contains(d, ".") {
			return nil, fmt.Errorf("OIDC_ALLOWED_DOMAINS entry %q is not a domain, e.g. example.com", d)
		}
		out = append(out, d)
	}
	return out, nil
}

// IsTrustedProxy reports whether ip matches TRUST_PROXY.
func (c *Config) IsTrustedProxy(ip netip.Addr) bool {
	ip = ip.Unmap()
	for _, p := range c.TrustProxy {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// MaxRowsOrDefault is MAX_ROWS with the default for a Config built in a test.
func (c *Config) MaxRowsOrDefault() int {
	if c.MaxRows > 0 {
		return c.MaxRows
	}
	return 10000
}

// MaxUploadBytesOrDefault is MAX_UPLOAD_MB in bytes, with the default for a test config.
func (c *Config) MaxUploadBytesOrDefault() int64 {
	mb := c.MaxUploadMB
	if mb <= 0 {
		mb = 256
	}
	return int64(mb) << 20
}

// DataDirOrDefault is DATA_DIR, or the SQLite root (or the system temp dir) for
// a Config built in a test.
func (c *Config) DataDirOrDefault() string {
	if c.DataDir != "" {
		return c.DataDir
	}
	if c.SQLiteRoot != "" {
		return c.SQLiteRoot
	}
	return os.TempDir()
}

// DBSessionIdleOrDefault is DB_SESSION_IDLE with the default for a test config.
func (c *Config) DBSessionIdleOrDefault() time.Duration {
	if c.DBSessionIdle > 0 {
		return c.DBSessionIdle
	}
	return 15 * time.Minute
}

func envOr(getenv func(string) string, key, def string) string {
	if v := strings.TrimSpace(getenv(key)); v != "" {
		return v
	}
	return def
}

func masterKey(getenv func(string) string, readFile func(string) ([]byte, error)) ([]byte, error) {
	raw := strings.TrimSpace(getenv("MASTER_KEY"))
	file := strings.TrimSpace(getenv("MASTER_KEY_FILE"))
	switch {
	case raw != "" && file != "":
		return nil, errors.New("MASTER_KEY and MASTER_KEY_FILE are both set: keep only one")
	case raw == "" && file == "":
		return nil, errors.New("MASTER_KEY is not set: set MASTER_KEY to 32 random bytes encoded in base64, or MASTER_KEY_FILE to a file that holds it; " + keyHint)
	case file != "":
		b, err := readFile(file)
		if err != nil {
			return nil, fmt.Errorf("MASTER_KEY_FILE %q cannot be read (%v): point it to a readable file that holds the base64 key", file, err)
		}
		raw = strings.TrimSpace(string(b))
	}
	key, err := decodeBase64(raw)
	if err != nil {
		return nil, errors.New("MASTER_KEY is not valid base64: " + keyHint)
	}
	if len(key) != MasterKeySize {
		return nil, fmt.Errorf("MASTER_KEY must decode to exactly %d bytes, got %d: %s", MasterKeySize, len(key), keyHint)
	}
	return key, nil
}

func decodeBase64(s string) ([]byte, error) {
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("not base64")
}

func parsePublicURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("PUBLIC_URL %q must be the absolute URL users open, e.g. https://db.example.com", s)
	}
	if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("PUBLIC_URL %q must not have a path, query or fragment: melaio-web-db is served at the root of its host", s)
	}
	u.Path = ""
	return u, nil
}

func parseTrustProxy(s string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' || r == '\n' }) {
		if strings.Contains(f, "/") {
			p, err := netip.ParsePrefix(f)
			if err != nil {
				return nil, fmt.Errorf("TRUST_PROXY entry %q is not an IP address or CIDR (e.g. 172.18.0.0/16)", f)
			}
			out = append(out, p.Masked())
			continue
		}
		a, err := netip.ParseAddr(f)
		if err != nil {
			return nil, fmt.Errorf("TRUST_PROXY entry %q is not an IP address or CIDR (e.g. 172.18.0.0/16)", f)
		}
		a = a.Unmap()
		out = append(out, netip.PrefixFrom(a, a.BitLen()))
	}
	return out, nil
}
