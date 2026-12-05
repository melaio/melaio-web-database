// SPDX-License-Identifier: AGPL-3.0-only

package audit

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncate(t *testing.T) {
	if got := Truncate("select 1"); got != "select 1" {
		t.Fatalf("short statement changed: %q", got)
	}
	long := "SELECT '" + strings.Repeat("a", MaxStatement) + "'"
	got := Truncate(long)
	if len(got) != MaxStatement {
		t.Fatalf("length %d, want %d", len(got), MaxStatement)
	}
	// A two-byte rune across the cut is dropped whole, never split.
	s := strings.Repeat("a", MaxStatement-1) + "é" + strings.Repeat("b", 10)
	got = Truncate(s)
	if len(got) != MaxStatement-1 || !utf8.ValidString(got) {
		t.Fatalf("rune boundary: length %d valid=%v", len(got), utf8.ValidString(got))
	}
}

func TestFinishDerivesResult(t *testing.T) {
	for status, want := range map[int]Result{
		0: OK, 200: OK, 201: OK, 302: OK, 400: Error, 401: Denied, 403: Denied, 404: Error, 500: Error,
	} {
		rec := NewRecorder()
		if got := rec.Finish(status, "203.0.113.7").Result; got != want {
			t.Errorf("status %d: result %q, want %q", status, got, want)
		}
	}
}

func TestQuietKeepsOnlyFailures(t *testing.T) {
	rec := NewRecorder()
	rec.SetQuiet(true)
	if rec.Keep(rec.Finish(200, "")) {
		t.Fatal("a successful quiet request kept a row")
	}
	if !rec.Keep(rec.Finish(403, "")) {
		t.Fatal("a denied quiet request dropped its row")
	}
}

func TestRecorderFields(t *testing.T) {
	rec := NewRecorder()
	rec.SetRoute("API-TEST", "query")
	rec.SetUser("u1", "u@example.com")
	rec.SetDB("c1", "main", "query", "", "SELECT 1")
	rec.SetProfile("ro")
	rec.SetRows(3)
	e := rec.Finish(200, "203.0.113.7")
	if e.APIID != "API-TEST" || e.UserID != "u1" || e.UserEmail != "u@example.com" || e.IP != "203.0.113.7" {
		t.Fatalf("entry: %+v", e)
	}
	if e.Connection != "c1" || e.Database != "main" || e.Function != "query" || e.Profile != "ro" || e.Statement != "SELECT 1" || e.Rows != 3 {
		t.Fatalf("entry: %+v", e)
	}
	if e.Result != OK || e.TS.IsZero() {
		t.Fatalf("entry: %+v", e)
	}
}

func TestFrom(t *testing.T) {
	rec := NewRecorder()
	ctx := WithRecorder(context.Background(), rec)
	got, ok := From(ctx)
	if !ok || got != rec {
		t.Fatal("the recorder did not survive the context")
	}
	if _, ok := From(context.Background()); ok {
		t.Fatal("an empty context has a recorder")
	}
}
