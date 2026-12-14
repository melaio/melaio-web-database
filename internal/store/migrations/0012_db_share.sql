-- SPDX-License-Identifier: AGPL-3.0-only
-- Share links to rows of a query result (spec P4, API-SHARE-*). A snapshot
-- keeps a copy of the picked rows as JSON in body until its owner removes it;
-- only the hash of its token is kept, as for a session. Deleting the owner or
-- the connection takes the shares with it. Shared by SQLite and Postgres;
-- times are Unix milliseconds, opened_at 0 until the link is first opened.
CREATE TABLE IF NOT EXISTS db_share (
    id            TEXT PRIMARY KEY,
    token_hash    TEXT NOT NULL UNIQUE,
    owner_id      TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    connection_id TEXT NOT NULL REFERENCES connection (id) ON DELETE CASCADE,
    kind          TEXT NOT NULL,
    is_public     INTEGER NOT NULL DEFAULT 0,
    body          TEXT NOT NULL,
    row_count     INTEGER NOT NULL DEFAULT 0,
    created_at    BIGINT NOT NULL,
    opened_at     BIGINT NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS db_share_owner ON db_share (owner_id, created_at);
