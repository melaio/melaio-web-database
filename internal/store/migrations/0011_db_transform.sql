-- SPDX-License-Identifier: AGPL-3.0-only
-- Per-table transforms (spec P5, API-DB-TRANSFORM-*): an admin's CEL computed
-- columns and row filter for one table of a connection, as JSON in body.
-- One per table; version goes up on each save. Deleting the connection takes
-- them with it. Shared by SQLite and Postgres; times are Unix milliseconds.
CREATE TABLE IF NOT EXISTS db_transform (
    id          TEXT PRIMARY KEY,
    conn_id     TEXT NOT NULL REFERENCES connection (id) ON DELETE CASCADE,
    schema_name TEXT NOT NULL,
    table_name  TEXT NOT NULL,
    body        TEXT NOT NULL,
    version     INTEGER NOT NULL,
    updated_by  TEXT NOT NULL,
    created_at  BIGINT NOT NULL,
    updated_at  BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS db_transform_table ON db_transform (conn_id, schema_name, table_name);
