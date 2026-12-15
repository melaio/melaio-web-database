// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// US-P7.3.1: a share link for accounts picked by email (API-SHARE-CREATE,
// API-SHARE-OPEN, API-SHARE-LIST, SCR-DBW-SHARE).

// peopleLinks are the bodies of API-SHARE-CREATE for a snapshot and a ref link
// for emails.
func (f *shareFixture) peopleLinks(refConn string, emails ...string) map[string]map[string]any {
	out := f.expiring(refConn, nil)
	for _, body := range out {
		body["audience"], body["emails"] = "people", emails
	}
	return out
}

// shareOK makes the link of body as the member and returns the answer.
func (f *shareFixture) shareOK(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	w := f.e.request("POST", "/api/shares", body, f.member, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("create %v for %v %v: %d %s", body["kind"], body["audience"], body["emails"], w.Code, w.Body)
	}
	return decode(t, w)
}

func (f *shareFixture) disable(t *testing.T, s *session) {
	t.Helper()
	if w := f.e.request("POST", "/api/users/"+s.user["id"].(string)+"/disable", nil, f.admin, nil); w.Code != http.StatusOK {
		t.Fatalf("disable: %d %s", w.Code, w.Body)
	}
}

// opener checks what opening a link answers on API-SHARE-OPEN and its page.
func (f *shareFixture) opener(t *testing.T) func(what, token string, s *session, api, page int) {
	pe := f.pageServer(t)
	return func(what, token string, s *session, api, page int) {
		t.Helper()
		unknown := strings.Repeat("A", len(token))
		w := f.e.request("GET", "/api/shares/"+token, nil, s, nil)
		if w.Code != api {
			t.Errorf("%s: API-SHARE-OPEN %d %s, want %d", what, w.Code, w.Body, api)
		}
		if want := f.e.request("GET", "/api/shares/"+unknown, nil, s, nil); api == http.StatusNotFound && w.Body.String() != want.Body.String() {
			t.Errorf("%s: %q, want %q as for an unknown token", what, w.Body, want.Body)
		}
		p := pe.request("GET", "/share/"+token, nil, s, nil)
		if p.Code != page {
			t.Errorf("%s: page %d, want %d", what, p.Code, page)
		}
		if loc, want := p.Header().Get("Location"), "/login.html#next="+url.QueryEscape("/share/"+token); page == http.StatusFound && loc != want {
			t.Errorf("%s: sent to %q, want %q", what, loc, want)
		}
	}
}

// AC1, AC2: the two recipients and the sharer open the link; any other
// account, an admin too, gets the 404 of an unknown token, and a signed-out
// visitor goes to the login page.
func TestSharePeopleOpen(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	ann := f.e.inviteAndAccept(f.admin, "ann@example.com")
	bob := f.e.inviteAndAccept(f.admin, "bob@example.com")
	eve := f.e.inviteAndAccept(f.admin, "eve@example.com")
	open := f.opener(t)
	for kind, body := range f.peopleLinks(conn, " Ann@Example.com ", "bob@example.com", "ann@example.com") {
		made := f.shareOK(t, body)
		if made["audience"] != "people" || made["public"] != false {
			t.Errorf("%s: answered audience %v, public %v", kind, made["audience"], made["public"])
		}
		token := made["token"].(string)
		ran := f.e.api.refs.ran.Load()
		open(kind+", another account", token, eve, http.StatusNotFound, http.StatusNotFound)
		open(kind+", an admin", token, f.admin, http.StatusNotFound, http.StatusNotFound)
		open(kind+", signed out", token, nil, http.StatusUnauthorized, http.StatusFound)
		if n := f.e.api.refs.ran.Load(); n != ran {
			t.Errorf("%s: a refused open ran the query", kind)
		}
		open(kind+", first recipient", token, ann, http.StatusOK, http.StatusOK)
		open(kind+", second recipient", token, bob, http.StatusOK, http.StatusOK)
		open(kind+", the sharer", token, f.member, http.StatusOK, http.StatusOK)
		// The result a recipient's open cached is not for the others either.
		open(kind+", another account after a recipient", token, eve, http.StatusNotFound, http.StatusNotFound)
	}
	for _, s := range f.mine(t) {
		if s["audience"] != "people" || asJSON(t, s["emails"]) != `["ann@example.com","bob@example.com"]` {
			t.Errorf("My shares: audience %v, emails %v", s["audience"], s["emails"])
		}
	}
}

