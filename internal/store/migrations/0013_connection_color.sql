-- SPDX-License-Identifier: AGPL-3.0-only
-- Each account's own colour for a connection (API-CONN-COLOR): its tree row
-- and its tabs show it; other accounts keep theirs. Deleting the account or
-- the connection takes it with it. Shared by SQLite and Postgres; updated_at
-- is Unix milliseconds.
CREATE TABLE IF NOT EXISTS connection_color (
    user_id       TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    connection_id TEXT NOT NULL REFERENCES connection (id) ON DELETE CASCADE,
    color         TEXT NOT NULL,
    updated_at    BIGINT NOT NULL,
    PRIMARY KEY (user_id, connection_id)
);
