// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestUserList(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	if w := e.request("GET", "/api/users", nil, nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d %s", w.Code, w.Body)
	}
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	if w := e.request("GET", "/api/users", nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin: %d %s", w.Code, w.Body)
	}
	memberID := member.user["id"].(string)
	if w := e.request("POST", "/api/users/"+memberID+"/disable", nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}

	w := e.request("GET", "/api/users", nil, admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("admin: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "password") {
		t.Fatalf("the list leaks a password: %s", w.Body)
	}
	users := decode(t, w)["users"].([]any)
	if len(users) != 2 {
		t.Fatalf("users: %v", users)
	}
	byEmail := map[string]map[string]any{}
	for _, raw := range users {
		u := raw.(map[string]any)
		byEmail[u["email"].(string)] = u
	}
	if u := byEmail["admin@example.com"]; u == nil || u["isAdmin"] != true || u["disabled"] != false {
		t.Fatalf("admin: %v", u)
	}
	if u := byEmail["member@example.com"]; u == nil || u["isAdmin"] != false || u["disabled"] != true {
		t.Fatalf("disabled member: %v", u)
	}
	if fields := byEmail["admin@example.com"]; len(fields) != 5 {
		t.Fatalf("user fields: %v", fields)
	}
}

func TestCreateUser(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	body := map[string]any{"email": "Member@Example.com", "password": "first-password"}

	if w := e.request("POST", "/api/users", body, nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d %s", w.Code, w.Body)
	}
	w := e.request("POST", "/api/users", body, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	u := decode(t, w)["user"].(map[string]any)
	if u["email"] != "member@example.com" || u["isAdmin"] != false || u["mustChangePassword"] != true {
		t.Fatalf("user: %v", u)
	}
	if w := e.request("POST", "/api/users", body, admin, nil); w.Code != http.StatusConflict {
		t.Fatalf("duplicate: %d %s", w.Code, w.Body)
	}

	member := e.loginOK("member@example.com", "first-password")
	if w := e.request("GET", "/api/connections", nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("before the change: %d %s", w.Code, w.Body)
	}
	if w := e.request("POST", "/api/auth/password", map[string]string{"currentPassword": "first-password", "newPassword": "second-password"}, member, nil); w.Code != http.StatusOK {
		t.Fatalf("change password: %d %s", w.Code, w.Body)
	}
	me := decode(t, e.request("GET", "/api/auth/me", nil, member, nil))
	if me["user"].(map[string]any)["mustChangePassword"] != false {
		t.Fatalf("still forced: %v", me)
	}
	if w := e.request("GET", "/api/connections", nil, member, nil); w.Code != http.StatusOK {
		t.Fatalf("after the change: %d %s", w.Code, w.Body)
	}
}
