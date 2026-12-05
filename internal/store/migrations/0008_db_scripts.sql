-- SPDX-License-Identifier: AGPL-3.0-only
-- The scripts an account saves (My scripts, API-DB-SCRIPT-*): the SQL and,
-- when it has one, the connection and database it runs on. Each account sees
-- only its own; deleting the account takes them with it. Shared by SQLite and
-- Postgres; times are Unix milliseconds.
CREATE TABLE IF NOT EXISTS db_script (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    sql_text      TEXT NOT NULL,
    connection_id TEXT NOT NULL DEFAULT '',
    database_name TEXT NOT NULL DEFAULT '',
    created_at    BIGINT NOT NULL,
    updated_at    BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS db_script_user_updated ON db_script (user_id, updated_at);