// AC3: emails with no account or a disabled one are a 400 that lists them; no
// link is made and nobody gets an email.
func TestSharePeopleNoAccount(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	f.e.inviteAndAccept(f.admin, "ann@example.com")
	f.disable(t, f.e.inviteAndAccept(f.admin, "gone@example.com"))
	box := &shareMailbox{}
	f.e.api.mail = box
	for kind, body := range f.peopleLinks(conn, "nobody@example.com", "ann@example.com", "gone@example.com") {
		w := f.e.request("POST", "/api/shares", body, f.member, nil)
		got := decode(t, w)
		if w.Code != http.StatusBadRequest || got["reason"] != "no_account" || asJSON(t, got["emails"]) != `["nobody@example.com","gone@example.com"]` {
			t.Errorf("%s: %d %s, want 400 no_account with the two emails", kind, w.Code, w.Body)
		}
	}
	if n := f.shareCount(t, "1 = 1"); n != 0 || len(box.sent) != 0 {
		t.Fatalf("%d links made, %d emails sent, want none", n, len(box.sent))
	}
}

// AC4: audience people takes 1 to 50 emails.
func TestSharePeopleCount(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	many := make([]string, 51)
	for i := range many {
		many[i] = fmt.Sprintf("user%d@example.com", i)
		if _, err := f.e.st.CreateUser(context.Background(), many[i], "hash"); err != nil {
			t.Fatal(err)
		}
	}
	for what, emails := range map[string][]string{"none": nil, "empty": {}, "blank": {"", " "}, "51": many} {
		for kind, body := range f.peopleLinks(conn, emails...) {
			w := f.e.request("POST", "/api/shares", body, f.member, nil)
			if w.Code != http.StatusBadRequest || decode(t, w)["reason"] != "recipients" {
				t.Errorf("%s, emails %s: %d %s, want 400 recipients", kind, what, w.Code, w.Body)
			}
		}
	}
	if n := f.shareCount(t, "1 = 1"); n != 0 {
		t.Fatalf("%d links made", n)
	}
	for _, body := range f.peopleLinks(conn, many[:50]...) {
		f.shareOK(t, body)
	}
}

// AC5: once the last recipient's account is deleted the link still opens for
// the sharer only.
func TestSharePeopleLastRecipientDeleted(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	ann := f.e.inviteAndAccept(f.admin, "ann@example.com")
	eve := f.e.inviteAndAccept(f.admin, "eve@example.com")
	tokens := map[string]string{}
	for kind, body := range f.peopleLinks(conn, "ann@example.com") {
		tokens[kind] = f.shareOK(t, body)["token"].(string)
	}
	if w := f.e.request("DELETE", "/api/users/"+ann.user["id"].(string), nil, f.admin, nil); w.Code != http.StatusOK {
		t.Fatalf("delete the recipient: %d %s", w.Code, w.Body)
	}
	var left int
	if err := f.e.st.DB.QueryRow(`SELECT COUNT(*) FROM db_share_recipient`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("%d recipients left (%v), want none", left, err)
	}
	open := f.opener(t)
	for kind, token := range tokens {
		open(kind+", another account", token, eve, http.StatusNotFound, http.StatusNotFound)
		open(kind+", an admin", token, f.admin, http.StatusNotFound, http.StatusNotFound)
		open(kind+", the sharer", token, f.member, http.StatusOK, http.StatusOK)
	}
}

