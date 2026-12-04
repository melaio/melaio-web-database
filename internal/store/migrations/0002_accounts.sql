-- SPDX-License-Identifier: AGPL-3.0-only
-- Accounts, sessions, invites and teams (US-DBS1.2.1).
-- Shared by SQLite and Postgres; "user" is quoted because Postgres reserves it.
CREATE TABLE IF NOT EXISTS "user" (
    id            TEXT PRIMARY KEY,
    email         TEXT NOT NULL,
    email_lower   TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    is_admin      INTEGER NOT NULL DEFAULT 0,
    disabled      INTEGER NOT NULL DEFAULT 0,
    created_at    BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS user_email_lower ON "user" (email_lower);

CREATE TABLE IF NOT EXISTS session (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    csrf_token TEXT NOT NULL,
    created_at BIGINT NOT NULL,
    expires_at BIGINT NOT NULL
);

CREATE INDEX IF NOT EXISTS session_user_id ON session (user_id);

CREATE TABLE IF NOT EXISTS invite (
    id          TEXT PRIMARY KEY,
    token_hash  TEXT NOT NULL,
    email       TEXT NOT NULL,
    email_lower TEXT NOT NULL,
    is_admin    INTEGER NOT NULL DEFAULT 0,
    created_by  TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    created_at  BIGINT NOT NULL,
    expires_at  BIGINT NOT NULL,
    used_at     BIGINT
);

CREATE UNIQUE INDEX IF NOT EXISTS invite_token_hash ON invite (token_hash);

CREATE TABLE IF NOT EXISTS team (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS team_member (
    team_id TEXT NOT NULL REFERENCES team (id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    PRIMARY KEY (team_id, user_id)
);
