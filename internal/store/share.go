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
// snapshot keeps a copy of the rows in Body (JSON) until it expires or its
// owner removes it; the token itself is never kept, only its hash.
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
	ExpiresAt    int64 // Unix milliseconds; the link opens nothing from then on
	Restricted   bool  // only the owner and the recipients open it (US-P7.3.1)
}

const shareCols = `id, owner_id, connection_id, kind, is_public, body, row_count, created_at, opened_at, expires_at, restricted`

// CreateShare stores a new share under the hash of its token, with the ids of
// the accounts a restricted one is for; when one of them is gone, no share is
// stored.
func (s *Store) CreateShare(ctx context.Context, tokenHash string, in Share, recipients ...string) (Share, error) {
	id, err := NewID()
	if err != nil {
		return Share{}, err
	}
	in.ID, in.CreatedAt, in.OpenedAt = id, time.Now().UnixMilli(), 0
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Share{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, s.Rebind(`INSERT INTO db_share (id, token_hash, owner_id, connection_id, kind, is_public, body, row_count, created_at, opened_at, expires_at, restricted) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`),
		in.ID, tokenHash, in.OwnerID, in.ConnectionID, in.Kind, boolInt(in.Public), in.Body, in.Rows, in.CreatedAt, in.ExpiresAt, boolInt(in.Restricted)); err != nil {
		return Share{}, err
	}
	for _, userID := range recipients {
		if _, err := tx.ExecContext(ctx, s.Rebind(`INSERT INTO db_share_recipient (share_id, user_id) VALUES (?, ?)`), in.ID, userID); err != nil {
			return Share{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Share{}, err
	}
	return in, nil
}

// IsShareRecipient reports whether a restricted share was made for userID.
func (s *Store) IsShareRecipient(ctx context.Context, shareID, userID string) (bool, error) {
	var n int
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT COUNT(*) FROM db_share_recipient WHERE share_id = ? AND user_id = ?`), shareID, userID).Scan(&n)
	return n > 0, err
}

// ShareByToken reads the share a token opens; an unknown token is not found,
// nor is an expired one, whether or not the cleanup has removed it yet.
func (s *Store) ShareByToken(ctx context.Context, tokenHash string) (Share, error) {
	return s.liveShare(ctx, `token_hash = ?`, tokenHash)
}

// ShareOfOwner reads one of ownerID's shares; one that is not theirs or has
// expired is not found.
func (s *Store) ShareOfOwner(ctx context.Context, ownerID, id string) (Share, error) {
	return s.liveShare(ctx, `id = ? AND owner_id = ?`, id, ownerID)
}

// liveShare reads the share where holds, unless it has expired.
func (s *Store) liveShare(ctx context.Context, where string, args ...any) (Share, error) {
	var sh Share
	var public, restricted int
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT `+shareCols+` FROM db_share WHERE `+where+` AND expires_at > ?`), append(args, time.Now().UnixMilli())...).
		Scan(&sh.ID, &sh.OwnerID, &sh.ConnectionID, &sh.Kind, &public, &sh.Body, &sh.Rows, &sh.CreatedAt, &sh.OpenedAt, &sh.ExpiresAt, &restricted)
	if errors.Is(err, sql.ErrNoRows) {
		return Share{}, ErrNotFound
	}
	if err != nil {
		return Share{}, err
	}
	sh.Public, sh.Restricted = public != 0, restricted != 0
	return sh, nil
}

// oldShareLifetime is how long a link made before links expired still opens,
// from the first start of a version that expires them (US-P7.2.1 AC6).
const oldShareLifetime = 30 * 24 * time.Hour

// expireOldShares gives every link without an expiry one, oldShareLifetime
// from now. Links that have one keep it, so a restart never extends them.
func (s *Store) expireOldShares(ctx context.Context, now time.Time) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`UPDATE db_share SET expires_at = ? WHERE expires_at = 0`), now.Add(oldShareLifetime).UnixMilli())
	return err
}

// DeleteExpiredShares removes the shares expired at now, the snapshots' rows
// with them, and returns their ids.
func (s *Store) DeleteExpiredShares(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`DELETE FROM db_share WHERE expires_at > 0 AND expires_at <= ? RETURNING id`), now.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return ids, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// RenewShare moves the expiry of one of ownerID's shares; its token stays. A
// share that is not theirs or has expired is not found, so a link that expired
// meanwhile never opens again.
func (s *Store) RenewShare(ctx context.Context, ownerID, id string, expiresAt int64) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`UPDATE db_share SET expires_at = ? WHERE id = ? AND owner_id = ? AND expires_at > ?`),
		expiresAt, id, ownerID, time.Now().UnixMilli()))
}

// TouchShare records when a share was last opened.
func (s *Store) TouchShare(ctx context.Context, id string, at int64) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`UPDATE db_share SET opened_at = ? WHERE id = ?`), at, id)
	return err
}

// MyShare is one line of an owner's share list (US-P4.2.3): the share without
// its body, the name of its connection, and the emails of its recipients.
type MyShare struct {
	Share
	ConnectionName string
	Emails         []string
}

// SharesByOwner lists the shares ownerID made, newest first.
func (s *Store) SharesByOwner(ctx context.Context, ownerID string) ([]MyShare, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT s.id, s.owner_id, s.connection_id, s.kind, s.is_public, s.row_count, s.created_at, s.opened_at, s.expires_at, s.restricted, c.name
		FROM db_share s JOIN connection c ON c.id = s.connection_id
		WHERE s.owner_id = ? ORDER BY s.created_at DESC, s.id`), ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MyShare
	for rows.Next() {
		var m MyShare
		var public, restricted int
		if err := rows.Scan(&m.ID, &m.OwnerID, &m.ConnectionID, &m.Kind, &public, &m.Rows, &m.CreatedAt, &m.OpenedAt, &m.ExpiresAt, &restricted, &m.ConnectionName); err != nil {
			return nil, err
		}
		m.Public, m.Restricted = public != 0, restricted != 0
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	emails, err := s.recipientEmails(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Emails = emails[out[i].ID]
	}
	return out, nil
}

// recipientEmails is the emails of the recipients of ownerID's shares, by
// share id.
func (s *Store) recipientEmails(ctx context.Context, ownerID string) (map[string][]string, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT r.share_id, u.email FROM db_share_recipient r
		JOIN db_share s ON s.id = r.share_id JOIN "user" u ON u.id = r.user_id
		WHERE s.owner_id = ? ORDER BY u.email_lower`), ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var id, email string
		if err := rows.Scan(&id, &email); err != nil {
			return nil, err
		}
		out[id] = append(out[id], email)
	}
	return out, rows.Err()
}

// DeleteShare removes one of ownerID's shares, a snapshot's rows with it, so
// its token opens nothing from then on; a share that is not theirs is not
// found.
func (s *Store) DeleteShare(ctx context.Context, ownerID, id string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM db_share WHERE id = ? AND owner_id = ?`), id, ownerID))
}