// AC6: a disabled recipient's next open is refused, and they can't sign in
// again; the other recipient still opens the link.
func TestSharePeopleRecipientDisabled(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	ann := f.e.inviteAndAccept(f.admin, "ann@example.com")
	bob := f.e.inviteAndAccept(f.admin, "bob@example.com")
	open := f.opener(t)
	tokens := map[string]string{}
	for kind, body := range f.peopleLinks(conn, "ann@example.com", "bob@example.com") {
		tokens[kind] = f.shareOK(t, body)["token"].(string)
		open(kind+", before", tokens[kind], ann, http.StatusOK, http.StatusOK)
	}
	f.disable(t, ann)
	for kind, token := range tokens {
		open(kind+", disabled", token, ann, http.StatusUnauthorized, http.StatusFound)
		open(kind+", the other recipient", token, bob, http.StatusOK, http.StatusOK)
	}
	if s, w := f.e.login("ann@example.com", goodPassword); s != nil {
		t.Fatalf("a disabled recipient signed in: %d", w.Code)
	}
}

// shareMailbox is a Mailer safe for emails sent at the same time; it refuses
// the address fail.
type shareMailbox struct {
	mu   sync.Mutex
	fail string
	sent map[string][]string // bodies by address
}

func (m *shareMailbox) Send(_ context.Context, to, _, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if to == m.fail {
		return errors.New("relay refused")
	}
	if m.sent == nil {
		m.sent = map[string][]string{}
	}
	m.sent[to] = append(m.sent[to], body)
	return nil
}

// AC7: each recipient gets one email with the link and its expiry.
func TestSharePeopleEmails(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	var emails []string
	for i := range shareMailConns + 2 { // more than are sent at the same time
		emails = append(emails, fmt.Sprintf("user%d@example.com", i))
		if _, err := f.e.st.CreateUser(context.Background(), emails[i], "hash"); err != nil {
			t.Fatal(err)
		}
	}
	public, err := url.Parse("https://db.example.com")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		public *url.URL
		origin string
	}{{nil, "http://example.com"}, {public, "https://db.example.com"}} {
		f.e.api.cfg.PublicURL = c.public
		for kind, body := range f.peopleLinks(conn, emails...) {
			box := &shareMailbox{}
			f.e.api.mail = box
			made := f.shareOK(t, body)
			if made["emailSent"] != true {
				t.Errorf("%s: emailSent %v, want true", kind, made["emailSent"])
			}
			link := c.origin + made["path"].(string)
			expires := time.UnixMilli(int64(made["expiresAt"].(float64))).UTC().Format("2 January 2006 15:04 UTC")
			if len(box.sent) != len(emails) {
				t.Errorf("%s: emails to %d people, want %d", kind, len(box.sent), len(emails))
			}
			for _, to := range emails {
				if got := box.sent[to]; len(got) != 1 || !strings.Contains(got[0], link) || !strings.Contains(got[0], expires) {
					t.Errorf("%s: emails to %s %q, want one with %s and %s", kind, to, got, link, expires)
				}
			}
		}
	}
}

// AC7: when an email fails the link is made and opens, the others get theirs
// and emailSent is false. Without SMTP, or for another audience, nothing is
// sent and the answer has no emailSent.
func TestSharePeopleEmailFails(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	f.e.inviteAndAccept(f.admin, "ann@example.com")
	bob := f.e.inviteAndAccept(f.admin, "bob@example.com")
	for kind, body := range f.peopleLinks(conn, "ann@example.com", "bob@example.com") {
		f.e.api.mail = nil
		if made := f.shareOK(t, body); made["emailSent"] != nil {
			t.Errorf("%s without SMTP: emailSent %v", kind, made["emailSent"])
		}
		box := &shareMailbox{fail: "bob@example.com"}
		f.e.api.mail = box
		made := f.shareOK(t, body)
		if made["emailSent"] != false || len(box.sent["ann@example.com"]) != 1 {
			t.Errorf("%s: emailSent %v, emails %v, want false and Ann's", kind, made["emailSent"], box.sent)
		}
		if w := f.e.request("GET", "/api/shares/"+made["token"].(string), nil, bob, nil); w.Code != http.StatusOK {
			t.Errorf("%s: the link whose email failed: %d %s", kind, w.Code, w.Body)
		}
	}
	box := &shareMailbox{}
	f.e.api.mail = box
	for _, body := range f.expiring(conn, nil) {
		if made := f.shareOK(t, body); made["emailSent"] != nil || len(box.sent) != 0 {
			t.Errorf("a link for every account: emailSent %v, emails %v", made["emailSent"], box.sent)
		}
	}
}

