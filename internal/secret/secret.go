// SPDX-License-Identifier: AGPL-3.0-only

// Package secret seals the credentials melaio-web-db keeps for database
// connections with AES-256-GCM under MASTER_KEY (FR-DBS1.3).
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Prefix starts every sealed value; a later format can change it.
const Prefix = "v1:"

// Box seals and opens secrets with one MASTER_KEY.
type Box struct {
	aead  cipher.AEAD
	keyID string
}

// New builds the box for a 32-byte MASTER_KEY. KeyID is the first 8 bytes of
// the key's SHA-256 in hex, stored next to each secret so a rotated key can be
// told apart.
func New(master []byte) (*Box, error) {
	if len(master) != 32 {
		return nil, fmt.Errorf("secret: MASTER_KEY must be 32 bytes, got %d", len(master))
	}
	block, err := aes.NewCipher(master)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(master)
	return &Box{aead: aead, keyID: hex.EncodeToString(sum[:8])}, nil
}

// KeyID names the key this box seals with.
func (b *Box) KeyID() string { return b.keyID }

// Seal encrypts plaintext. The empty string stays empty: a profile may have
// no secret.
func (b *Box) Seal(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	nonce := make([]byte, b.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := b.aead.Seal(nonce, nonce, []byte(plaintext), []byte(b.keyID))
	return Prefix + base64.StdEncoding.EncodeToString(ct), nil
}

// ErrWrongKey is a secret sealed with another MASTER_KEY.
var ErrWrongKey = errors.New("secret: sealed with another MASTER_KEY")

// ErrSealed is a value that is not a sealed secret.
var ErrSealed = errors.New("secret: the stored secret is not readable")

// Open decrypts a value Seal wrote with keyID.
func (b *Box) Open(sealed, keyID string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	if keyID != "" && keyID != b.keyID {
		return "", ErrWrongKey
	}
	raw, ok := strings.CutPrefix(sealed, Prefix)
	if !ok {
		return "", ErrSealed
	}
	ct, err := base64.StdEncoding.DecodeString(raw)
	if err != nil || len(ct) < b.aead.NonceSize() {
		return "", ErrSealed
	}
	nonce, body := ct[:b.aead.NonceSize()], ct[b.aead.NonceSize():]
	plain, err := b.aead.Open(nil, nonce, body, []byte(b.keyID))
	if err != nil {
		return "", ErrSealed
	}
	return string(plain), nil
}
