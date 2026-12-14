// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Board is a dashboard (spec P3, API-DB-BOARD-*): tiles of its owner's
// Scripts and the filters they share, as JSON in Body. Its owner changes it;
// its viewers see it.
type Board struct {
	ID         string
	OwnerID    string
	OwnerEmail string
	Name       string
	Body       string
	CreatedAt  int64 // Unix milliseconds
	UpdatedAt  int64
}

// BoardViewer is who else sees a board: an account (Kind "user") or every
// account with a role ("role").
type BoardViewer struct {
	Kind  string
	RefID string
}

const boardCols = `b.id, b.owner_id, u.email, b.name, b.body, b.created_at, b.updated_at`

// boardVisible is what a board meets when the account (three times) sees it:
// it owns it, is a viewer, or has a role that is.
const boardVisible = `(b.owner_id = ? OR EXISTS (SELECT 1 FROM db_board_viewer v WHERE v.board_id = b.id AND (
(v.kind = 'user' AND v.ref_id = ?) OR
(v.kind = 'role' AND v.ref_id IN (SELECT role_id FROM role_assignment_user WHERE user_id = ?)))))`

func scanBoard(sc interface{ Scan(...any) error }) (Board, error) {
	var b Board
	err := sc.Scan(&b.ID, &b.OwnerID, &b.OwnerEmail, &b.Name, &b.Body, &b.CreatedAt, &b.UpdatedAt)
	return b, err
}

// Boards lists the dashboards the account sees, the newest change first.
func (s *Store) Boards(ctx context.Context, userID string) ([]Board, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT `+boardCols+` FROM db_board b JOIN "user" u ON u.id = b.owner_id
WHERE `+boardVisible+` ORDER BY b.updated_at DESC, b.id`), userID, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Board{}
	for rows.Next() {
		b, err := scanBoard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// BoardFor reads one dashboard the account sees; one it doesn't is not found.
func (s *Store) BoardFor(ctx context.Context, userID, id string) (Board, error) {
	b, err := scanBoard(s.DB.QueryRowContext(ctx, s.Rebind(`SELECT `+boardCols+` FROM db_board b JOIN "user" u ON u.id = b.owner_id
WHERE b.id = ? AND `+boardVisible), id, userID, userID, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return Board{}, ErrNotFound
	}
	return b, err
}

// BoardViewers lists who else sees a dashboard.
func (s *Store) BoardViewers(ctx context.Context, id string) ([]BoardViewer, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT kind, ref_id FROM db_board_viewer WHERE board_id = ? ORDER BY kind, ref_id`), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []BoardViewer{}
	for rows.Next() {
		var v BoardViewer
		if err := rows.Scan(&v.Kind, &v.RefID); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// SaveBoard creates a dashboard (no ID) or changes one the account owns, with
// its viewers in place of the old ones. Another account's is not found.
func (s *Store) SaveBoard(ctx context.Context, ownerID string, in Board, viewers []BoardViewer) (Board, error) {
	in.OwnerID = ownerID
	in.UpdatedAt = time.Now().UnixMilli()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return Board{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if in.ID == "" {
		if in.ID, err = NewID(); err != nil {
			return Board{}, err
		}
		in.CreatedAt = in.UpdatedAt
		if _, err = tx.ExecContext(ctx, s.Rebind(`INSERT INTO db_board (id, owner_id, name, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`),
			in.ID, ownerID, in.Name, in.Body, in.CreatedAt, in.UpdatedAt); err != nil {
			return Board{}, err
		}
	} else {
		err = tx.QueryRowContext(ctx, s.Rebind(`SELECT created_at FROM db_board WHERE id = ? AND owner_id = ?`), in.ID, ownerID).Scan(&in.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			return Board{}, ErrNotFound
		}
		if err != nil {
			return Board{}, err
		}
		if _, err = tx.ExecContext(ctx, s.Rebind(`UPDATE db_board SET name = ?, body = ?, updated_at = ? WHERE id = ? AND owner_id = ?`),
			in.Name, in.Body, in.UpdatedAt, in.ID, ownerID); err != nil {
			return Board{}, err
		}
		if _, err = tx.ExecContext(ctx, s.Rebind(`DELETE FROM db_board_viewer WHERE board_id = ?`), in.ID); err != nil {
			return Board{}, err
		}
	}
	for _, v := range viewers {
		if _, err = tx.ExecContext(ctx, s.Rebind(`INSERT INTO db_board_viewer (board_id, kind, ref_id) VALUES (?, ?, ?)`), in.ID, v.Kind, v.RefID); err != nil {
			return Board{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Board{}, err
	}
	return in, nil
}

// DeleteBoard removes a dashboard the account owns; another's is not found.
func (s *Store) DeleteBoard(ctx context.Context, ownerID, id string) error {
	res, err := s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM db_board WHERE id = ? AND owner_id = ?`), id, ownerID)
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
