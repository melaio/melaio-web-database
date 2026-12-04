-- SPDX-License-Identifier: AGPL-3.0-only
-- The append-only audit log (US-DBS1.3.3). No foreign keys: a row must
-- outlive the user, connection or role it names. Shared by SQLite and
-- Postgres; ts is Unix microseconds.
CREATE TABLE IF NOT EXISTS audit (
    ts            BIGINT NOT NULL,
    user_id       TEXT NOT NULL DEFAULT '',
    user_email    TEXT NOT NULL DEFAULT '',
    ip            TEXT NOT NULL DEFAULT '',
    api_id        TEXT NOT NULL DEFAULT '',
    connection_id TEXT NOT NULL DEFAULT '',
    database_name TEXT NOT NULL DEFAULT '',
    function_name TEXT NOT NULL DEFAULT '',
    profile       TEXT NOT NULL DEFAULT '',
    statement     TEXT NOT NULL DEFAULT '',
    result        TEXT NOT NULL,
    row_count     BIGINT NOT NULL DEFAULT 0,
    duration_ms   BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS audit_ts ON audit (ts);
CREATE INDEX IF NOT EXISTS audit_user_ts ON audit (user_id, ts);
CREATE INDEX IF NOT EXISTS audit_connection_ts ON audit (connection_id, ts);
