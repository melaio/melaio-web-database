// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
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

func TestDeleteUser(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	member := e.inviteAndAccept(admin, "member@example.com")
	memberID := member.user["id"].(string)
	adminID := admin.user["id"].(string)

	if w := e.request("DELETE", "/api/users/"+adminID, nil, member, nil); w.Code != http.StatusForbidden {
		t.Fatalf("non-admin: %d %s", w.Code, w.Body)
	}
	if w := e.request("DELETE", "/api/users/"+adminID, nil, admin, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("self: %d %s", w.Code, w.Body)
	}
	if w := e.request("DELETE", "/api/users/"+memberID, nil, admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if w := e.request("DELETE", "/api/users/"+memberID, nil, admin, nil); w.Code != http.StatusNotFound {
		t.Fatalf("again: %d %s", w.Code, w.Body)
	}
	if w := e.request("GET", "/api/auth/me", nil, member, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("deleted user's session still works: %d %s", w.Code, w.Body)
	}
	users := decode(t, e.request("GET", "/api/users", nil, admin, nil))["users"].([]any)
	if len(users) != 1 {
		t.Fatalf("users: %v", users)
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

type fakeMailer struct {
	to, subject, body string
	err               error
}

func (m *fakeMailer) Send(_ context.Context, to, subject, body string) error {
	m.to, m.subject, m.body = to, subject, body
	return m.err
}

func TestInviteEmailsTheLink(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	if me := decode(t, e.request("GET", "/api/auth/me", nil, admin, nil)); me["mailConfigured"] != false {
		t.Fatalf("mail without SMTP: %v", me)
	}
	box := &fakeMailer{}
	e.api.mail = box
	w := e.request("POST", "/api/users/invite", map[string]string{"email": "person@example.com"}, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body)
	}
	out := decode(t, w)
	if out["emailSent"] != true {
		t.Fatalf("emailSent: %v", out)
	}
	link, _ := out["link"].(string)
	if !strings.Contains(link, "/join?token=") {
		t.Fatalf("link %q", link)
	}
	if box.to != "person@example.com" || !strings.Contains(box.body, link) {
		t.Fatalf("mail to %q: %q", box.to, box.body)
	}
	if me := decode(t, e.request("GET", "/api/auth/me", nil, admin, nil)); me["mailConfigured"] != true {
		t.Fatalf("mailConfigured: %v", me)
	}
}

func TestInviteSurvivesMailFailure(t *testing.T) {
	e := newEnv(t, nil)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	e.api.mail = &fakeMailer{err: errors.New("relay refused")}
	w := e.request("POST", "/api/users/invite", map[string]string{"email": "person@example.com"}, admin, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("invite: %d %s", w.Code, w.Body)
	}
	out := decode(t, w)
	if out["emailSent"] != false || out["emailError"] == nil {
		t.Fatalf("a failed email must still give the link: %v", out)
	}
	if link, _ := out["link"].(string); !strings.Contains(link, "token=") {
		t.Fatalf("link %q", link)
	}
}
