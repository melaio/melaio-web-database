// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

// TestAccounts runs the account and invite queries on every backend CI
// provides: SQLite always, Postgres through TEST_DATABASE_URL.
func TestAccounts(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()

			admin, created, err := s.CreateFirstAdmin(ctx, "Admin@Example.com", "hash1")
			if err != nil || !created {
				t.Fatalf("first admin: created=%v err=%v", created, err)
			}
			if _, created, err := s.CreateFirstAdmin(ctx, "second@example.com", "hash"); err != nil || created {
				t.Fatalf("second admin: created=%v err=%v", created, err)
			}
			if u, err := s.UserByEmail(ctx, "admin@example.com"); err != nil || u.ID != admin.ID || !u.IsAdmin {
				t.Fatalf("UserByEmail: %+v %v", u, err)
			}
			if _, err := s.UserByEmail(ctx, "missing@example.com"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("missing user: %v", err)
			}

			temp, err := s.CreateUserWithPassword(ctx, "temp@example.com", "hash3", false)
			if err != nil || !temp.MustChangePassword {
				t.Fatalf("temp user: %+v %v", temp, err)
			}
			if err := s.SetPasswordHash(ctx, temp.ID, "hash4"); err != nil {
				t.Fatal(err)
			}
			if u, err := s.UserByID(ctx, temp.ID); err != nil || u.MustChangePassword || u.PasswordHash != "hash4" {
				t.Fatalf("after the change: %+v %v", u, err)
			}

			if err := s.CreateSession(ctx, "sess1", admin.ID, "csrf1", time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			sess, err := s.SessionByID(ctx, "sess1")
			if err != nil || sess.UserID != admin.ID || sess.CSRFToken != "csrf1" {
				t.Fatalf("session: %+v %v", sess, err)
			}

			if err := s.CreateInvite(ctx, "inv1", "tokhash", "member@example.com", admin.ID, time.Now().Add(time.Hour)); err != nil {
				t.Fatal(err)
			}
			member, err := s.AcceptInvite(ctx, "tokhash", "hash2", time.Now())
			if err != nil || member.Email != "member@example.com" {
				t.Fatalf("accept: %+v %v", member, err)
			}
			if _, err := s.AcceptInvite(ctx, "tokhash", "hash2", time.Now()); !errors.Is(err, ErrInviteUsed) {
				t.Fatalf("reuse: %v", err)
			}
			if err := s.CreateInvite(ctx, "inv2", "tokhash2", "late@example.com", admin.ID, time.Now().Add(-time.Minute)); err != nil {
				t.Fatal(err)
			}
			if _, err := s.AcceptInvite(ctx, "tokhash2", "hash3", time.Now()); !errors.Is(err, ErrInviteExpired) {
				t.Fatalf("expired: %v", err)
			}

		})
	}
}
