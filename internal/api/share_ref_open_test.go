// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// US-P4.3.2: each open of a ref link checks the sharer's grants again, reuses
// a short cache, caps rows and rate-limits viewers (API-SHARE-OPEN).

type refClock struct{ t time.Time }

func (c *refClock) now() time.Time { return c.t }

// refLink makes the member's private ref link of query on a fresh connection
// "shop" and gives its id, its token, the connection and its file; the API's
// clock is the one it gives from then on.
func (f *shareFixture) refLink(t *testing.T, query string) (id, token, conn, file string, clock *refClock) {
	t.Helper()
	conn, file = f.refConn(t, "shop", "ro", refRO)
	w := f.ref(conn, query, true)
	if w.Code != http.StatusCreated {
		t.Fatalf("make the ref: %d %s", w.Code, w.Body)
	}
	made := decode(t, w)
	clock = &refClock{t: time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)}
	f.e.api.refs.now = clock.now
	return made["id"].(string), made["token"].(string), conn, file, clock
}

// openRef opens the link as the admin, from ip.
func (f *shareFixture) openRef(token, ip string) *httptest.ResponseRecorder {
	return f.e.request("GET", "/api/shares/"+token, nil, f.admin, func(r *http.Request) { r.RemoteAddr = ip })
}

func (f *shareFixture) roleID(t *testing.T, name string) string {
	t.Helper()
	for _, x := range decode(t, f.e.request("GET", "/api/roles", nil, f.admin, nil))["roles"].([]any) {
		if m := x.(map[string]any); m["name"] == name {
			return m["id"].(string)
		}
	}
	t.Fatalf("no role %s", name)
	return ""
}

// AC1: once the sharer loses query on the connection, the next open is an
// error and no query reaches the database, even while a result is cached.
func TestShareRefOpenRechecksGrants(t *testing.T) {
	f := newShareFixture(t)
	_, token, conn, _, clock := f.refLink(t, refShareSQL)
	const ip = "198.51.100.1:1000"
	if w := f.openRef(token, ip); w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	if n := f.e.api.refs.ran.Load(); n != 1 {
		t.Fatalf("%d queries for the first open, want 1", n)
	}

	// query taken away; share_public kept, so only the query grant is missing.
	w := f.e.request("PUT", "/api/roles/"+f.roleID(t, "shop-sharers"), map[string]any{"name": "shop-sharers", "grants": []map[string]any{
		roleGrant(conn, []string{"*"}, []string{"browse", "share_public"}, "ro"),
	}}, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("take query away: %d %s", w.Code, w.Body)
	}
	// Inside the cache's minute, then after it.
	for _, step := range []time.Duration{time.Second, 2 * time.Minute} {
		clock.t = clock.t.Add(step)
		w := f.openRef(token, ip)
		got := decode(t, w)
		if w.Code == http.StatusOK || got["rows"] != nil {
			t.Fatalf("open without query: %d %v, want an error and no rows", w.Code, got)
		}
	}
	if n := f.e.api.refs.ran.Load(); n != 1 {
		t.Fatalf("%d queries in all, want 1: one reached the database after query was taken away", n)
	}
}

// AC2: 100 opens in 60 seconds send one query; each answer says when its rows
// were fetched.
func TestShareRefOpenCache(t *testing.T) {
	f := newShareFixture(t)
	_, token, _, file, clock := f.refLink(t, refShareSQL)
	start := clock.t
	const ip = "198.51.100.2:2000"
	for i := 0; i < 100; i++ {
		if i == 1 {
			refExecSQLite(t, file, `INSERT INTO widget (name) VALUES ('delta')`)
		}
		w := f.openRef(token, ip)
		if w.Code != http.StatusOK {
			t.Fatalf("open %d: %d %s", i+1, w.Code, w.Body)
		}
		got := decode(t, w)
		if got["at"] != float64(start.UnixMilli()) || got["cached"] != (i > 0) {
			t.Fatalf("open %d: at %v cached %v, want at %d (the fetch) and cached after the first", i+1, got["at"], got["cached"], start.UnixMilli())
		}
		if g := asJSON(t, got["rows"]); g != `[[1,"alpha"],[2,"beta"],[3,"gamma"]]` {
			t.Fatalf("open %d: rows %s, want the cached ones", i+1, g)
		}
		clock.t = clock.t.Add(590 * time.Millisecond) // 100 opens in 59 s
	}
	if n := f.e.api.refs.ran.Load(); n != 1 {
		t.Fatalf("100 opens in 60 s sent %d queries, want 1", n)
	}

	// Past the cache: one more query, the new row, a new fetch time.
	clock.t = start.Add(refCacheTTL)
	got := decode(t, f.openRef(token, ip))
	if n := f.e.api.refs.ran.Load(); n != 2 || got["at"] != float64(clock.t.UnixMilli()) || got["cached"] != false {
		t.Fatalf("after the cache: %d queries, at %v cached %v", n, got["at"], got["cached"])
	}
	if g := asJSON(t, got["rows"]); !strings.Contains(g, "delta") {
		t.Fatalf("after the cache: rows %s, want the new row", g)
	}
}

