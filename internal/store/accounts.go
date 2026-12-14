// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// Errors the account and invite methods return.
var (
	ErrNotFound      = errors.New("store: not found")
	ErrEmailTaken    = errors.New("store: email already registered")
	ErrInviteUsed    = errors.New("store: invite already used")
	ErrInviteExpired = errors.New("store: invite expired")
)

// User is one local account.
type User struct {
	ID           string
	Email        string
	PasswordHash string
	IsAdmin      bool
	Disabled     bool
	// MustChangePassword is set on an account an admin created with a first
	// password: its owner chooses a new one before anything else.
	MustChangePassword bool
	CreatedAt          time.Time
}

// Session is a server-side login; the cookie holds only the random token.
type Session struct {
	ID        string // SHA-256 of the cookie token
	UserID    string
	CSRFToken string
	ExpiresAt time.Time
}

// NewID returns a random identifier for a row.
func NewID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// CreateFirstAdmin creates an admin only when the store has no user at all.
func (s *Store) CreateFirstAdmin(ctx context.Context, email, passwordHash string) (User, bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, false, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM "user"`).Scan(&n); err != nil {
		return User{}, false, err
	}
	if n > 0 {
		return User{}, false, nil
	}
	u, err := s.insertUser(ctx, tx, email, passwordHash, true, false)
	if err != nil {
		return User{}, false, err
	}
	// OIDC_ONLY keeps a password way in for this first admin (US-DBS1.2.2 AC4).
	if _, err := tx.ExecContext(ctx, s.Rebind(`INSERT INTO settings (name, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT (name) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`),
		"first_admin_id", u.ID, time.Now().UTC().Format(time.RFC3339)); err != nil {
		return User{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, false, err
	}
	return u, true, nil
}

// HasUsers reports whether any account exists, which tells melaio-db-web
// whether to open the setup screen or the sign-in screen (DBS2 US-DBS2.1.1).
func (s *Store) HasUsers(ctx context.Context) (bool, error) {
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM "user"`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// CreateUser adds a non-admin account. passwordHash may be empty for an
// account that only signs in through OIDC.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash string) (User, error) {
	return s.insertUser(ctx, s.DB, email, passwordHash, false, false)
}

// CreateUserWithPassword adds an account with a first password an admin chose.
// The account must choose its own at the next sign-in (API-USER-CREATE).
func (s *Store) CreateUserWithPassword(ctx context.Context, email, passwordHash string, isAdmin bool) (User, error) {
	return s.insertUser(ctx, s.DB, email, passwordHash, isAdmin, true)
}

// FirstAdminID returns the admin created by CreateFirstAdmin: the one that
// keeps password sign-in under OIDC_ONLY (US-DBS1.2.2 AC4).
func (s *Store) FirstAdminID(ctx context.Context) (string, bool, error) {
	id, ok, err := s.Setting(ctx, "first_admin_id")
	if err != nil || ok {
		return id, ok, err
	}
	// Stores created before the setting existed: the oldest admin.
	err = s.DB.QueryRowContext(ctx, `SELECT id FROM "user" WHERE is_admin = 1 ORDER BY created_at ASC LIMIT 1`).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return id, true, nil
}

func (s *Store) insertUser(ctx context.Context, ex querier, email, passwordHash string, isAdmin, mustChange bool) (User, error) {
	email = strings.TrimSpace(email)
	lower := strings.ToLower(email)
	var one int
	err := ex.QueryRowContext(ctx, s.Rebind(`SELECT 1 FROM "user" WHERE email_lower = ?`), lower).Scan(&one)
	if err == nil {
		return User{}, ErrEmailTaken
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return User{}, err
	}
	id, err := NewID()
	if err != nil {
		return User{}, err
	}
	now := time.Now().UTC()
	if _, err := ex.ExecContext(ctx, s.Rebind(`INSERT INTO "user" (id, email, email_lower, password_hash, is_admin, disabled, must_change_password, created_at) VALUES (?, ?, ?, ?, ?, 0, ?, ?)`),
		id, email, lower, passwordHash, boolInt(isAdmin), boolInt(mustChange), now.Unix()); err != nil {
		return User{}, err
	}
	return User{ID: id, Email: email, PasswordHash: passwordHash, IsAdmin: isAdmin, MustChangePassword: mustChange, CreatedAt: now}, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UserByEmail finds an account case-insensitively.
func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, s.Rebind(`SELECT id, email, password_hash, is_admin, disabled, must_change_password, created_at FROM "user" WHERE email_lower = ?`), strings.ToLower(strings.TrimSpace(email))))
}

// UserByID finds an account by id.
func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	return scanUser(s.DB.QueryRowContext(ctx, s.Rebind(`SELECT id, email, password_hash, is_admin, disabled, must_change_password, created_at FROM "user" WHERE id = ?`), id))
}

