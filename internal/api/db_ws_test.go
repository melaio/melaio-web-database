// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/melaio/melaio-web-db/internal/config"
)

func TestWSEventsOriginSessionAndIsolation(t *testing.T) {
	ts := httptest.NewUnstartedServer(nil)
	origin := "http://" + ts.Listener.Addr().String()
	u, err := url.Parse(origin)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	e := newEnv(t, &config.Config{MasterKey: bytes.Repeat([]byte{6}, 32), SQLiteRoot: root, PublicURL: u})
	ts.Config.Handler = e.srv
	ts.Start()
	t.Cleanup(ts.Close)

	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	file := filepath.Join(root, "shop.db")
	db, err := sql.Open("sqlite3", file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE widget (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO widget (name) VALUES ('a'), ('b')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	conn := createConnection(t, e, admin, map[string]any{
		"name": "shop", "driver": "sqlite", "database": file,
		"profiles": []map[string]any{{"name": "ro", "readOnly": true}, {"name": "rw"}},
	})
	c := conn["id"].(string)
	role := makeRole(t, e, admin, "all",
		roleGrant(c, []string{"*"}, []string{"browse", "query", "monitor"}, "ro"),
		roleGrant(c, []string{"*"}, []string{"write"}, "rw"),
	)
	a := e.inviteAndAccept(admin, "a@example.com")
	b := e.inviteAndAccept(admin, "b@example.com")
	assignRole(t, e, admin, role["id"].(string), a)
	assignRole(t, e, admin, role["id"].(string), b)

	if w := e.request("GET", "/ws", nil, nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous /ws: %d %s", w.Code, w.Body)
	}
	if w := e.request("GET", "/ws", nil, a, nil); w.Code != http.StatusForbidden {
		t.Fatalf("/ws without an Origin: %d %s", w.Code, w.Body)
	}

	wsURL := "ws://" + ts.Listener.Addr().String() + "/ws"
	dial := func(s *session, origin string) (*websocket.Conn, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		h := http.Header{}
		h.Set("Origin", origin)
		if s != nil {
			h.Set("Cookie", s.cookie.Name+"="+s.cookie.Value)
		}
		c, _, err := websocket.Dial(ctx, wsURL, &websocket.DialOptions{HTTPHeader: h})
		return c, err
	}
	if _, err := dial(a, "http://evil.example"); err == nil {
		t.Fatal("a foreign Origin was accepted")
	}
	if _, err := dial(nil, origin); err == nil {
		t.Fatal("a WebSocket without a session was accepted")
	}
	ca, err := dial(a, origin)
	if err != nil {
		t.Fatalf("a: %v", err)
	}
	defer ca.Close(websocket.StatusNormalClosure, "")
	cb, err := dial(b, origin)
	if err != nil {
		t.Fatalf("b: %v", err)
	}
	defer cb.Close(websocket.StatusNormalClosure, "")

	if w := e.request("POST", "/api/db/rows", map[string]any{"connection": c, "schema": "main", "table": "widget"}, a, nil); w.Code != http.StatusOK {
		t.Fatalf("a rows: %d %s", w.Code, w.Body)
	}
	m := readWSEvent(t, ca, 2*time.Second)
	if m["apiId"] != "API-DB-ROWS" || m["connection"] != c {
		t.Fatalf("a got %v", m)
	}

	if w := e.request("POST", "/api/db/count", map[string]any{"connection": c, "schema": "main", "table": "widget"}, b, nil); w.Code != http.StatusOK {
		t.Fatalf("b count: %d %s", w.Code, w.Body)
	}
	m = readWSEvent(t, cb, 2*time.Second)
	if m["apiId"] != "API-DB-COUNT" {
		t.Fatalf("b got %v (a's event leaked)", m)
	}
	if m, err := readWSEventErr(ca, 300*time.Millisecond); err == nil {
		t.Fatalf("a received b's event: %v", m)
	}
}

func readWSEvent(t *testing.T, c *websocket.Conn, d time.Duration) map[string]any {
	t.Helper()
	m, err := readWSEventErr(c, d)
	if err != nil {
		t.Fatalf("no event: %v", err)
	}
	return m
}

func readWSEventErr(c *websocket.Conn, d time.Duration) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

var _ = strings.TrimSpace
