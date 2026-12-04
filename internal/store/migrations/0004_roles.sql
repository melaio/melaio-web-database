-- SPDX-License-Identifier: AGPL-3.0-only
-- Roles, their grants and their user/team assignments (US-DBS1.3.2).
-- databases and functions are JSON arrays. Shared by SQLite and Postgres.
CREATE TABLE IF NOT EXISTS role (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    created_at BIGINT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS role_name ON role (name);

CREATE TABLE IF NOT EXISTS role_grant (
    role_id       TEXT NOT NULL REFERENCES role (id) ON DELETE CASCADE,
    sort_order    INTEGER NOT NULL DEFAULT 0,
    connection_id TEXT NOT NULL REFERENCES connection (id) ON DELETE CASCADE,
    databases     TEXT NOT NULL,
    functions     TEXT NOT NULL,
    profile       TEXT NOT NULL,
    PRIMARY KEY (role_id, sort_order)
);

CREATE INDEX IF NOT EXISTS role_grant_connection ON role_grant (connection_id);

CREATE TABLE IF NOT EXISTS role_assignment_user (
    role_id TEXT NOT NULL REFERENCES role (id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES "user" (id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, user_id)
);

CREATE TABLE IF NOT EXISTS role_assignment_team (
    role_id TEXT NOT NULL REFERENCES role (id) ON DELETE CASCADE,
    team_id TEXT NOT NULL REFERENCES team (id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, team_id)
);
