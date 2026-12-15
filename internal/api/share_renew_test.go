// SPDX-License-Identifier: Apache-2.0

package api

import (
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// US-P7.2.2: the expiry in My shares, renewing a link and ending one
// (API-SHARE-LIST, API-SHARE-RENEW, API-SHARE-DELETE).

type madeLink struct {
	id, token, conn string
	public          bool
}

// everyLink makes one link of each kind and visibility, and of each kind for
// the admin as its picked recipient (US-P7.3.1), as the member.
func (f *shareFixture) everyLink(t *testing.T) map[string]madeLink {
	t.Helper()
	f.sharer(t)
	conn, _ := f.refConn(t, "shop", "ro", refRO)
	out := map[string]madeLink{}
	for who, sent := range map[string]map[string]any{
		"private": {"public": false}, "public": {"public": true}, "people": {"audience": "people", "emails": []string{"admin@example.com"}},
	} {
		for kind, body := range f.expiring(conn, nil) {
			maps.Copy(body, sent)
			w := f.e.request("POST", "/api/shares", body, f.member, nil)
			if w.Code != http.StatusCreated {
				t.Fatalf("make a %s %s: %d %s", who, kind, w.Code, w.Body)
			}
			got := decode(t, w)
			out[who+" "+kind] = madeLink{
				id: got["id"].(string), token: got["token"].(string), conn: body["connection"].(string), public: who == "public",
			}
		}
	}
	return out
}

// renew is API-SHARE-RENEW of share id; days nil sends none.
func (f *shareFixture) renew(id string, days any, s *session) *httptest.ResponseRecorder {
	body := map[string]any{}
	if days != nil {
		body["expiresInDays"] = days
	}
	return f.e.request("PUT", "/api/shares/"+id+"/expiry", body, s, nil)
}

func (f *shareFixture) openLink(token string) *httptest.ResponseRecorder {
	return f.e.request("GET", "/api/shares/"+token, nil, f.admin, nil)
}

func (f *shareFixture) expiryOf(t *testing.T, id string) int64 {
	t.Helper()
	var at int64
	if err := f.e.st.DB.QueryRow(`SELECT expires_at FROM db_share WHERE id = ?`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// AC1: My shares has the expiry of each link.
func TestShareRenewListExpiry(t *testing.T) {
	f := newShareFixture(t)
	links := f.everyLink(t)
	listed := map[string]any{}
	for _, s := range f.mine(t) {
		listed[s["id"].(string)] = s["expiresAt"]
	}
	for name, l := range links {
		if want := f.expiryOf(t, l.id); want == 0 || listed[l.id] != float64(want) {
			t.Errorf("%s: listed expiresAt %v, want %d", name, listed[l.id], want)
		}
	}
}

// AC2: the new expiry is 1, 7, 30 or 90 days from the renewal, longer or
// shorter than the old one, and the same token still opens the link.
func TestShareRenewDays(t *testing.T) {
	f := newShareFixture(t)
	for name, l := range f.everyLink(t) {
		for _, days := range []int{90, 30, 7, 1} {
			life := time.Duration(days) * 24 * time.Hour
			from := time.Now().Add(life).UnixMilli()
			w := f.renew(l.id, days, f.member)
			to := time.Now().Add(life).UnixMilli()
			if w.Code != http.StatusOK {
				t.Fatalf("%s, %d days: %d %s", name, days, w.Code, w.Body)
			}
			at, _ := decode(t, w)["expiresAt"].(float64)
			if int64(at) < from || int64(at) > to {
				t.Errorf("%s: expiresAt %d, want %d days from now", name, int64(at), days)
			}
			if kept := f.expiryOf(t, l.id); kept != int64(at) {
				t.Errorf("%s, %d days: the server keeps %d, answered %d", name, days, kept, int64(at))
			}
			if w := f.openLink(l.token); w.Code != http.StatusOK {
				t.Errorf("%s: the link after a renewal of %d days: %d %s", name, days, w.Code, w.Body)
			}
		}
	}
}

// AC2: a renewed link opens past the expiry it had before.
func TestShareRenewOutlivesOldExpiry(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	id, token := f.made(t, false, pageRows)
	old := time.Now().Add(2 * time.Second)
	if _, err := f.e.st.DB.Exec(`UPDATE db_share SET expires_at = ? WHERE id = ?`, old.UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	if w := f.renew(id, 1, f.member); w.Code != http.StatusOK {
		t.Fatalf("renew: %d %s", w.Code, w.Body)
	}
	time.Sleep(time.Until(old) + 10*time.Millisecond)
	if w := f.openLink(token); w.Code != http.StatusOK {
		t.Fatalf("the link past its old expiry: %d %s", w.Code, w.Body)
	}
}

// AC2: any other number of days, or none, is a 400 with reason expiry and
// leaves the expiry alone.
func TestShareRenewDaysRefused(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	id, _ := f.made(t, false, pageRows)
	before := f.expiryOf(t, id)
	for _, days := range []any{nil, 0, 91, -1, 2, 1.5, "7", true} {
		if w := f.renew(id, days, f.member); w.Code != http.StatusBadRequest || decode(t, w)["reason"] != "expiry" {
			t.Errorf("expiresInDays %v: %d %s, want 400 with reason expiry", days, w.Code, w.Body)
		}
	}
	if at := f.expiryOf(t, id); at != before {
		t.Fatalf("expiry moved from %d to %d", before, at)
	}
}

// AC3: another account's link, an expired one and an unknown id get the same
// 404, and no expiry moves.
func TestShareRenewNotFound(t *testing.T) {
	f := newShareFixture(t)
	links := f.everyLink(t)
	unknown := f.renew("nope", 7, f.member)
	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown id: %d %s, want 404", unknown.Code, unknown.Body)
	}
	check := func(what string, l madeLink, s *session) {
		t.Helper()
		before := f.expiryOf(t, l.id)
		if w := f.renew(l.id, 90, s); w.Code != http.StatusNotFound || w.Body.String() != unknown.Body.String() {
			t.Errorf("%s: %d %q, want 404 %q", what, w.Code, w.Body, unknown.Body)
		}
		if at := f.expiryOf(t, l.id); at != before {
			t.Errorf("%s: expiry moved from %d to %d", what, before, at)
		}
	}
	for name, l := range links {
		check(name+" of another account", l, f.admin)
		f.expire(t, l.token)
		check("expired "+name, l, f.member)
		if w := f.openLink(l.token); w.Code != http.StatusNotFound {
			t.Errorf("expired %s opens after the refused renewal: %d", name, w.Code)
		}
	}
}

// AC4: a sharer who may no longer share there gets 403 on Renew, and can still
// Remove or Stop the link.
func TestShareRenewNeedsShareGrant(t *testing.T) {
	setGrants := func(t *testing.T, f *shareFixture, links map[string]madeLink, functions ...string) {
		t.Helper()
		for role, conn := range map[string]string{"sharers": f.staging, "shop-sharers": links["private ref"].conn} {
			w := f.e.request("PUT", "/api/roles/"+f.roleID(t, role), map[string]any{"name": role, "grants": []map[string]any{
				roleGrant(conn, []string{"*"}, functions, "ro"),
			}}, f.admin, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("change role %s: %d %s", role, w.Code, w.Body)
			}
		}
	}
	for _, c := range []struct {
		name    string
		lose    func(*testing.T, *shareFixture, map[string]madeLink)
		private int // the answer to Renew on a private link; a public one is a 403
	}{
		{"share taken away", func(t *testing.T, f *shareFixture, l map[string]madeLink) { setGrants(t, f, l, "browse", "query") }, http.StatusForbidden},
		{"share_public taken away", func(t *testing.T, f *shareFixture, l map[string]madeLink) {
			setGrants(t, f, l, "browse", "query", "share")
		}, http.StatusOK},
		{"switch off", func(t *testing.T, f *shareFixture, _ map[string]madeLink) { f.setSwitch(t, false) }, http.StatusForbidden},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newShareFixture(t)
			links := f.everyLink(t)
			c.lose(t, f, links)
			for name, l := range links {
				want := c.private
				if l.public {
					want = http.StatusForbidden
				}
				before := f.expiryOf(t, l.id)
				if w := f.renew(l.id, 90, f.member); w.Code != want {
					t.Errorf("renew %s: %d %s, want %d", name, w.Code, w.Body, want)
				}
				if at := f.expiryOf(t, l.id); want == http.StatusForbidden && at != before {
					t.Errorf("%s: a refused renewal moved the expiry", name)
				}
				if code := f.remove(l.id, f.member).StatusCode; code != http.StatusOK {
					t.Errorf("end %s: %d, want 200", name, code)
				}
				if n := f.shareCount(t, "id = ?", l.id); n != 0 {
					t.Errorf("%s is still on the server", name)
				}
			}
		})
	}
}

// AC5: each renewal writes one audit row with the share's id and new expiry.
func TestShareRenewAudit(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	id, _ := f.made(t, false, pageRows)
	var want []string
	for _, days := range []int{30, 90} {
		w := f.renew(id, days, f.member)
		if w.Code != http.StatusOK {
			t.Fatalf("renew: %d %s", w.Code, w.Body)
		}
		at, _ := decode(t, w)["expiresAt"].(float64)
		want = append(want, time.UnixMilli(int64(at)).UTC().Format(time.RFC3339))
	}
	rows := auditRows(t, f.e, "API-SHARE-RENEW")
	if len(rows) != len(want) {
		t.Fatalf("%d audit rows for %d renewals", len(rows), len(want))
	}
	for _, expires := range want {
		n := 0
		for _, row := range rows {
			if strings.Contains(row.Statement, id) && strings.Contains(row.Statement, expires) {
				n++
				if row.UserEmail != "member@example.com" || row.Connection != f.staging {
					t.Errorf("audit row by %q on %q, want the member on staging", row.UserEmail, row.Connection)
				}
			}
		}
		if n != 1 {
			t.Errorf("%d audit rows with share %s and expiry %s, want 1", n, id, expires)
		}
	}
}

// AC6: Remove and Stop end a link of every kind and visibility: the next open
// is the 404 of an unknown token, from the API and the page, even when a ref
// link's result is cached.
func TestShareRenewEndEveryLink(t *testing.T) {
	f := newShareFixture(t)
	links := f.everyLink(t)
	pe := f.pageServer(t)
	viewer := pe.loginOK("admin@example.com", goodPassword)
	page := func(token string) int { return pe.request("GET", "/share/"+token, nil, viewer, nil).Code }
	for name, l := range links {
		if w := f.openLink(l.token); w.Code != http.StatusOK {
			t.Fatalf("open %s: %d %s", name, w.Code, w.Body)
		}
		if c := page(l.token); c != http.StatusOK {
			t.Fatalf("page of %s: %d", name, c)
		}
		if c := f.remove(l.id, f.member).StatusCode; c != http.StatusOK {
			t.Fatalf("end %s: %d", name, c)
		}
		unknown := f.openLink(strings.Repeat("A", len(l.token)))
		if w := f.openLink(l.token); w.Code != http.StatusNotFound || w.Body.String() != unknown.Body.String() {
			t.Errorf("%s once ended: %d %q, want 404 %q", name, w.Code, w.Body, unknown.Body)
		}
		if c := page(l.token); c != http.StatusNotFound {
			t.Errorf("page of %s once ended: %d, want 404", name, c)
		}
	}
}
