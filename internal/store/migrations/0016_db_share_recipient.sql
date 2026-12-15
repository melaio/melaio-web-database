-- SPDX-License-Identifier: AGPL-3.0-only
-- Share links for picked accounts (spec P7, US-P7.3.1). restricted is 1 when
-- only the sharer and the accounts in db_share_recipient open the link. It is
-- a column of its own because deleting the last recipient's account empties
-- the list, and the link must not open to every account then. Deleting the
-- share or the account removes the row. Shared by SQLite and Postgres.
ALTER TABLE db_share ADD COLUMN restricted INTEGER NOT NULL DEFAULT 0;

CREATE TABLE IF NOT EXISTS db_share_recipient (
    share_id TEXT NOT NULL REFERENCES db_share (id) ON DELETE CASCADE,
    user_id  TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    PRIMARY KEY (share_id, user_id)
);
