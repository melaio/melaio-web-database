// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrConnectionName is a second connection with a name already in use.
var ErrConnectionName = errors.New("store: connection name already in use")

// ConnectionRow is one connection as it is stored: secrets are sealed
// ciphertext and KeyID names the MASTER_KEY that sealed them.
type ConnectionRow struct {
	ID            string
	Name          string
	Driver        string
	Host          string
	Port          int
	Database      string
	Params        string
	SSHHost       string
	SSHPort       int
	SSHUser       string
	SSHAuth       string
	SSHSecret     string
	SSHKeyID      string
	SSHKnownHosts string
	ShowSystem    bool // the tree shows the server's system schemas (US-P6.2.1)
	Profiles      []ProfileRow
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// ProfileRow is one database user of a connection.
type ProfileRow struct {
	ID       string
	Name     string
	User     string
	Secret   string
	KeyID    string
	ReadOnly bool
}

const connectionColumns = `id, name, driver, host, port, database_name, params, ssh_host, ssh_port, ssh_user, ssh_auth, ssh_secret, ssh_key_id, ssh_known_hosts, show_system, created_at, updated_at`

// CreateConnection stores a connection and its profiles.
func (s *Store) CreateConnection(ctx context.Context, c ConnectionRow) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.connectionNameFree(ctx, tx, c.Name, ""); err != nil {
		return err
	}
	now := time.Now().UTC().Unix()
	if _, err := tx.ExecContext(ctx, s.Rebind(`INSERT INTO connection (`+connectionColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		c.ID, c.Name, c.Driver, c.Host, c.Port, c.Database, c.Params,
		c.SSHHost, c.SSHPort, c.SSHUser, c.SSHAuth, c.SSHSecret, c.SSHKeyID, c.SSHKnownHosts,
		boolInt(c.ShowSystem), now, now); err != nil {
		return err
	}
	if err := s.insertProfiles(ctx, tx, c.ID, c.Profiles); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateConnection replaces a connection and its profiles; ErrNotFound when
// the id is gone.
func (s *Store) UpdateConnection(ctx context.Context, c ConnectionRow) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.connectionNameFree(ctx, tx, c.Name, c.ID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, s.Rebind(`UPDATE connection SET name = ?, driver = ?, host = ?, port = ?, database_name = ?, params = ?, ssh_host = ?, ssh_port = ?, ssh_user = ?, ssh_auth = ?, ssh_secret = ?, ssh_key_id = ?, ssh_known_hosts = ?, show_system = ?, updated_at = ? WHERE id = ?`),
		c.Name, c.Driver, c.Host, c.Port, c.Database, c.Params,
		c.SSHHost, c.SSHPort, c.SSHUser, c.SSHAuth, c.SSHSecret, c.SSHKeyID, c.SSHKnownHosts,
		boolInt(c.ShowSystem), time.Now().UTC().Unix(), c.ID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, s.Rebind(`DELETE FROM connection_profile WHERE connection_id = ?`), c.ID); err != nil {
		return err
	}
	if err := s.insertProfiles(ctx, tx, c.ID, c.Profiles); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) connectionNameFree(ctx context.Context, ex querier, name, except string) error {
	var id string
	err := ex.QueryRowContext(ctx, s.Rebind(`SELECT id FROM connection WHERE name = ? AND id <> ?`), name, except).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrConnectionName
}

func (s *Store) insertProfiles(ctx context.Context, ex querier, connectionID string, profiles []ProfileRow) error {
	for i, p := range profiles {
		if _, err := ex.ExecContext(ctx, s.Rebind(`INSERT INTO connection_profile (id, connection_id, sort_order, name, user_name, secret, key_id, read_only) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`),
			p.ID, connectionID, i, p.Name, p.User, p.Secret, p.KeyID, boolInt(p.ReadOnly)); err != nil {
			return err
		}
	}
	return nil
}

// DeleteConnection drops a connection with its profiles and accepted host keys.
func (s *Store) DeleteConnection(ctx context.Context, id string) error {
	return affected(s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM connection WHERE id = ?`), id))
}

// ConnectionByID reads a connection with its profiles.
func (s *Store) ConnectionByID(ctx context.Context, id string) (ConnectionRow, error) {
	c, err := scanConnection(s.DB.QueryRowContext(ctx, s.Rebind(`SELECT `+connectionColumns+` FROM connection WHERE id = ?`), id))
	if err != nil {
		return ConnectionRow{}, err
	}
	if c.Profiles, err = s.profilesOf(ctx, c.ID); err != nil {
		return ConnectionRow{}, err
	}
	return c, nil
}

// Connections lists every connection with its profiles.
func (s *Store) Connections(ctx context.Context) ([]ConnectionRow, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+connectionColumns+` FROM connection ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var out []ConnectionRow
	for rows.Next() {
		c, err := scanConnection(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].Profiles, err = s.profilesOf(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) profilesOf(ctx context.Context, connectionID string) ([]ProfileRow, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT id, name, user_name, secret, key_id, read_only FROM connection_profile WHERE connection_id = ? ORDER BY sort_order, name`), connectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProfileRow
	for rows.Next() {
		var p ProfileRow
		var readOnly int
		if err := rows.Scan(&p.ID, &p.Name, &p.User, &p.Secret, &p.KeyID, &readOnly); err != nil {
			return nil, err
		}
		p.ReadOnly = readOnly != 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func scanConnection(scanner interface{ Scan(dest ...any) error }) (ConnectionRow, error) {
	var c ConnectionRow
	var showSystem int
	var created, updated int64
	err := scanner.Scan(&c.ID, &c.Name, &c.Driver, &c.Host, &c.Port, &c.Database, &c.Params,
		&c.SSHHost, &c.SSHPort, &c.SSHUser, &c.SSHAuth, &c.SSHSecret, &c.SSHKeyID, &c.SSHKnownHosts,
		&showSystem, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return ConnectionRow{}, ErrNotFound
	}
	if err != nil {
		return ConnectionRow{}, err
	}
	c.ShowSystem = showSystem != 0
	c.CreatedAt = time.Unix(created, 0).UTC()
	c.UpdatedAt = time.Unix(updated, 0).UTC()
	return c, nil
}

// SSHHostKeys lists the fingerprints the admin accepted for a connection.
func (s *Store) SSHHostKeys(ctx context.Context, connectionID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, s.Rebind(`SELECT fingerprint FROM ssh_host_key WHERE connection_id = ? ORDER BY fingerprint`), connectionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// AddSSHHostKey records a fingerprint the admin accepted; adding twice
// changes nothing.
func (s *Store) AddSSHHostKey(ctx context.Context, connectionID, fingerprint string) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO ssh_host_key (connection_id, fingerprint, accepted_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`),
		connectionID, fingerprint, time.Now().UTC().Unix())
	return err
}
