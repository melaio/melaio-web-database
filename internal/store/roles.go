// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// ErrRoleName is a second role with a name already in use.
var ErrRoleName = errors.New("store: role name already in use")

// RoleRow is one role and its grants.
type RoleRow struct {
	ID        string
	Name      string
	Grants    []RoleGrantRow
	CreatedAt time.Time
}

// RoleGrantRow is one grant: a connection, the databases, the functions and
// the database-user profile a request runs as.
type RoleGrantRow struct {
	ConnectionID string
	Databases    []string
	Functions    []string
	Profile      string
}

// EffectiveGrant is one grant of one role that reaches a user.
type EffectiveGrant struct {
	RoleID, RoleName string
	ConnectionID     string
	Databases        []string
	Functions        []string
	Profile          string
}

// CreateRole stores a role and its grants.
func (s *Store) CreateRole(ctx context.Context, r RoleRow) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.roleNameFree(ctx, tx, r.Name, ""); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, s.Rebind(`INSERT INTO role (id, name, created_at) VALUES (?, ?, ?)`),
		r.ID, r.Name, time.Now().UTC().Unix()); err != nil {
		return err
	}
	if err := s.insertRoleGrants(ctx, tx, r.ID, r.Grants); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateRole replaces a role and its grants; ErrNotFound when the id is gone.
func (s *Store) UpdateRole(ctx context.Context, r RoleRow) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.roleNameFree(ctx, tx, r.Name, r.ID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, s.Rebind(`UPDATE role SET name = ? WHERE id = ?`), r.Name, r.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, s.Rebind(`DELETE FROM role_grant WHERE role_id = ?`), r.ID); err != nil {
		return err
	}
	if err := s.insertRoleGrants(ctx, tx, r.ID, r.Grants); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) roleNameFree(ctx context.Context, ex querier, name, except string) error {
	var id string
	err := ex.QueryRowContext(ctx, s.Rebind(`SELECT id FROM role WHERE name = ? AND id <> ?`), name, except).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrRoleName
}

func (s *Store) insertRoleGrants(ctx context.Context, ex querier, roleID string, grants []RoleGrantRow) error {
	for i, g := range grants {
		dbs, err := json.Marshal(g.Databases)
		if err != nil {
			return err
		}
		fns, err := json.Marshal(g.Functions)
		if err != nil {
			return err
		}
		if _, err := ex.ExecContext(ctx, s.Rebind(`INSERT INTO role_grant (role_id, sort_order, connection_id, databases, functions, profile) VALUES (?, ?, ?, ?, ?, ?)`),
			roleID, i, g.ConnectionID, string(dbs), string(fns), g.Profile); err != nil {
			return err
		}
	}
	return nil
}

// DeleteRole removes a role with its grants and assignments.
func (s *Store) DeleteRole(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM role WHERE id = ?`), id))
}

// RoleByID reads a role with its grants.
func (s *Store) RoleByID(ctx context.Context, id string) (RoleRow, error) {
	var r RoleRow
	var created int64
	err := s.DB.QueryRowContext(ctx, s.Rebind(`SELECT id, name, created_at FROM role WHERE id = ?`), id).
		Scan(&r.ID, &r.Name, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return RoleRow{}, ErrNotFound
	}
	if err != nil {
		return RoleRow{}, err
	}
	r.CreatedAt = time.Unix(created, 0).UTC()
	if r.Grants, err = s.roleGrants(ctx, id); err != nil {
		return RoleRow{}, err
	}
	return r, nil
}

// Roles lists every role with its grants.
func (s *Store) Roles(ctx context.Context) ([]RoleRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, created_at FROM role ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []RoleRow
	for rows.Next() {
		var r RoleRow
		var created int64
		if err := rows.Scan(&r.ID, &r.Name, &created); err != nil {
			rows.Close()
			return nil, err
		}
		r.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Grants, err = s.roleGrants(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) roleGrants(ctx context.Context, roleID string) ([]RoleGrantRow, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT connection_id, databases, functions, profile FROM role_grant WHERE role_id = ? ORDER BY sort_order`), roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoleGrantRow
	for rows.Next() {
		var g RoleGrantRow
		var dbs, fns string
		if err := rows.Scan(&g.ConnectionID, &dbs, &fns, &g.Profile); err != nil {
			return nil, err
		}
		if g.Databases, err = jsonList(dbs); err != nil {
			return nil, err
		}
		if g.Functions, err = jsonList(fns); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// AssignRoleToUser grants a role to a user; assigning twice changes nothing.
func (s *Store) AssignRoleToUser(ctx context.Context, roleID, userID string) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO role_assignment_user (role_id, user_id) VALUES (?, ?) ON CONFLICT DO NOTHING`), roleID, userID)
	return err
}

// UnassignRoleFromUser removes a role from a user.
func (s *Store) UnassignRoleFromUser(ctx context.Context, roleID, userID string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM role_assignment_user WHERE role_id = ? AND user_id = ?`), roleID, userID))
}

// RoleUsers lists the users a role is assigned to.
func (s *Store) RoleUsers(ctx context.Context, roleID string) ([]User, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT u.id, u.email, u.password_hash, u.is_admin, u.disabled, u.must_change_password, u.created_at FROM role_assignment_user a JOIN "user" u ON u.id = a.user_id WHERE a.role_id = ? ORDER BY u.email_lower`), roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var admin, disabled, mustChange int
		var created int64
		if err := rows.Scan(&u.ID, &u.Email, &u.PasswordHash, &admin, &disabled, &mustChange, &created); err != nil {
			return nil, err
		}
		u.IsAdmin, u.Disabled, u.MustChangePassword = admin != 0, disabled != 0, mustChange != 0
		u.CreatedAt = time.Unix(created, 0).UTC()
		out = append(out, u)
	}
	return out, rows.Err()
}

// RoleAffectedUserIDs lists every user a role reaches: the users a change to
// the role must re-check (AC7).
func (s *Store) RoleAffectedUserIDs(ctx context.Context, roleID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT user_id FROM role_assignment_user WHERE role_id = ? ORDER BY 1`), roleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// EffectiveGrants lists every grant of every role that reaches userID (AC2).
func (s *Store) EffectiveGrants(ctx context.Context, userID string) ([]EffectiveGrant, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT r.id, r.name, g.connection_id, g.databases, g.functions, g.profile
FROM role_assignment_user a
JOIN role r ON r.id = a.role_id
JOIN role_grant g ON g.role_id = r.id
WHERE a.user_id = ?
ORDER BY 2, 3, 6`), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EffectiveGrant
	for rows.Next() {
		var g EffectiveGrant
		var dbs, fns string
		if err := rows.Scan(&g.RoleID, &g.RoleName, &g.ConnectionID, &dbs, &fns, &g.Profile); err != nil {
			return nil, err
		}
		if g.Databases, err = jsonList(dbs); err != nil {
			return nil, err
		}
		var names []string
		if names, err = jsonList(fns); err != nil {
			return nil, err
		}
		g.Functions = names
		out = append(out, g)
	}
	return out, rows.Err()
}

// GrantDatabases lists every database the roles grant on connectionID through
// the profile, for the "broader than grants" warning of API-CONN-TEST.
func (s *Store) GrantDatabases(ctx context.Context, connectionID, profile string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT databases FROM role_grant WHERE connection_id = ? AND profile = ?`), connectionID, profile)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	seen := map[string]bool{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		list, err := jsonList(raw)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out, rows.Err()
}

func jsonList(s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(s), &out); err != nil {
		return nil, err
	}
	return out, nil
}
