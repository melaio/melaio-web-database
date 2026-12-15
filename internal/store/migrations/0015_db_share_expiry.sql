-- SPDX-License-Identifier: AGPL-3.0-only
-- When a share link stops opening (spec P7, US-P7.2.1), in Unix milliseconds.
-- 0 is a link made before links expired: the server gives it a date when it
-- starts (expireOldShares in internal/store/share.go), as SQLite and Postgres
-- read the current time in different ways. The index serves the hourly cleanup.
ALTER TABLE db_share ADD COLUMN expires_at BIGINT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS db_share_expires ON db_share (expires_at);
