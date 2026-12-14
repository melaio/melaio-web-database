// SPDX-License-Identifier: Apache-2.0

package session

import (
	"errors"
	"testing"
	"time"
)

// US-P4.3.3 AC2: a ref share link's handle is its own, apart from its
// sharer's; CloseShare closes it, once, and leaves theirs.
func TestRegistryShareHandle(t *testing.T) {
	r := New(time.Minute)
	ownClosed, shareClosed := 0, 0
	own := r.Put(NewHandle("u1", "c", "ro", nil, true, func() error { ownClosed++; return nil }))
	sh := NewHandle("u1", "c", "ro", nil, true, func() error { shareClosed++; return nil })
	sh.Share = "s1"
	if got := r.Put(sh); got != sh {
		t.Fatal("the share's handle was merged into the sharer's")
	}
	if got, ok := r.Share("s1"); !ok || got != sh {
		t.Fatalf("Share(s1) = %v, %v", got, ok)
	}
	if got, ok := r.Get("u1", "c", "ro"); !ok || got != own {
		t.Fatal("the sharer's own handle is not theirs")
	}
	if n := r.CloseConnection("u1", "c"); n != 1 || ownClosed != 1 || shareClosed != 0 {
		t.Fatalf("CloseConnection closed %d (own %d, share %d), want only the sharer's", n, ownClosed, shareClosed)
	}
	if !r.CloseShare("s1") || shareClosed != 1 {
		t.Fatalf("CloseShare: closed %d times, want 1", shareClosed)
	}
	if _, ok := r.Share("s1"); ok {
		t.Fatal("the share's handle is still in the registry after CloseShare")
	}
	if r.CloseShare("s1") || shareClosed != 1 {
		t.Fatal("CloseShare twice closed the handle again")
	}
}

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
