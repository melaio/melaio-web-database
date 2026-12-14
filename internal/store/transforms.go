// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Transform is an admin's CEL computed columns and row filter for one table
// of a connection (spec P5, API-DB-TRANSFORM-*), as JSON in Body
// (transform.Spec). Version goes up on each save, so a result or an audit
// entry can say which one shaped it.
type Transform struct {
	ID        string
	ConnID    string
	Schema    string
	Table     string
	Body      string
	Version   int
	UpdatedBy string // the account that saved it last
	CreatedAt int64  // Unix milliseconds
	UpdatedAt int64
}

const transformCols = `id, conn_id, schema_name, table_name, body, version, updated_by, created_at, updated_at`

func scanTransform(sc interface{ Scan(...any) error }) (Transform, error) {
	var t Transform
	err := sc.Scan(&t.ID, &t.ConnID, &t.Schema, &t.Table, &t.Body, &t.Version, &t.UpdatedBy, &t.CreatedAt, &t.UpdatedAt)
	return t, err
}

// Transforms lists a connection's transforms by schema and table.
func (s *Store) Transforms(ctx context.Context, connID string) ([]Transform, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT `+transformCols+` FROM db_transform WHERE conn_id = ? ORDER BY schema_name, table_name`), connID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Transform{}
	for rows.Next() {
		t, err := scanTransform(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// TransformByID reads one transform.
func (s *Store) TransformByID(ctx context.Context, id string) (Transform, error) {
	t, err := scanTransform(s.DB.QueryRowContext(ctx, s.Rebind(`SELECT `+transformCols+` FROM db_transform WHERE id = ?`), id))
	if errors.Is(err, sql.ErrNoRows) {
		return Transform{}, ErrNotFound
	}
	return t, err
}

// SaveTransform stores the transform of in's table: a new one at version 1,
// or in place of the table's current one, one version up (in.ID is ignored:
// the table finds it).
func (s *Store) SaveTransform(ctx context.Context, by string, in Transform) (Transform, error) {
	in.UpdatedBy = by
	in.UpdatedAt = time.Now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Transform{}, err
	}
	defer func() { _ = tx.Rollback() }()
	err = tx.QueryRowContext(ctx, s.Rebind(`SELECT id, version, created_at FROM db_transform WHERE conn_id = ? AND schema_name = ? AND table_name = ?`),
		in.ConnID, in.Schema, in.Table).Scan(&in.ID, &in.Version, &in.CreatedAt)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if in.ID, err = NewID(); err != nil {
			return Transform{}, err
		}
		in.Version, in.CreatedAt = 1, in.UpdatedAt
		if _, err = tx.ExecContext(ctx, s.Rebind(`INSERT INTO db_transform (`+transformCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`),
			in.ID, in.ConnID, in.Schema, in.Table, in.Body, in.Version, in.UpdatedBy, in.CreatedAt, in.UpdatedAt); err != nil {
			return Transform{}, err
		}
	case err != nil:
		return Transform{}, err
	default:
		in.Version++
		if _, err = tx.ExecContext(ctx, s.Rebind(`UPDATE db_transform SET body = ?, version = ?, updated_by = ?, updated_at = ? WHERE id = ?`),
			in.Body, in.Version, in.UpdatedBy, in.UpdatedAt, in.ID); err != nil {
			return Transform{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Transform{}, err
	}
	return in, nil
}

// DeleteTransform removes a transform; one that isn't there is not found.
func (s *Store) DeleteTransform(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM db_transform WHERE id = ?`), id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
