// SPDX-License-Identifier: AGPL-3.0-only
// OIDC configuration tests (US-DBS1.2.2).

package config

import (
	"strings"
	"testing"
)

func TestOIDCConfig(t *testing.T) {
	base := map[string]string{
		"MASTER_KEY":         goodKey,
		"PUBLIC_URL":         "https://db.example.com",
		"OIDC_ISSUER":        "https://accounts.example.com",
		"OIDC_CLIENT_ID":     "client",
		"OIDC_CLIENT_SECRET": "secret",
	}
	c, err := Load(env(base), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if !c.OIDCEnabled() {
		t.Fatal("OIDC must be enabled")
	}
	if got := c.OIDCRedirectURL(); got != "https://db.example.com/auth/oidc/callback" {
		t.Errorf("OIDCRedirectURL = %q", got)
	}

	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "https://db.example.com", "OIDC_ISSUER": "https://accounts.example.com"}, "must be set together")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "OIDC_ISSUER": "https://accounts.example.com", "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s"}, "PUBLIC_URL")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "https://db.example.com", "OIDC_ONLY": "true"}, "OIDC_ONLY")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "https://db.example.com", "OIDC_ISSUER": "not a url", "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s"}, "OIDC_ISSUER")
	wantErr(t, map[string]string{"MASTER_KEY": goodKey, "PUBLIC_URL": "https://db.example.com", "OIDC_ISSUER": "https://accounts.example.com", "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s", "OIDC_ALLOWED_DOMAINS": "nope"}, "OIDC_ALLOWED_DOMAINS")

	c, err = Load(env(map[string]string{
		"MASTER_KEY": goodKey, "PUBLIC_URL": "https://db.example.com",
		"OIDC_ISSUER": "https://accounts.example.com", "OIDC_CLIENT_ID": "c", "OIDC_CLIENT_SECRET": "s",
		"OIDC_ALLOWED_DOMAINS": "Example.com, @corp.example", "OIDC_ONLY": "true",
	}), noFile)
	if err != nil {
		t.Fatal(err)
	}
	if !c.OIDCOnly || strings.Join(c.OIDCAllowedDomains, ",") != "example.com,corp.example" {
		t.Fatalf("oidc settings: %+v", c)
	}
}
