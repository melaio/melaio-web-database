-- SPDX-License-Identifier: AGPL-3.0-only
-- Dashboards (spec P3, API-DB-BOARD-*): tiles of the owner's Scripts and the
-- filters they share, as JSON in body; deleting the owner takes them with it.
-- A viewer is an account (kind 'user') or every account with a role ('role').
-- Shared by SQLite and Postgres; times are Unix milliseconds.
CREATE TABLE IF NOT EXISTS db_board (
    id         TEXT PRIMARY KEY,
    owner_id   TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    body       TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    updated_at BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS db_board_owner ON db_board (owner_id, updated_at);

CREATE TABLE IF NOT EXISTS db_board_viewer (
    board_id TEXT NOT NULL REFERENCES db_board (id) ON DELETE CASCADE,
    kind     TEXT NOT NULL,
    ref_id   TEXT NOT NULL,
    PRIMARY KEY (board_id, kind, ref_id)
);

CREATE INDEX IF NOT EXISTS db_board_viewer_ref ON db_board_viewer (kind, ref_id);
