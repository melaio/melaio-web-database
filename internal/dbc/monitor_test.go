package dbc

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestPids(t *testing.T) {
	if got := fmt.Sprint(pids("12, 40,x,")); got != "[12 40]" {
		t.Errorf("pids: %s", got)
	}
	if got := pids(""); got == nil || len(got) != 0 {
		t.Errorf("no blockers should be an empty list (it is JSON): %#v", got)
	}
}

// The monitor reads PostgreSQL's catalogs: another engine is told so, nothing is run.
func TestMonitorOnlyPostgres(t *testing.T) {
	d := &DB{driver: SQLite}
	ctx := context.Background()
	if _, err := d.Activity(ctx); err == nil || !strings.Contains(err.Error(), "PostgreSQL") {
		t.Errorf("activity: %v", err)
	}
	if err := d.Terminate(ctx, 1, true); err == nil {
		t.Error("terminate on SQLite should fail")
	}
}
