package dbc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// History reads 24 hours unless asked, never more than 7 days (US-P2.3.1 AC1).
func TestCHLogHours(t *testing.T) {
	for _, c := range []struct{ in, want int }{{0, 24}, {-3, 24}, {6, 6}, {168, 168}, {1000, 168}} {
		if got := chLogHoursOf(c.in); got != c.want {
			t.Errorf("hours %d: %d, want %d", c.in, got, c.want)
		}
	}
}

// Only first queries once ended, of the connection's own user (AC2); Mine and
// Failed only add their conditions (US-P2.3.3).
func TestCHLogWhere(t *testing.T) {
	w, args := chLogWhere(CHLogReq{Database: "shop", Hours: 1000})
	for _, s := range []string{"is_initial_query = 1", "type != 'QueryStart'", "user = currentUser()", "has(databases, ?)"} {
		if !strings.Contains(w, s) {
			t.Errorf("where lacks %q: %s", s, w)
		}
	}
	if strings.Contains(w, "log_comment") || strings.Contains(w, "exception_code") {
		t.Errorf("no filter asked, got %s", w)
	}
	if len(args) != 4 || args[0] != 168 || args[2] != "shop" {
		t.Errorf("args %v", args)
	}
	w, args = chLogWhere(CHLogReq{Database: "shop", Errors: true, Comment: LogComment("u1")})
	if !strings.Contains(w, "exception_code != 0") || !strings.Contains(w, "log_comment = ?") {
		t.Errorf("filters missing: %s", w)
	}
	if args[len(args)-1] != "melaio:u1" || strings.Count(w, "?") != len(args) {
		t.Errorf("args %v for %s", args, w)
	}
}

func TestCHTopOrder(t *testing.T) {
	for in, want := range map[string]string{"": "total_ms", "time": "total_ms", "memory": "peak_mem", "errors": "errors", "count": "n"} {
		if got, err := chTopOrder(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	if _, err := chTopOrder("1; DROP"); err == nil {
		t.Error("an unknown ranking must fail")
	}
}

// A writable profile sends no readonly (US-P2.1.1 AC3); a read-only one does,
// with the account's log_comment (US-P2.3.3 AC1).
func TestCHSettings(t *testing.T) {
	d := &DB{driver: ClickHouse}
	if s := d.chSettings(context.Background()); len(s) != 0 {
		t.Errorf("writable, no comment: %v", s)
	}
	d.SetReadOnly(true)
	s := d.chSettings(WithLogComment(context.Background(), LogComment("u1")))
	if s["readonly"] != 1 || s["log_comment"] != "melaio:u1" {
		t.Errorf("read only: %v", s)
	}
}

func TestCHSettingsRefused(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&clickhouse.Exception{Code: 164, Message: "Cannot modify 'log_comment' setting in readonly mode"}, true},
		{fmt.Errorf("run: %w", &clickhouse.Exception{Code: 164, Message: "Cannot modify 'readonly' setting in readonly mode"}), true},
		{&clickhouse.Exception{Code: 164, Message: "Cannot execute query in readonly mode"}, false},
		{&clickhouse.Exception{Code: 452, Message: "Setting readonly should not be changed"}, false},
		{errors.New("Cannot modify"), false},
	} {
		if got := chSettingsRefused(c.err); got != c.want {
			t.Errorf("%v: %v, want %v", c.err, got, c.want)
		}
	}
}
