-- SPDX-License-Identifier: AGPL-3.0-only
-- A script's chart (US-P3.2.1, API-DB-SCRIPT-SAVE): how its result draws in
-- the Chart view, as JSON with version 1; '' — it opens as the table.
ALTER TABLE db_script ADD COLUMN chart TEXT NOT NULL DEFAULT '';
