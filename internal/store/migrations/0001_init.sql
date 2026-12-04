-- SPDX-License-Identifier: AGPL-3.0-only
-- Shared by SQLite and Postgres: keep to portable SQL.
-- Server-wide settings; later stories add their own tables.
CREATE TABLE IF NOT EXISTS settings (
    name       TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
