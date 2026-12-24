// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"testing"
)

// US-P6.2.1 AC2: a connection made before migration 0017 reads show_system
// off, and the flag is stored both ways afterwards, on SQLite and Postgres.
func TestConnectionShowSystemUpgrade(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			for _, q := range []string{
				`ALTER TABLE connection DROP COLUMN show_system`,
				`DELETE FROM schema_migrations WHERE version = 17`,
				`INSERT INTO connection (id, name, driver, created_at, updated_at) VALUES ('old', 'old', 'postgres', 1, 1)`,
			} {
				if _, err := s.DB.Exec(q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			if err := s.Migrate(ctx); err != nil {
				t.Fatalf("migrate a store with connections: %v", err)
			}
			check := func(want bool) ConnectionRow {
				t.Helper()
				c, err := s.ConnectionByID(ctx, "old")
				if err != nil {
					t.Fatal(err)
				}
				list, err := s.Connections(ctx)
				if err != nil || len(list) != 1 {
					t.Fatalf("list: %v (%d)", err, len(list))
				}
				if c.ShowSystem != want || list[0].ShowSystem != want {
					t.Fatalf("show_system = %v, listed %v, want %v", c.ShowSystem, list[0].ShowSystem, want)
				}
				return c
			}
			c := check(false)
			for _, on := range []bool{true, false} {
				c.ShowSystem = on
				if err := s.UpdateConnection(ctx, c); err != nil {
					t.Fatal(err)
				}
				check(on)
			}
			if err := s.CreateConnection(ctx, ConnectionRow{ID: "new", Name: "new", Driver: "mysql", ShowSystem: true}); err != nil {
				t.Fatal(err)
			}
			if got, err := s.ConnectionByID(ctx, "new"); err != nil || !got.ShowSystem {
				t.Fatalf("created with show_system: %v %v", got.ShowSystem, err)
			}
		})
	}
}
