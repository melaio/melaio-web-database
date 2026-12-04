// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
)

func TestAuditRoundTripAndFilters(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			now := time.Now().UTC().Truncate(time.Microsecond)
			entries := []audit.Entry{
				{TS: now.Add(-3 * time.Hour), UserID: "u1", UserEmail: "one@example.com", Connection: "c1", Function: "query", Result: audit.OK, Statement: "SELECT 1"},
				{TS: now.Add(-2 * time.Hour), UserID: "u2", UserEmail: "two@example.com", Connection: "c1", Function: "export", Result: audit.Denied},
				{TS: now.Add(-1 * time.Hour), UserID: "u1", UserEmail: "one@example.com", Connection: "c2", Function: "query", Result: audit.Error},
			}
			for _, e := range entries {
				if err := s.WriteAudit(ctx, e); err != nil {
					t.Fatal(err)
				}
			}

			cases := []struct {
				name string
				f    audit.Filter
				want int
			}{
				{"all", audit.Filter{}, 3},
				{"user id", audit.Filter{User: "u1"}, 2},
				{"user email", audit.Filter{User: "two@example.com"}, 1},
				{"connection", audit.Filter{Connection: "c1"}, 2},
				{"function", audit.Filter{Function: "export"}, 1},
				{"result", audit.Filter{Result: audit.Denied}, 1},
				{"api id", audit.Filter{APIID: "API-NONE"}, 0},
				{"range", audit.Filter{From: now.Add(-150 * time.Minute), To: now.Add(-30 * time.Minute)}, 2},
				{"limit", audit.Filter{Limit: 1}, 1},
			}
			for _, c := range cases {
				rows, err := s.AuditRows(ctx, c.f)
				if err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
				if len(rows) != c.want {
					t.Fatalf("%s: %d rows, want %d", c.name, len(rows), c.want)
				}
			}
			rows, err := s.AuditRows(ctx, audit.Filter{})
			if err != nil {
				t.Fatal(err)
			}
			if !rows[0].TS.Equal(now.Add(-time.Hour)) {
				t.Fatalf("newest first: first row %v", rows[0].TS)
			}
			if rows[0].Statement != "" || rows[0].Duration != 0 {
				t.Fatalf("row fields: %+v", rows[0])
			}
		})
	}
}

func TestPurgeAudit(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			now := time.Now().UTC()
			for _, e := range []audit.Entry{
				{TS: now.AddDate(0, 0, -400), APIID: "API-AUDIT-OLD", Result: audit.OK},
				{TS: now.Add(-time.Hour), APIID: "API-AUDIT-RECENT", Result: audit.OK},
			} {
				if err := s.WriteAudit(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			n, err := s.PurgeAudit(ctx, now.AddDate(0, 0, -365))
			if err != nil || n != 1 {
				t.Fatalf("purge: n=%d err=%v", n, err)
			}
			old, err := s.AuditRows(ctx, audit.Filter{APIID: "API-AUDIT-OLD"})
			if err != nil || len(old) != 0 {
				t.Fatalf("old: %v %v", old, err)
			}
			recent, err := s.AuditRows(ctx, audit.Filter{APIID: "API-AUDIT-RECENT"})
			if err != nil || len(recent) != 1 {
				t.Fatalf("recent: %v %v", recent, err)
			}
		})
	}
}
