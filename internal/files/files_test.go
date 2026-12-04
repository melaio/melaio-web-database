// SPDX-License-Identifier: AGPL-3.0-only

package files

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestUploadOwnerLimitAndExpiry(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, time.Hour, 4)
	f, err := s.Upload("a", "x.csv", strings.NewReader("hi"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Path("a", f.ID); err != nil {
		t.Fatalf("owner: %v", err)
	}
	if _, _, err := s.Path("b", f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user: %v", err)
	}
	if _, err := s.Upload("a", "big.csv", strings.NewReader("12345")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit: %v", err)
	}
	then := time.Now().Add(2 * time.Hour)
	s.now = func() time.Time { return then }
	if _, _, err := s.Path("a", f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expired file left on disk: %v", entries)
	}
}

func TestResultCommitAndDiscard(t *testing.T) {
	s := New(t.TempDir(), time.Hour, 0)
	p, err := s.Result("a", "export.csv")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.Path, []byte("x,y"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := s.Commit(p)
	if err != nil {
		t.Fatal(err)
	}
	if f.Size != 3 || f.Kind != KindResult {
		t.Fatalf("committed %+v", f)
	}
	q, err := s.Result("a", "other.csv")
	if err != nil {
		t.Fatal(err)
	}
	s.Discard(q)
	if _, _, err := s.Path("a", q.Entry.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("discarded file is downloadable: %v", err)
	}
}
