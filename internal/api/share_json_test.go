// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// US-P7.3.3: a link of the JSON Playground's content (API-SHARE-CREATE with
// kind json, API-SHARE-OPEN). Its grants, expiry, audience, renewal and removal
// (AC7) are proved by the tests that go through expiring, which has a json link.

// shareJSONLink is API-SHARE-CREATE of value, a private json link.
func (f *shareFixture) shareJSONLink(value any) *httptest.ResponseRecorder {
	return f.e.request("POST", "/api/shares", map[string]any{"connection": f.staging, "kind": "json", "json": value}, f.member, nil)
}

// AC1: the link opens exactly the JSON sent, whatever its shape, with no
// columns or rows; My shares lists it as json.
func TestShareJSONOpen(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	values := []string{
		`[{"id":2,"total":10.50,"note":"edited <b>&"},{"total":null,"id":1}]`,
		`{"z":{"list":[1,[true,null]]},"a":12345678901234567890}`,
		`[]`, `"text"`, `0`, `false`, `null`,
	}
	for _, value := range values {
		w := f.shareJSONLink(json.RawMessage(value))
		if w.Code != http.StatusCreated {
			t.Fatalf("%s: %d %s", value, w.Code, w.Body)
		}
		token := decode(t, w)["token"].(string)
		w = f.e.request("GET", "/api/shares/"+token, nil, f.admin, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("open %s: %d %s", value, w.Code, w.Body)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		// asJSON writes both the same way: no spaces, <, > and & escaped.
		if g, want := asJSON(t, got["json"]), asJSON(t, json.RawMessage(value)); g != want {
			t.Errorf("opened %s, want %s", g, want)
		}
		if string(got["kind"]) != `"json"` || got["columns"] != nil || got["rows"] != nil || got["expiresAt"] == nil {
			t.Errorf("%s: the answer is %s", value, w.Body)
		}
	}
	list := f.mine(t)
	if len(list) != len(values) {
		t.Fatalf("%d links in My shares, want %d", len(list), len(values))
	}
	for _, s := range list {
		if s["kind"] != "json" {
			t.Errorf("My shares: kind %v, want json", s["kind"])
		}
	}
}

// AC5: an array of more than 1000 items is a 400 that names the limit, more
// than 8 MB is a 413, and no link is made; exactly 1000 items are accepted.
func TestShareJSONLimits(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	many := make([]int, 1001)
	w := f.shareJSONLink(many)
	if got := decode(t, w); w.Code != http.StatusBadRequest || got["max"] != float64(1000) || !strings.Contains(got["error"].(string), "1000") {
		t.Errorf("1001 items: %d %s, want 400 with max 1000", w.Code, w.Body)
	}
	if w := f.shareJSONLink(strings.Repeat("x", 8<<20)); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("over 8 MB: %d %s, want 413", w.Code, w.Body)
	}
	if n := f.shareCount(t, "1 = 1"); n != 0 {
		t.Fatalf("%d links made", n)
	}
	w = f.shareJSONLink(many[:1000])
	if w.Code != http.StatusCreated || decode(t, w)["rows"] != float64(1000) {
		t.Errorf("1000 items: %d %s, want 201", w.Code, w.Body)
	}
	if w := f.shareJSONLink(strings.Repeat("x", 7<<20)); w.Code != http.StatusCreated {
		t.Errorf("7 MB: %d, want 201", w.Code)
	}
}

// A json link with no JSON is refused.
func TestShareJSONMissing(t *testing.T) {
	f := newShareFixture(t)
	f.sharer(t)
	w := f.e.request("POST", "/api/shares", map[string]any{"connection": f.staging, "kind": "json"}, f.member, nil)
	if n := f.shareCount(t, "1 = 1"); w.Code != http.StatusBadRequest || n != 0 {
		t.Fatalf("no JSON: %d %s, %d links made", w.Code, w.Body, n)
	}
}