// AC3: a query that gives more rows than the cap shows the cap and says it
// was cut.
func TestShareRefOpenCapsRows(t *testing.T) {
	f := newShareFixture(t)
	_, token, conn, file, _ := f.refLink(t, refShareSQL)
	refExecSQLite(t, file, `INSERT INTO widget (name) WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1500) SELECT 'w' || i FROM n`)
	got := decode(t, f.openRef(token, "198.51.100.3:3000"))
	rows, _ := got["rows"].([]any)
	if len(rows) != shareSnapshotRows || got["truncated"] != true || got["max"] != float64(shareSnapshotRows) {
		t.Fatalf("1503 rows: %d shown, truncated %v, max %v; want %d, true, %d", len(rows), got["truncated"], got["max"], shareSnapshotRows, shareSnapshotRows)
	}

	w := f.ref(conn, "SELECT id FROM widget WHERE id <= 3", true)
	if w.Code != http.StatusCreated {
		t.Fatalf("make the small ref: %d %s", w.Code, w.Body)
	}
	got = decode(t, f.openRef(decode(t, w)["token"].(string), "198.51.100.3:3000"))
	if rows, _ := got["rows"].([]any); len(rows) != 3 || got["truncated"] != false {
		t.Fatalf("3 rows: %d shown, truncated %v; want 3, false", len(rows), got["truncated"])
	}
}

// AC4: an IP over the limit gets 429 until the window is over; another IP
// is not held back.
func TestShareRefOpenRateLimit(t *testing.T) {
	f := newShareFixture(t)
	_, token, _, _, clock := f.refLink(t, refShareSQL)
	start := clock.t
	const busy, other = "203.0.113.10:1000", "203.0.113.20:1000"
	for i := 0; i < refOpensPerIP; i++ {
		if w := f.openRef(token, busy); w.Code != http.StatusOK {
			t.Fatalf("open %d of %d: %d %s", i+1, refOpensPerIP, w.Code, w.Body)
		}
	}
	w := f.openRef(token, busy)
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "60" {
		t.Fatalf("open over the limit: %d Retry-After %q, want 429 and 60", w.Code, w.Header().Get("Retry-After"))
	}
	clock.t = start.Add(refOpenWindow - time.Second)
	if w := f.openRef(token, busy); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "1" {
		t.Fatalf("a second before the window ends: %d Retry-After %q, want 429 and 1", w.Code, w.Header().Get("Retry-After"))
	}
	if w := f.openRef(token, other); w.Code != http.StatusOK {
		t.Fatalf("another IP: %d, want 200", w.Code)
	}
	clock.t = start.Add(refOpenWindow)
	if w := f.openRef(token, busy); w.Code != http.StatusOK {
		t.Fatalf("once the window is over: %d %s, want 200", w.Code, w.Body)
	}
}

// AC5: the audit row of each real run names the sharer, the share's id and
// the viewer's IP.
func TestShareRefOpenAudit(t *testing.T) {
	f := newShareFixture(t)
	id, token, _, _, clock := f.refLink(t, refShareSQL)
	f.openRef(token, "203.0.113.7:5555")
	f.openRef(token, "203.0.113.7:5555") // cached: no run
	clock.t = clock.t.Add(refCacheTTL)
	f.openRef(token, "203.0.113.8:6666")

	ips := map[string]bool{}
	for _, row := range auditRows(t, f.e, "API-SHARE-OPEN") {
		if !strings.Contains(row.Statement, refShareSQL) {
			continue
		}
		if !strings.Contains(row.Statement, "share ref "+id) || !strings.Contains(row.Statement, "member@example.com") {
			t.Fatalf("run row %q: want the share id %s and the sharer", row.Statement, id)
		}
		ips[row.IP] = true
	}
	if len(ips) != 2 || !ips["203.0.113.7"] || !ips["203.0.113.8"] {
		t.Fatalf("run rows' IPs %v, want 203.0.113.7 and 203.0.113.8, one run each", ips)
	}
}
