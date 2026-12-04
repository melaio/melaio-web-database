// SPDX-License-Identifier: AGPL-3.0-only

// Masking keys live encrypted with MASTER_KEY; a plan or a report only ever
// carries the reference (US-DBS1.4.2 AC1).
package ops

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"strings"
)

const (
	maskKeyBytes = 32
	maskKeyMin   = 16
)

// NewMaskKey creates a masking key for userID and returns only its reference.
func (s *Service) NewMaskKey(ctx context.Context, userID string) (string, error) {
	if s.box == nil {
		return "", Errorf("MASK_KEY_UNAVAILABLE", "the server has no MASTER_KEY to protect a masking key")
	}
	raw := make([]byte, maskKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	rendered := base64.RawURLEncoding.EncodeToString(raw)
	sealed, err := s.box.Seal(rendered)
	if err != nil {
		return "", Errorf("MASK_KEY_UNAVAILABLE", "the masking key could not be stored")
	}
	ref := "db-mask:" + NewID()
	if err := s.st.SetSetting(ctx, s.maskKeyName(userID, ref), s.box.KeyID()+"\x00"+sealed); err != nil {
		return "", Errorf("MASK_KEY_UNAVAILABLE", "the masking key could not be stored")
	}
	return ref, nil
}

// MaskKey resolves a reference the user created to the key bytes.
func (s *Service) MaskKey(ctx context.Context, userID, ref string) ([]byte, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, Errorf("MASK_KEY_REQUIRED", "masking needs a key reference from API-DB-GENERATE-MASK-KEY")
	}
	if s.box == nil {
		return nil, Errorf("MASK_KEY_UNAVAILABLE", "the server has no MASTER_KEY to open a masking key")
	}
	v, ok, err := s.st.Setting(ctx, s.maskKeyName(userID, ref))
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, Errorf("MASK_KEY_MISSING", "the masking key %q was not found", ref)
	}
	keyID, sealed, found := strings.Cut(v, "\x00")
	if !found {
		return nil, Errorf("MASK_KEY_INVALID", "the masking key %q is not readable", ref)
	}
	plain, err := s.box.Open(sealed, keyID)
	if err != nil {
		return nil, Errorf("MASK_KEY_INVALID", "the masking key %q is not readable", ref)
	}
	raw, err := base64.RawURLEncoding.DecodeString(plain)
	if err != nil || len(raw) < maskKeyMin {
		return nil, Errorf("MASK_KEY_INVALID", "the masking key %q must be at least %d bytes", ref, maskKeyMin)
	}
	return raw, nil
}

func (s *Service) maskKeyName(userID, ref string) string {
	return "db.maskkey." + userID + "." + ref
}
