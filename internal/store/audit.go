// SPDX-License-Identifier: AGPL-3.0-only

package store

import (
	"context"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
)

// WriteAudit appends one audit row (US-DBS1.3.3 AC1). There is no update or
// delete method: the API has none, and only PurgeAudit removes expired rows
// (AC4).
func (s *Store) WriteAudit(ctx context.Context, e audit.Entry) error {
	_, err := s.DB.ExecContext(ctx, s.Rebind(`INSERT INTO audit
    (ts, user_id, user_email, ip, api_id, connection_id, database_name, function_name, profile, statement, result, row_count, duration_ms)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`),
		e.TS.UTC().UnixMicro(), e.UserID, e.UserEmail, e.IP, e.APIID,
		e.Connection, e.Database, e.Function, e.Profile, e.Statement,
		string(e.Result), e.Rows, e.Duration.Milliseconds())
	return err
}

// AuditRows reads the rows matching f, newest first (AC3).
func (s *Store) AuditRows(ctx context.Context, f audit.Filter) ([]audit.Entry, error) {
	q := `SELECT ts, user_id, user_email, ip, api_id, connection_id, database_name, function_name, profile, statement, result, row_count, duration_ms
FROM audit WHERE 1 = 1`
	args := make([]any, 0, 9)
	if f.APIID != "" {
		q += ` AND api_id = ?`
		args = append(args, f.APIID)
	}
	if f.User != "" {
		q += ` AND (user_id = ? OR user_email = ?)`
		args = append(args, f.User, f.User)
	}
	if f.Connection != "" {
		q += ` AND connection_id = ?`
		args = append(args, f.Connection)
	}
	if f.Function != "" {
		q += ` AND function_name = ?`
		args = append(args, f.Function)
	}
	if f.Result != "" {
		q += ` AND result = ?`
		args = append(args, string(f.Result))
	}
	if !f.From.IsZero() {
		q += ` AND ts >= ?`
		args = append(args, f.From.UTC().UnixMicro())
	}
	if !f.To.IsZero() {
		q += ` AND ts <= ?`
		args = append(args, f.To.UTC().UnixMicro())
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	q += ` ORDER BY ts DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.DB.QueryContext(ctx, s.Rebind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []audit.Entry
	for rows.Next() {
		var e audit.Entry
		var ts, ms int64
		var result string
		if err := rows.Scan(&ts, &e.UserID, &e.UserEmail, &e.IP, &e.APIID,
			&e.Connection, &e.Database, &e.Function, &e.Profile, &e.Statement,
			&result, &e.Rows, &ms); err != nil {
			return nil, err
		}
		e.TS = time.UnixMicro(ts).UTC()
		e.Result = audit.Result(result)
		e.Duration = time.Duration(ms) * time.Millisecond
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeAudit deletes the rows older than before and returns how many went
// (AC4). It is the only delete the audit table has.
func (s *Store) PurgeAudit(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.DB.ExecContext(ctx, s.Rebind(`DELETE FROM audit WHERE ts < ?`), before.UTC().UnixMicro())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
