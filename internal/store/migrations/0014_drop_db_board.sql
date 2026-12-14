-- SPDX-License-Identifier: AGPL-3.0-only
-- Dashboards were removed (SCR-DBW-BOARDS and API-DB-BOARD-* are retired).
-- Saved Scripts and their charts stay; drop the dashboards and who viewed them.
DROP TABLE IF EXISTS db_board_viewer;
DROP TABLE IF EXISTS db_board;
