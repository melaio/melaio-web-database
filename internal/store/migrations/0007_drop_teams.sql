-- SPDX-License-Identifier: AGPL-3.0-only
-- Teams were removed: roles are assigned to users only (SCR-DBW-ADMIN-TEAMS
-- and API-TEAM-* are retired). Drop team-based assignments and their tables.
DROP TABLE IF EXISTS role_assignment_team;
DROP TABLE IF EXISTS team_member;
DROP TABLE IF EXISTS team;
