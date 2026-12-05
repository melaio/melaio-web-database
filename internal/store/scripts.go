// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Script is a query an account saved on the server (API-DB-SCRIPT-*): its SQL
// and, when it has one, the connection and database it runs on. Each account
// sees only its own scripts.
type Script struct {
	ID         string
	UserID     string
	Name       string
	SQL        string
	Connection string
	Database   string
	CreatedAt  int64 // Unix milliseconds
	UpdatedAt  int64
}

// ListScripts returns the account's scripts, the newest change first.
func (s *Store) ListScripts(ctx context.Context, userID string) ([]Script, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT id, user_id, name, sql_text, connection_id, database_name, created_at, updated_at
FROM db_script WHERE user_id = ? ORDER BY updated_at DESC, id`), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Script{}
	for rows.Next() {
		var sc Script
		if err := rows.Scan(&sc.ID, &sc.UserID, &sc.Name, &sc.SQL, &sc.Connection, &sc.Database, &sc.CreatedAt, &sc.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

// SaveScript creates or updates one of the account's scripts. An id that
// belongs to another account is not found, never taken over.
func (s *Store) SaveScript(ctx context.Context, userID string, in Script) (Script, error) {
	in.Name = strings.TrimSpace(in.Name)
	in.UserID = userID
	now := time.Now().UnixMilli()
	var created int64
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT created_at FROM db_script WHERE id = ? AND user_id = ?`), in.ID, userID).Scan(&created)
	switch {
	case errors.Is(err, sql.ErrNoRows) && in.ID == "":
		id, err := NewID()
		if err != nil {
			return Script{}, err
		}
		in.ID, in.CreatedAt, in.UpdatedAt = id, now, now
		if err := s.insertScript(ctx, in); err != nil {
			return Script{}, err
		}
		return in, nil
	case errors.Is(err, sql.ErrNoRows):
		// A script made in this browser before scripts moved to the server
		// brings its own id: inserted as is, unless another account has it.
		in.CreatedAt, in.UpdatedAt = now, now
		if err := s.insertScript(ctx, in); err != nil {
			var n int
			if e := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT COUNT(*) FROM db_script WHERE id = ?`), in.ID).Scan(&n); e == nil && n > 0 {
				return Script{}, ErrNotFound
			}
			return Script{}, err
		}
		return in, nil
	case err != nil:
		return Script{}, err
	}
	in.CreatedAt, in.UpdatedAt = created, now
	_, err = s.DB.ExecContext(ctx, s.Rebind(`UPDATE db_script SET name = ?, sql_text = ?, connection_id = ?, database_name = ?, updated_at = ?
WHERE id = ? AND user_id = ?`), in.Name, in.SQL, in.Connection, in.Database, in.UpdatedAt, in.ID, userID)
	if err != nil {
		return Script{}, err
	}
	return in, nil
}

func (s *Store) insertScript(ctx context.Context, in Script) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO db_script (id, user_id, name, sql_text, connection_id, database_name, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`), in.ID, in.UserID, in.Name, in.SQL, in.Connection, in.Database, in.CreatedAt, in.UpdatedAt)
	return err
}

// DeleteScript removes one of the account's scripts; another account's is not found.
func (s *Store) DeleteScript(ctx context.Context, userID, id string) error {
	res, err := s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM db_script WHERE id = ? AND user_id = ?`), id, userID)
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
