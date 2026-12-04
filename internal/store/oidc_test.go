// SPDX-License-Identifier: AGPL-3.0-only
// OIDC store helpers tests (US-DBS1.2.2).

package store

import (
	"context"
	"testing"
)

func TestOIDCStoreHelpers(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()

			admin, created, err := s.CreateFirstAdmin(ctx, "admin@example.com", "hash")
			if err != nil || !created {
				t.Fatalf("first admin: created=%v err=%v", created, err)
			}
			id, ok, err := s.FirstAdminID(ctx)
			if err != nil || !ok || id != admin.ID {
				t.Fatalf("FirstAdminID = %q ok=%v err=%v", id, ok, err)
			}

			oidc, err := s.CreateUser(ctx, "Member@Example.com", "")
			if err != nil || oidc.IsAdmin || oidc.Email != "Member@Example.com" {
				t.Fatalf("CreateUser: %+v %v", oidc, err)
			}
			if _, err := s.CreateUser(ctx, "member@example.com", ""); err != ErrEmailTaken {
				t.Fatalf("duplicate CreateUser: %v", err)
			}

		})
	}
}
