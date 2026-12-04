-- SPDX-License-Identifier: AGPL-3.0-only
-- Connections, their database-user profiles and accepted SSH host keys
-- (US-DBS1.3.1). Secrets are sealed by internal/secret; key_id names the
-- MASTER_KEY that sealed them. Shared by SQLite and Postgres.
CREATE TABLE IF NOT EXISTS connection (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    driver          TEXT NOT NULL,
    host            TEXT NOT NULL DEFAULT '',
    port            INTEGER NOT NULL DEFAULT 0,
    database_name   TEXT NOT NULL DEFAULT '',
    params          TEXT NOT NULL DEFAULT '',
    ssh_host        TEXT NOT NULL DEFAULT '',
    ssh_port        INTEGER NOT NULL DEFAULT 0,
    ssh_user        TEXT NOT NULL DEFAULT '',
    ssh_auth        TEXT NOT NULL DEFAULT '',
    ssh_secret      TEXT NOT NULL DEFAULT '',
    ssh_key_id      TEXT NOT NULL DEFAULT '',
    ssh_known_hosts TEXT NOT NULL DEFAULT '',
    created_at      BIGINT NOT NULL,
    updated_at      BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS connection_name ON connection (name);

CREATE TABLE IF NOT EXISTS connection_profile (
    id            TEXT PRIMARY KEY,
    connection_id TEXT NOT NULL REFERENCES connection (id) ON DELETE CASCADE,
    sort_order    INTEGER NOT NULL DEFAULT 0,
    name          TEXT NOT NULL,
    user_name     TEXT NOT NULL DEFAULT '',
    secret        TEXT NOT NULL DEFAULT '',
    key_id        TEXT NOT NULL DEFAULT '',
    read_only     INTEGER NOT NULL DEFAULT 0
);

CREATE UNIQUE INDEX IF NOT EXISTS connection_profile_name ON connection_profile (connection_id, name);
CREATE INDEX IF NOT EXISTS connection_profile_connection ON connection_profile (connection_id);

CREATE TABLE IF NOT EXISTS ssh_host_key (
    connection_id TEXT NOT NULL REFERENCES connection (id) ON DELETE CASCADE,
    fingerprint   TEXT NOT NULL,
    accepted_at   BIGINT NOT NULL,
    PRIMARY KEY (connection_id, fingerprint)
);
