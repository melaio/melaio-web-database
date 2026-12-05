// SPDX-License-Identifier: AGPL-3.0-only

package config

import (
	"bytes"
	"encoding/base64"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func noFile(string) ([]byte, error) { return nil, os.ErrNotExist }

var goodKey = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))

func wantErr(t *testing.T, m map[string]string, parts ...string) {
	t.Helper()
	_, err := Load(env(m), noFile)
	if err == nil {
		t.Fatalf("Load(%v): want error", m)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not mention %q", err, p)
		}
	}
}

func TestMasterKeyMissing(t *testing.T) {
	wantErr(t, nil, "MASTER_KEY is not set", "MASTER_KEY_FILE", "openssl rand -base64 32")
}

func TestMasterKeyWrongLength(t *testing.T) {
	wantErr(t, map[string]string{"MASTER_KEY": base64.StdEncoding.EncodeToString(make([]byte, 16))}, "exactly 32 bytes, got 16")
	wantErr(t, map[string]string{"MASTER_KEY": base64.StdEncoding.EncodeToString(make([]byte, 33))}, "exactly 32 bytes, got 33")
}

func TestMasterKeyNotBase64(t *testing.T) {
	wantErr(t, map[string]string{"MASTER_KEY": "not*base64!"}, "not valid base64")
}

func TestMasterKeyBothSet(t *testing.T) {
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "MASTER_KEY_FILE": "/k"}, "keep only one")
}

func TestMasterKeyFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "key")
	if err := os.WriteFile(file, []byte(goodKey+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(env(map[string]string{"MASTER_KEY_FILE": file}), os.ReadFile)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.MasterKey) != MasterKeySize {
		t.Fatalf("key length %d", len(c.MasterKey))
	}
	wantErr(t, map[string]string{"MASTER_KEY_FILE": "/nonexistent/key"}, "MASTER_KEY_FILE", "cannot be read")
}

func TestDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8083" || c.DataDir != "/data" || c.WebDir != "/app/web" || c.DatabaseURL != "" {
		t.Fatalf("defaults: %+v", c)
	}
	if c.SecureCookies() || c.PublicOrigin() != "" || c.OIDCRedirectURL() != "" {
		t.Fatal("no PUBLIC_URL must mean no Secure cookie and no OIDC callback")
	}
}

func TestPublicURL(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "https://db.example.com/"}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if !c.SecureCookies() {
		t.Error("https PUBLIC_URL must set Secure cookies")
	}
	if got := c.PublicOrigin(); got != "https://db.example.com" {
		t.Errorf("PublicOrigin = %q", got)
	}
	if got := c.OIDCRedirectURL(); got != "https://db.example.com/auth/oidc/callback" {
		t.Errorf("OIDCRedirectURL = %q", got)
	}

	c, err = Load(env(map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "http://10.0.0.5:8080"}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if c.SecureCookies() {
		t.Error("http PUBLIC_URL must not set Secure cookies")
	}

	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "db.example.com"}, "PUBLIC_URL")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "https://example.com/db"}, "must not have a path")
}

func TestTrustProxy(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey, "TRUST_PROXY": "10.0.0.1, 172.18.0.0/16"}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{
		"10.0.0.1":        true,
		"::ffff:10.0.0.1": true,
		"172.18.3.4":      true,
		"10.0.0.2":        false,
		"203.0.113.7":     false,
	} {
		if got := c.IsTrustedProxy(netip.MustParseAddr(ip)); got != want {
			t.Errorf("IsTrustedProxy(%s) = %v, want %v", ip, got, want)
		}
	}
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "TRUST_PROXY": "proxy.local"}, "TRUST_PROXY")
}

func TestMaxRowsAndSessionIdle(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxRowsOrDefault() != 10000 || c.DBSessionIdleOrDefault() != 15*time.Minute {
		t.Fatalf("defaults: %d %s", c.MaxRowsOrDefault(), c.DBSessionIdleOrDefault())
	}
	c, err = Load(env(map[string]string{"MASTER_KEY": goodKey, "MAX_ROWS": "50", "DB_SESSION_IDLE": "2m"}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if c.MaxRowsOrDefault() != 50 || c.DBSessionIdleOrDefault() != 2*time.Minute {
		t.Fatalf("values: %d %s", c.MaxRowsOrDefault(), c.DBSessionIdleOrDefault())
	}
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "MAX_ROWS": "0"}, "MAX_ROWS")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "DB_SESSION_IDLE": "soon"}, "DB_SESSION_IDLE")
}

func TestDatabaseURL(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey, "DATABASE_URL": "postgres://u:p@db/x"}), noFile)
	if err != nil || c.DatabaseURL == "" {
		t.Fatalf("postgres URL: %v", err)
	}
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "DATABASE_URL": "mysql://u@db/x"}, "DATABASE_URL")
}

func TestAdminSeed(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey, "ADMIN_EMAIL": "admin@example.com", "ADMIN_PASSWORD_FILE": "/run/secrets/admin"}), noFile)
	if err != nil || c.AdminEmail != "admin@example.com" || c.AdminPasswordFile != "/run/secrets/admin" {
		t.Fatalf("admin seed: %+v %v", c, err)
	}
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "ADMIN_EMAIL": "admin@example.com"}, "ADMIN_PASSWORD_FILE", "together")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "ADMIN_PASSWORD_FILE": "/x"}, "ADMIN_EMAIL", "together")
}

func TestSMTP(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey, "SMTP_HOST": "smtp.example.com", "SMTP_FROM": "no-reply@example.com"}), noFile)
	if err != nil || !c.SMTPEnabled() || c.SMTPPort != 587 {
		t.Fatalf("smtp defaults: %+v %v", c, err)
	}
	c, err = Load(env(map[string]string{"MASTER_KEY": goodKey, "SMTP_HOST": "smtp.example.com", "SMTP_PORT": "465", "SMTP_USER": "me@example.com", "SMTP_PASSWORD": "secret"}), noFile)
	if err != nil || c.SMTPPort != 465 || c.SMTPFrom != "me@example.com" {
		t.Fatalf("smtp from the login: %+v %v", c, err)
	}
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "SMTP_USER": "u"}, "SMTP_HOST")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "SMTP_HOST": "smtp.example.com", "SMTP_PASSWORD": "p"}, "SMTP_USER", "SMTP_PASSWORD")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "SMTP_HOST": "smtp.example.com", "SMTP_FROM": "nope"}, "SMTP_FROM")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "SMTP_HOST": "smtp.example.com", "SMTP_PORT": "0", "SMTP_FROM": "a@example.com"}, "SMTP_PORT")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "SMTP_HOST": "smtp.example.com", "SMTP_FROM": "a@example.com", "SMTP_PASSWORD_FILE": "/nonexistent/pw"}, "SMTP_PASSWORD_FILE")
}

func TestAuditRetention(t *testing.T) {
	c, err := Load(env(map[string]string{"MASTER_KEY": goodKey}), noFile)
	if err != nil || c.AuditRetentionDays != 365 {
		t.Fatalf("default retention: %d %v", c.AuditRetentionDays, err)
	}
	c, err = Load(env(map[string]string{"MASTER_KEY": goodKey, "AUDIT_RETENTION_DAYS": "30"}), noFile)
	if err != nil || c.AuditRetentionDays != 30 {
		t.Fatalf("configured retention: %d %v", c.AuditRetentionDays, err)
	}
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "AUDIT_RETENTION_DAYS": "0"}, "AUDIT_RETENTION_DAYS")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "AUDIT_RETENTION_DAYS": "soon"}, "AUDIT_RETENTION_DAYS")
}