// AC8: people and signed_in need share, public needs share_public. Without the
// grant an email with no account is a 403 too, so it tells nothing about it.
func TestShareAudienceNeedsGrant(t *testing.T) {
	for _, c := range []struct {
		name   string
		grants []string
		want   map[string]int
	}{
		{"no share", []string{"query"}, map[string]int{"people": 403, "signed_in": 403, "public": 403}},
		{"share", []string{"query", "share"}, map[string]int{"people": 201, "signed_in": 201, "public": 403}},
		{"share_public", []string{"query", "share_public"}, map[string]int{"people": 201, "signed_in": 201, "public": 201}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newShareFixture(t)
			f.giveRole(t, "sharers", roleGrant(f.staging, []string{"*"}, c.grants, "ro"))
			f.setSwitch(t, true)
			made := 0
			for audience, want := range c.want {
				for kind, body := range f.expiring(f.staging, nil) {
					body["audience"] = audience
					if audience == "people" {
						body["emails"] = []string{"admin@example.com"}
						if want == http.StatusForbidden {
							body["emails"] = []string{"nobody@example.com"}
						}
					}
					w := f.e.request("POST", "/api/shares", body, f.member, nil)
					if w.Code != want {
						t.Errorf("%s for %s: %d %s, want %d", kind, audience, w.Code, w.Body, want)
					}
					if w.Code == http.StatusCreated {
						made++
						if got := decode(t, w); got["audience"] != audience || got["public"] != (audience == "public") {
							t.Errorf("%s for %s: answered audience %v, public %v", kind, audience, got["audience"], got["public"])
						}
					}
				}
			}
			if n := f.shareCount(t, "1 = 1"); n != made {
				t.Errorf("%d links kept, %d answered 201", n, made)
			}
		})
	}
}

// An unknown audience, or emails with an audience they don't limit, makes no
// link; with no audience sent, public decides.
func TestShareAudienceRead(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	for _, sent := range []map[string]any{
		{"audience": "everyone"}, {"audience": "signed_in", "emails": []string{"admin@example.com"}}, {"emails": []string{"admin@example.com"}},
	} {
		body := f.expiring(f.staging, nil)["snapshot"]
		for k, v := range sent {
			body[k] = v
		}
		if w := f.e.request("POST", "/api/shares", body, f.member, nil); w.Code != http.StatusBadRequest || decode(t, w)["reason"] != "audience" {
			t.Errorf("%v: %d %s, want 400 audience", sent, w.Code, w.Body)
		}
	}
	if n := f.shareCount(t, "1 = 1"); n != 0 {
		t.Fatalf("%d links made", n)
	}
	for public, want := range map[bool]string{false: "signed_in", true: "public"} {
		if got := decode(t, f.snapshot(public, pageRows))["audience"]; got != want {
			t.Errorf("public %v: audience %v, want %s", public, got, want)
		}
	}
}

// AC9: the audit row of a creation has the audience and the recipients' emails.
func TestShareAudienceAudit(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	f.e.inviteAndAccept(f.admin, "ann@example.com")
	n := 0
	for audience, emails := range map[string][]string{"people": {"ann@example.com", "admin@example.com"}, "signed_in": nil, "public": nil} {
		for kind, body := range f.expiring(conn, nil) {
			body["audience"], body["emails"] = audience, emails
			f.shareOK(t, body)
			n++
			rows := auditRows(t, f.e, "API-SHARE-CREATE")
			if len(rows) != n {
				t.Fatalf("%d audit rows for %d links", len(rows), n)
			}
			found := false
			for _, row := range rows {
				has := func(s string) bool { return strings.Contains(row.Statement, s) }
				if has("share "+kind) && has("audience "+audience) && !slices.ContainsFunc(emails, func(e string) bool { return !has(e) }) {
					found = row.UserEmail == "member@example.com"
				}
			}
			if !found {
				t.Errorf("no audit row of the member has %s, audience %s and %v", kind, audience, emails)
			}
		}
	}
}
