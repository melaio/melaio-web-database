// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"errors"
	"testing"
)

// US-P5.2.1: one transform per table, version up on each save, gone with
// its connection.
func TestTransforms(t *testing.T) {
	for name, open := range backends(t) {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			ctx := context.Background()
			if err := s.CreateConnection(ctx, ConnectionRow{ID: "c1", Name: "shop", Driver: "postgres"}); err != nil {
				t.Fatal(err)
			}
			first, err := s.SaveTransform(ctx, "u1", Transform{ConnID: "c1", Schema: "public", Table: "orders", Body: `{"filter":"true"}`})
			if err != nil || first.ID == "" || first.Version != 1 || first.UpdatedBy != "u1" {
				t.Fatalf("%+v %v", first, err)
			}
			again, err := s.SaveTransform(ctx, "u2", Transform{ConnID: "c1", Schema: "public", Table: "orders", Body: `{"filter":"false"}`})
			if err != nil || again.ID != first.ID || again.Version != 2 || again.CreatedAt != first.CreatedAt || again.UpdatedBy != "u2" {
				t.Fatalf("%+v %v", again, err)
			}
			if _, err := s.SaveTransform(ctx, "u1", Transform{ConnID: "c1", Schema: "public", Table: "users", Body: `{}`}); err != nil {
				t.Fatal(err)
			}
			list, err := s.Transforms(ctx, "c1")
			if err != nil || len(list) != 2 || list[0].Table != "orders" || list[0].Body != `{"filter":"false"}` || list[1].Table != "users" {
				t.Fatalf("%+v %v", list, err)
			}
			if got, err := s.TransformByID(ctx, first.ID); err != nil || got.Version != 2 {
				t.Fatalf("%+v %v", got, err)
			}
			if err := s.DeleteTransform(ctx, first.ID); err != nil {
				t.Fatal(err)
			}
			if err := s.DeleteTransform(ctx, first.ID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("second delete: %v", err)
			}
			if _, err := s.TransformByID(ctx, first.ID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("deleted: %v", err)
			}
		})
	}
}
