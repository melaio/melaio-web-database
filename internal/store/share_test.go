// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// US-P7.2.1: every share link expires and is removed, on SQLite and Postgres.

// shareOwner adds the account and the connection ("c1") shares need.
func shareOwner(t *testing.T, s *Store) string {
	t.Helper()
	ctx := context.Background()
	u, err := s.CreateUser(ctx, "sharer@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.CreateConnection(ctx, ConnectionRow{ID: "c1", Name: "shop", Driver: "postgres"}); err != nil {
		t.Fatal(err)
	}
	return u.ID
}

// downgradeShares puts the store back to before migration 0015 and adds a link
// as that version wrote it, under the token hash "old".
func downgradeShares(t *testing.T, s *Store, owner string) {
	t.Helper()
	for _, q := range []string{
		`DROP INDEX db_share_expires`,
		`ALTER TABLE db_share DROP COLUMN expires_at`,
		`DELETE FROM schema_migrations WHERE version = 15`,
	} {
		if _, err := s.DB.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if _, err := s.DB.Exec(s.Rebind(`INSERT INTO db_share (id, token_hash, owner_id, connection_id, kind, body, created_at) VALUES ('old', 'old', ?, 'c1', 'snapshot', '{}', 1)`), owner); err != nil {
		t.Fatal(err)
	}
}

func shareExpiry(t *testing.T, s *Store, tokenHash string) int64 {
	t.Helper()
	sh, err := s.ShareByToken(context.Background(), tokenHash)
	if err != nil {
		t.Fatalf("read share %s: %v", tokenHash, err)
	}
	return sh.ExpiresAt
}

// AC6, AC7: the migration runs on a store with links, which get 30 days from
// then; a later start leaves that date alone.
func TestShareExpiryUpgrade(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			downgradeShares(t, s, shareOwner(t, s))

			if err := s.Migrate(ctx); err != nil {
				t.Fatalf("migrate a store with links: %v", err)
			}
			first := time.Now()
			for _, start := range []time.Time{first, first.Add(10 * 24 * time.Hour)} {
				if err := s.expireOldShares(ctx, start); err != nil {
					t.Fatal(err)
				}
				if got, want := shareExpiry(t, s, "old"), first.Add(30*24*time.Hour).UnixMilli(); got != want {
					t.Fatalf("start at %s: the old link expires at %d, want %d, 30 days after the first start", start, got, want)
				}
			}
		})
	}
}

// AC6: opening the store, which the server does before it takes a request, is
// what gives old links their date; opening it again doesn't move it.
func TestShareExpiryUpgradeOnOpen(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	start := func() *Store {
		t.Helper()
		s, err := Open(ctx, Options{DataDir: dir})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	s := start()
	downgradeShares(t, s, shareOwner(t, s))
	s.Close()

	const month = 30 * 24 * time.Hour
	before := time.Now().Add(month).UnixMilli()
	s = start()
	after := time.Now().Add(month).UnixMilli()
	got := shareExpiry(t, s, "old")
	if got < before || got > after {
		t.Fatalf("first start: the old link expires at %d, want %d to %d", got, before, after)
	}
	s.Close()
	time.Sleep(5 * time.Millisecond) // a date given again would differ
	if again := shareExpiry(t, start(), "old"); again != got {
		t.Fatalf("restart moved the expiry from %d to %d", got, again)
	}
}

// US-P7.3.1 AC5: a restricted share stays restricted once its last recipient's
// account is deleted; removing a share removes its recipients, and a share for
// an account that is gone is not stored.
func TestShareRecipients(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			owner := shareOwner(t, s)
			var ids []string
			for _, email := range []string{"ann@example.com", "bob@example.com"} {
				u, err := s.CreateUser(ctx, email, "hash")
				if err != nil {
					t.Fatal(err)
				}
				ids = append(ids, u.ID)
			}
			in := Share{OwnerID: owner, ConnectionID: "c1", Kind: "snapshot", Body: "{}", ExpiresAt: time.Now().Add(time.Hour).UnixMilli(), Restricted: true}
			recipients := func(want int) {
				t.Helper()
				var n int
				if err := s.DB.QueryRow(`SELECT COUNT(*) FROM db_share_recipient`).Scan(&n); err != nil || n != want {
					t.Fatalf("%d recipients kept (%v), want %d", n, err, want)
				}
			}

			if _, err := s.CreateShare(ctx, "gone", in, ids[0], "no-such-account"); err == nil {
				t.Fatal("a share for an account that does not exist was stored")
			}
			if _, err := s.ShareByToken(ctx, "gone"); !errors.Is(err, ErrNotFound) {
				t.Fatalf("the refused share: %v, want ErrNotFound", err)
			}
			recipients(0)

			sh, err := s.CreateShare(ctx, "ann", in, ids[0])
			if err != nil {
				t.Fatal(err)
			}
			both, err := s.CreateShare(ctx, "both", in, ids...)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []bool{true, false} {
				if got, err := s.IsShareRecipient(ctx, sh.ID, ids[i]); err != nil || got != want {
					t.Fatalf("recipient %d: %v %v, want %v", i, got, err, want)
				}
			}
			if err := s.DeleteShare(ctx, owner, both.ID); err != nil {
				t.Fatal(err)
			}
			recipients(1)
			if err := s.DeleteUser(ctx, ids[0]); err != nil {
				t.Fatal(err)
			}
			recipients(0)
			if kept, err := s.ShareByToken(ctx, "ann"); err != nil || !kept.Restricted {
				t.Fatalf("after the last recipient went: restricted %v (%v), want true", kept.Restricted, err)
			}
		})
	}
}

// AC7: an expired link is not found, and the cleanup deletes the expired links
// only; one without a date yet is not taken for expired.
func TestShareExpiryCleanup(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			owner := shareOwner(t, s)
			now := time.Now()
			ids := map[string]string{}
			for hash, at := range map[string]int64{
				"past": now.Add(-time.Minute).UnixMilli(), "now": now.UnixMilli(),
				"later": now.Add(time.Hour).UnixMilli(), "undated": 0,
			} {
				sh, err := s.CreateShare(ctx, hash, Share{OwnerID: owner, ConnectionID: "c1", Kind: "snapshot", Body: "{}", ExpiresAt: at})
				if err != nil {
					t.Fatal(err)
				}
				ids[hash] = sh.ID
			}
			for _, hash := range []string{"past", "now"} {
				if _, err := s.ShareByToken(ctx, hash); !errors.Is(err, ErrNotFound) {
					t.Fatalf("open the link expired %s: %v, want ErrNotFound", hash, err)
				}
			}

			gone, err := s.DeleteExpiredShares(ctx, now)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{ids["past"], ids["now"]}
			slices.Sort(gone)
			slices.Sort(want)
			if !slices.Equal(gone, want) {
				t.Fatalf("removed %v, want %v", gone, want)
			}
			var left int
			if err := s.DB.QueryRow(`SELECT COUNT(*) FROM db_share`).Scan(&left); err != nil {
				t.Fatal(err)
			}
			if left != 2 {
				t.Fatalf("%d links left, want later and undated", left)
			}
			if got := shareExpiry(t, s, "later"); got != now.Add(time.Hour).UnixMilli() {
				t.Fatalf("the live link expires at %d", got)
			}
			if gone, err := s.DeleteExpiredShares(ctx, now); err != nil || len(gone) != 0 {
				t.Fatalf("second cleanup: %v %v, want nothing", gone, err)
			}
		})
	}
}
