// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"testing"
)

// API-CONN-COLOR: an account keeps its own colour for a connection, the list
// shows it as "color", and "" takes it away; a connection the account can't
// see is not found.
func TestConnectionColor(t *testing.T) {
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	id := createConnection(t, e, admin, driverInput(t, root, "c-postgres", "postgres"))["id"].(string)
	path := "/api/connections/" + id + "/color"

	colorOf := func(s *session) any {
		t.Helper()
		w := e.request("GET", "/api/connections", nil, s, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		for _, x := range decode(t, w)["connections"].([]any) {
			if m := x.(map[string]any); m["id"] == id {
				return m["color"]
			}
		}
		return nil
	}

	if w := e.request("PUT", path, map[string]any{"color": "#3F6FB5"}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("set: %d %s", w.Code, w.Body)
	}
	if got := colorOf(admin); got != "#3f6fb5" {
		t.Fatalf("color = %v, want #3f6fb5", got)
	}
	for _, bad := range []string{"red", "#12345", "#12345g", "url(x)"} {
		if w := e.request("PUT", path, map[string]any{"color": bad}, admin, nil); w.Code != http.StatusBadRequest {
			t.Fatalf("color %q: %d %s", bad, w.Code, w.Body)
		}
	}
	if w := e.request("PUT", path, map[string]any{"color": "#a8556f"}, member, nil); w.Code != http.StatusNotFound {
		t.Fatalf("member without a grant: %d %s", w.Code, w.Body)
	}
	if w := e.request("PUT", "/api/connections/nope/color", map[string]any{"color": "#a8556f"}, admin, nil); w.Code != http.StatusNotFound {
		t.Fatalf("unknown connection: %d %s", w.Code, w.Body)
	}
	if w := e.request("PUT", path, map[string]any{"color": ""}, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("clear: %d %s", w.Code, w.Body)
	}
	if got := colorOf(admin); got != nil {
		t.Fatalf("cleared color = %v", got)
	}
}
