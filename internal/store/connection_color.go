// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ConnectionColors reads the colours userID gave connections
// (API-CONN-COLOR), by connection id; a connection with none is not in it.
func (s *Store) ConnectionColors(ctx context.Context, userID string) (map[string]string, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT connection_id, color FROM connection_color WHERE user_id = ?`), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, color string
		if err := rows.Scan(&id, &color); err != nil {
			return nil, err
		}
		out[id] = color
	}
	return out, rows.Err()
}

// SetConnectionColor gives a connection userID's own colour; "" takes it
// away. An unknown connection is not found.
func (s *Store) SetConnectionColor(ctx context.Context, userID, connectionID, color string) error {
	var one int
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT 1 FROM connection WHERE id = ?`), connectionID).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if color == "" {
		_, err = s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM connection_color WHERE user_id = ? AND connection_id = ?`), userID, connectionID)
		return err
	}
	_, err = s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO connection_color (user_id, connection_id, color, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (user_id, connection_id) DO UPDATE SET color = excluded.color, updated_at = excluded.updated_at`),
		userID, connectionID, color, time.Now().UnixMilli())
	return err
}