// Users lists every account for the admin screens (API-USER-LIST). It never
// selects the password hash: the admin needs who exists, not how they sign in.
func (s *Store) Users(ctx context.Context) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, email, is_admin, disabled, must_change_password, created_at FROM "user" ORDER BY email_lower`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		var admin, disabled, mustChange int
		var created int64
		if err := rows.Scan(&u.ID, &u.Email, &admin, &disabled, &mustChange, &created); err != nil {
			return nil, err
		}
		u.IsAdmin, u.Disabled, u.MustChangePassword = admin != 0, disabled != 0, mustChange != 0
		u.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

func scanUser(row *sql.Row) (User, error) {
	var u User
	var admin, disabled, mustChange int
	var created int64
	err := row.Scan(&u.ID, &u.Email, &u.PasswordHash, &admin, &disabled, &mustChange, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	u.IsAdmin = admin != 0
	u.Disabled = disabled != 0
	u.MustChangePassword = mustChange != 0
	u.CreatedAt = time.Unix(created, 0).UTC()
	return u, nil
}

// SetPasswordHash replaces a user's password hash and clears the forced-change
// flag: the owner has now chosen a password of their own.
func (s *Store) SetPasswordHash(ctx context.Context, userID, hash string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`UPDATE "user" SET password_hash = ?, must_change_password = 0 WHERE id = ?`), hash, userID))
}

// DisableUser marks a user disabled; their sessions are dropped separately.
func (s *Store) DisableUser(ctx context.Context, userID string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`UPDATE "user" SET disabled = 1 WHERE id = ?`), userID))
}

// DeleteUser removes an account for good. Its sessions, the invites it sent,
// its team and role memberships, its saved scripts and its share links
// (db_share, US-P4.2.3 AC4) go with it (ON DELETE CASCADE); audit rows keep
// the user's id and email.
func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM "user" WHERE id = ?`), userID))
}

// CreateSession stores one login; id is the SHA-256 of the cookie token.
func (s *Store) CreateSession(ctx context.Context, id, userID, csrfToken string, expiresAt time.Time) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO session (id, user_id, csrf_token, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`),
		id, userID, csrfToken, time.Now().UTC().Unix(), expiresAt.UTC().Unix())
	return err
}

// SessionByID reads a session; ErrNotFound when it is gone.
func (s *Store) SessionByID(ctx context.Context, id string) (Session, error) {
	var sess Session
	var expires int64
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT id, user_id, csrf_token, expires_at FROM session WHERE id = ?`), id).
		Scan(&sess.ID, &sess.UserID, &sess.CSRFToken, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	sess.ExpiresAt = time.Unix(expires, 0).UTC()
	return sess, nil
}

// DeleteSession ends one login.
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM session WHERE id = ?`), id)
	return err
}

// DeleteUserSessions ends every login of a user.
func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM session WHERE user_id = ?`), userID)
	return err
}

// DeleteUserSessionsExcept ends every login of a user but keepID.
func (s *Store) DeleteUserSessionsExcept(ctx context.Context, userID, keepID string) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM session WHERE user_id = ? AND id <> ?`), userID, keepID)
	return err
}

// CreateInvite stores a one-use invite; tokenHash is the SHA-256 of its token.
func (s *Store) CreateInvite(ctx context.Context, id, tokenHash, email, createdBy string, expiresAt time.Time) error {
	email = strings.TrimSpace(email)
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO invite (id, token_hash, email, email_lower, is_admin, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, 0, ?, ?, ?)`),
		id, tokenHash, email, strings.ToLower(email), createdBy, time.Now().UTC().Unix(), expiresAt.UTC().Unix())
	return err
}

// AcceptInvite creates the invited account and burns the invite, atomically.
func (s *Store) AcceptInvite(ctx context.Context, tokenHash, passwordHash string, now time.Time) (User, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback()
	var id, email string
	var expires int64
	var used sql.NullInt64
	err = tx.QueryRowContext(ctx, s.Rebind(`SELECT id, email, expires_at, used_at FROM invite WHERE token_hash = ?`), tokenHash).
		Scan(&id, &email, &expires, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	if used.Valid {
		return User{}, ErrInviteUsed
	}
	if !now.Before(time.Unix(expires, 0)) {
		return User{}, ErrInviteExpired
	}
	u, err := s.insertUser(ctx, tx, email, passwordHash, false, false)
	if err != nil {
		return User{}, err
	}
	res, err := tx.ExecContext(ctx, s.Rebind(`UPDATE invite SET used_at = ? WHERE id = ? AND used_at IS NULL`), now.UTC().Unix(), id)
	if err != nil {
		return User{}, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return User{}, ErrInviteUsed
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return u, nil
}

func affected(res sql.Result, err error) error {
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
