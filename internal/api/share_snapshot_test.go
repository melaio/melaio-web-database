// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// US-P4.2.1: a snapshot link of rows picked in a query result
// (API-SHARE-CREATE, API-SHARE-OPEN).

var snapshotCols = []map[string]string{{"name": "id", "type": "INTEGER"}, {"name": "email", "type": "TEXT"}, {"name": "plan", "type": "TEXT"}}

// sharer grants the member share_public on staging and turns sharing on.
func (f *shareFixture) sharer(t *testing.T) {
	t.Helper()
	f.giveRole(t, "sharers", roleGrant(f.staging, []string{"*"}, []string{"browse", "query", "share_public"}, "ro"))
	f.setSwitch(t, true)
}

func (f *shareFixture) snapshot(public bool, rows [][]any, masked ...string) *httptest.ResponseRecorder {
	return f.e.request("POST", "/api/shares", map[string]any{
		"connection": f.staging, "kind": "snapshot", "public": public,
		"columns": snapshotCols, "rows": rows, "masked": masked,
	}, f.member, nil)
}

func (f *shareFixture) snapshotToken(t *testing.T, public bool, rows [][]any, masked ...string) string {
	t.Helper()
	w := f.snapshot(public, rows, masked...)
	if w.Code != http.StatusCreated {
		t.Fatalf("create snapshot: %d %s", w.Code, w.Body)
	}
	token, _ := decode(t, w)["token"].(string)
	if token == "" {
		t.Fatalf("no token: %s", w.Body)
	}
	return token
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func columnNames(v any) string {
	var names []string
	for _, c := range v.([]any) {
		names = append(names, c.(map[string]any)["name"].(string))
	}
	return strings.Join(names, ",")
}

// AC1: three picked rows open as exactly those rows, in the order they were
// picked on screen, with the columns in the grid's order.
func TestShareSnapshotRows(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	rows := [][]any{{3, "c@example.com", "team"}, {1, "a@example.com", "free"}, {2, "b@example.com", "pro"}}
	token := f.snapshotToken(t, false, rows)

	// Another signed-in account opens the private link.
	w := f.e.request("GET", "/api/shares/"+token, nil, f.admin, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	got := decode(t, w)
	if names := columnNames(got["columns"]); names != "id,email,plan" {
		t.Fatalf("columns %s, want id,email,plan", names)
	}
	if g, want := asJSON(t, got["rows"]), asJSON(t, rows); g != want {
		t.Fatalf("rows %s, want %s", g, want)
	}
	if got["kind"] != "snapshot" || got["public"] != false {
		t.Fatalf("kind %v public %v", got["kind"], got["public"])
	}
}

// AC3: a column blurred in the grid shows •••••• and its values are in neither
// the API's answer nor the server's store, even when a browser sent them.
func TestShareSnapshotMasksBlurred(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	token := f.snapshotToken(t, true, [][]any{{1, "alice@example.com", "free"}, {2, "bob@example.com", "pro"}}, "email")

	w := f.e.request("GET", "/api/shares/"+token, nil, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("open: %d %s", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), "@example.com") {
		t.Fatalf("API-SHARE-OPEN returned a blurred value: %s", w.Body)
	}
	got := decode(t, w)
	for i, row := range got["rows"].([]any) {
		if v := row.([]any)[1]; v != "••••••" {
			t.Fatalf("row %d email %v, want ••••••", i+1, v)
		}
	}
	if m := asJSON(t, got["masked"]); m != `["email"]` {
		t.Fatalf("masked %s", m)
	}
	var body string
	if err := f.e.st.DB.QueryRow(`SELECT body FROM db_share`).Scan(&body); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "@example.com") {
		t.Fatalf("the server kept a blurred value: %s", body)
	}
}

// AC4: more rows than a snapshot holds is refused, and the answer names the
// limit; exactly the limit is accepted.
func TestShareSnapshotRowCap(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	many := make([][]any, shareSnapshotRows+1)
	for i := range many {
		many[i] = []any{i, "x", "free"}
	}
	w := f.snapshot(false, many)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("%d rows: %d %s, want 400", len(many), w.Code, w.Body)
	}
	got := decode(t, w)
	if got["max"] != float64(shareSnapshotRows) || !strings.Contains(got["error"].(string), "1000") {
		t.Fatalf("the refusal doesn't name the limit: %s", w.Body)
	}
	if c := f.snapshot(false, many[:shareSnapshotRows]).Code; c != http.StatusCreated {
		t.Fatalf("%d rows: %d, want 201", shareSnapshotRows, c)
	}
}

// AC5: after a restart (a new server on the same data directory) the link
// opens the same snapshot.
func TestShareSnapshotSurvivesRestart(t *testing.T) {
	dataDir := t.TempDir()
	f := newShareFixtureAt(t, dataDir)
	f.sharer(t)
	rows := [][]any{{7, "g@example.com", "pro"}, {8, nil, "free"}}
	token := f.snapshotToken(t, true, rows)
	if err := f.e.st.Close(); err != nil {
		t.Fatal(err)
	}

	e2, _ := newConnEnvAt(t, dataDir)
	w := e2.request("GET", "/api/shares/"+token, nil, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("open after the restart: %d %s", w.Code, w.Body)
	}
	got := decode(t, w)
	if names := columnNames(got["columns"]); names != "id,email,plan" {
		t.Fatalf("columns after the restart %s", names)
	}
	if g, want := asJSON(t, got["rows"]), asJSON(t, rows); g != want {
		t.Fatalf("rows after the restart %s, want %s", g, want)
	}
}
