// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// shareSetting names the server-wide share switch (spec P4, FR-P4.1).
const shareSetting = "share_enabled"

// ShareEnabled reports whether an admin turned sharing on; it is off until one
// does.
func (s *Store) ShareEnabled(ctx context.Context) (bool, error) {
	v, ok, err := s.Setting(ctx, shareSetting)
	return ok && v == "on", err
}

// SetShareEnabled turns the server-wide share switch on or off.
func (s *Store) SetShareEnabled(ctx context.Context, on bool) error {
	v := "off"
	if on {
		v = "on"
	}
	return s.SetSetting(ctx, shareSetting, v)
}

// Share is a link to rows of a query result (spec P4, API-SHARE-*). A
// snapshot keeps a copy of the rows in Body (JSON) until its owner removes
// it; the token itself is never kept, only its hash.
type Share struct {
	ID           string
	OwnerID      string
	ConnectionID string
	Kind         string
	Public       bool
	Body         string
	Rows         int
	CreatedAt    int64 // Unix milliseconds
	OpenedAt     int64 // 0: never opened
}

const shareCols = `id, owner_id, connection_id, kind, is_public, body, row_count, created_at, opened_at`

// CreateShare stores a new share under the hash of its token.
func (s *Store) CreateShare(ctx context.Context, tokenHash string, in Share) (Share, error) {
	id, err := NewID()
	if err != nil {
		return Share{}, err
	}
	in.ID, in.CreatedAt, in.OpenedAt = id, time.Now().UnixMilli(), 0
	_, err = s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO db_share (id, token_hash, owner_id, connection_id, kind, is_public, body, row_count, created_at, opened_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0)`),
		in.ID, tokenHash, in.OwnerID, in.ConnectionID, in.Kind, boolInt(in.Public), in.Body, in.Rows, in.CreatedAt)
	if err != nil {
		return Share{}, err
	}
	return in, nil
}

// ShareByToken reads the share a token opens; an unknown token is not found.
func (s *Store) ShareByToken(ctx context.Context, tokenHash string) (Share, error) {
	var sh Share
	var public int
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT `+shareCols+` FROM db_share WHERE token_hash = ?`), tokenHash).
		Scan(&sh.ID, &sh.OwnerID, &sh.ConnectionID, &sh.Kind, &public, &sh.Body, &sh.Rows, &sh.CreatedAt, &sh.OpenedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Share{}, ErrNotFound
	}
	if err != nil {
		return Share{}, err
	}
	sh.Public = public != 0
	return sh, nil
}

// TouchShare records when a share was last opened.
func (s *Store) TouchShare(ctx context.Context, id string, at int64) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`UPDATE db_share SET opened_at = ? WHERE id = ?`), at, id)
	return err
}

// MyShare is one line of an owner's share list (US-P4.2.3): the share without
// its body, and the name of its connection.
type MyShare struct {
	Share
	ConnectionName string
}

// SharesByOwner lists the shares ownerID made, newest first.
func (s *Store) SharesByOwner(ctx context.Context, ownerID string) ([]MyShare, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT s.id, s.owner_id, s.connection_id, s.kind, s.is_public, s.row_count, s.created_at, s.opened_at, c.name
		FROM db_share s JOIN connection c ON c.id = s.connection_id
		WHERE s.owner_id = ? ORDER BY s.created_at DESC, s.id`), ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MyShare
	for rows.Next() {
		var m MyShare
		var public int
		if err := rows.Scan(&m.ID, &m.OwnerID, &m.ConnectionID, &m.Kind, &public, &m.Rows, &m.CreatedAt, &m.OpenedAt, &m.ConnectionName); err != nil {
			return nil, err
		}
		m.Public = public != 0
		out = append(out, m)
	}
	return out, rows.Err()
}

// DeleteShare removes one of ownerID's shares, a snapshot's rows with it, so
// its token opens nothing from then on; a share that is not theirs is not
// found.
func (s *Store) DeleteShare(ctx context.Context, ownerID, id string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM db_share WHERE id = ? AND owner_id = ?`), id, ownerID))
}
