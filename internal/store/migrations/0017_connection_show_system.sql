-- SPDX-License-Identifier: AGPL-3.0-only
-- Whether a connection's tree shows the server's system schemas (spec P6,
-- US-P6.2.1, API-CONN-SAVE). An admin turns it on per connection; the ones
-- made before this stay off. Shared by SQLite and Postgres.
ALTER TABLE connection ADD COLUMN show_system INTEGER NOT NULL DEFAULT 0;
