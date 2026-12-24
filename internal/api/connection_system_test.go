// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"net/http"
	"testing"
)

// listedShowSystem is a connection's showSystem in the admin's API-CONN-LIST.
func listedShowSystem(t *testing.T, e *env, admin *session, id string) any {
	t.Helper()
	for _, c := range decode(t, e.request("GET", "/api/connections", nil, admin, nil))["connections"].([]any) {
		if m := c.(map[string]any); m["id"] == id {
			return m["showSystem"]
		}
	}
	t.Fatalf("connection %s is not listed", id)
	return nil
}

// US-P6.2.1 AC2: API-CONN-SAVE keeps showSystem, off when it isn't sent, and
// API-CONN-LIST gives it back; an engine with no system schemas stays off.
func TestConnectionShowSystem(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)

	for driver, keeps := range map[string]bool{
		"postgres": true, "mysql": true, "clickhouse": true,
		"sqlite": false, "mongodb": false, "redis": false, "elasticsearch": false, "s3": false, "kafka": false,
	} {
		t.Run(driver, func(t *testing.T) {
			in := driverInput(t, root, "c-"+driver, driver)
			c := createConnection(t, e, admin, in)
			id := c["id"].(string)
			if got := listedShowSystem(t, e, admin, id); c["showSystem"] != false || got != false {
				t.Fatalf("not sent: saved %v, listed %v, want false", c["showSystem"], got)
			}
			for _, on := range []bool{true, false} {
				in["showSystem"] = on
				w := e.request("PUT", "/api/connections/"+id, in, admin, nil)
				if w.Code != http.StatusOK {
					t.Fatalf("save: %d %s", w.Code, w.Body)
				}
				saved := decode(t, w)["connection"].(map[string]any)["showSystem"]
				if got := listedShowSystem(t, e, admin, id); saved != (on && keeps) || got != (on && keeps) {
					t.Fatalf("sent %v: saved %v, listed %v, want %v", on, saved, got, on && keeps)
				}
			}
			in["name"], in["showSystem"] = "new-"+driver, true
			if c := createConnection(t, e, admin, in); c["showSystem"] != keeps {
				t.Fatalf("created with it on: %v, want %v", c["showSystem"], keeps)
			}
		})
	}
}

// Saving only a connection's parameters leaves showSystem as it is.
func TestConnectionShowSystemKeptBySetParams(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	in := driverInput(t, root, "pg", "postgres")
	in["showSystem"] = true
	id := createConnection(t, e, admin, in)["id"].(string)
	if _, err := e.api.connections.SetParams(context.Background(), id, "sslmode=require"); err != nil {
		t.Fatal(err)
	}
	if got := listedShowSystem(t, e, admin, id); got != true {
		t.Fatalf("after SetParams: %v, want true", got)
	}
}

// US-P6.2.1 AC3: someone who isn't an admin can't create or change a
// connection with showSystem: 403, and nothing changes.
func TestConnectionShowSystemNeedsAdmin(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	in := driverInput(t, root, "pg", "postgres")
	id := createConnection(t, e, admin, in)["id"].(string)

	in["showSystem"] = true
	if w := e.request("PUT", "/api/connections/"+id, in, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("member update: %d %s, want 403", w.Code, w.Body)
	}
	in["name"] = "another"
	if w := e.request("POST", "/api/connections", in, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("member create: %d %s, want 403", w.Code, w.Body)
	}
	if got := listedShowSystem(t, e, admin, id); got != false {
		t.Fatalf("after the refused update: %v, want false", got)
	}
	if n := len(decode(t, e.request("GET", "/api/connections", nil, admin, nil))["connections"].([]any)); n != 1 {
		t.Fatalf("after the refused create: %d connections, want 1", n)
	}
}
