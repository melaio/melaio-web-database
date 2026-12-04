-- SPDX-License-Identifier: AGPL-3.0-only
-- An account an admin created with a first password must choose its own
-- at the next sign-in (API-USER-CREATE).
ALTER TABLE "user" ADD COLUMN must_change_password INTEGER NOT NULL DEFAULT 0;
