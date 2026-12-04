// SPDX-License-Identifier: AGPL-3.0-only

package session

import (
	"errors"
	"testing"
	"time"
)

func TestRegistryOwnershipAndIdle(t *testing.T) {
	r := New(time.Minute)
	closed := 0
	h := NewHandle("u1", "c", "ro", nil, true, func() error { closed++; return nil })
	r.Put(h)
	if _, err := r.Tab("u1", "c", "ro", "tab"); err != nil {
		t.Fatalf("own tab: %v", err)
	}
	if _, err := r.Tab("u2", "c", "ro", "tab"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's tab id: %v", err)
	}
	if err := r.EndSession("u2", "c", "tab"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("another user's EndSession: %v", err)
	}
	if got := r.OpenIDs("u1"); len(got) != 1 || got[0] != "c" {
		t.Fatalf("OpenIDs = %v", got)
	}
	if n := r.Sweep(time.Now().Add(2 * time.Minute)); n == 0 {
		t.Fatal("nothing was swept")
	}
	if closed != 1 {
		t.Fatalf("the closer ran %d times", closed)
	}
	if _, ok := r.Get("u1", "c", "ro"); ok {
		t.Fatal("the handle survived the sweep")
	}
}

func TestEndSessionAndClose(t *testing.T) {
	r := New(time.Minute)
	r.Put(NewHandle("u", "c", "ro", nil, false, nil))
	if _, err := r.Tab("u", "c", "ro", "t"); err != nil {
		t.Fatal(err)
	}
	if err := r.EndSession("u", "c", "t"); err != nil {
		t.Fatal(err)
	}
	if owner, ok := r.Owner("t"); ok {
		t.Fatalf("the owner was kept: %s", owner)
	}
	if _, err := r.Tab("u", "c", "ro", "t2"); err != nil {
		t.Fatal(err)
	}
	if n := r.CloseConnection("u", "c"); n != 1 {
		t.Fatalf("CloseConnection closed %d", n)
	}
	if ids := r.OpenIDs("u"); len(ids) != 0 {
		t.Fatalf("open ids after Close = %v", ids)
	}
}
