// SPDX-License-Identifier: AGPL-3.0-only

package secret

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestNewNeeds32Bytes(t *testing.T) {
	if _, err := New(make([]byte, 31)); err == nil {
		t.Fatal("a 31-byte key was accepted")
	}
}

func TestSealOpen(t *testing.T) {
	box, err := New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	const plain = "hunter2-super-secret"
	sealed, err := box.Seal(plain)
	if err != nil {
		t.Fatal(err)
	}
	if sealed == "" || !strings.HasPrefix(sealed, Prefix) {
		t.Fatalf("sealed %q", sealed)
	}
	if strings.Contains(sealed, plain) {
		t.Fatalf("the ciphertext holds the plaintext: %q", sealed)
	}
	got, err := box.Open(sealed, box.KeyID())
	if err != nil || got != plain {
		t.Fatalf("open: %q %v", got, err)
	}
	if again, _ := box.Seal(plain); again == sealed {
		t.Fatal("two seals of one secret are equal: the nonce is not random")
	}
}

func TestOpenRejects(t *testing.T) {
	box, _ := New(bytes.Repeat([]byte{7}, 32))
	sealed, _ := box.Seal("hunter2-super-secret")

	if _, err := box.Open(sealed, "another-key-id"); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("wrong key id: %v", err)
	}
	other, _ := New(bytes.Repeat([]byte{8}, 32))
	if _, err := other.Open(sealed, box.KeyID()); !errors.Is(err, ErrWrongKey) {
		t.Fatalf("another key with the stored id: %v", err)
	}
	if box.KeyID() == other.KeyID() {
		t.Fatal("two keys got one id")
	}
	if _, err := box.Open("not-sealed", box.KeyID()); !errors.Is(err, ErrSealed) {
		t.Fatalf("garbage: %v", err)
	}
	broken := []byte(sealed)
	broken[len(broken)-2] ^= 1
	if _, err := box.Open(string(broken), box.KeyID()); err == nil {
		t.Fatal("a modified ciphertext was opened")
	}
}

func TestSealEmptyStaysEmpty(t *testing.T) {
	box, _ := New(bytes.Repeat([]byte{7}, 32))
	sealed, err := box.Seal("")
	if err != nil || sealed != "" {
		t.Fatalf("empty seal: %q %v", sealed, err)
	}
	if plain, err := box.Open("", box.KeyID()); err != nil || plain != "" {
		t.Fatalf("empty open: %q %v", plain, err)
	}
}
