// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/store"
)

type roleGrantInput struct {
	Connection string   `json:"connection"`
	Databases  []string `json:"databases"`
	Functions  []string `json:"functions"`
	Profile    string   `json:"profile"`
}

type roleInput struct {
	Name   string           `json:"name"`
	Grants []roleGrantInput `json:"grants"`
}

func functionNames(fns []authz.Function) []string {
	out := make([]string, len(fns))
	for i, f := range fns {
		out[i] = string(f)
	}
	return out
}

func roleJSON(r store.RoleRow, users []store.User) map[string]any {
	grants := make([]map[string]any, 0, len(r.Grants))
	for _, g := range r.Grants {
		dbs, fns := g.Databases, g.Functions
		if dbs == nil {
			dbs = []string{}
		}
		if fns == nil {
			fns = []string{}
		}
		grants = append(grants, map[string]any{
			"connection": g.ConnectionID, "databases": dbs, "functions": fns, "profile": g.Profile,
		})
	}
	us := make([]map[string]any, 0, len(users))
	for _, u := range users {
		us = append(us, map[string]any{"id": u.ID, "email": u.Email})
	}
	return map[string]any{
		"id": r.ID, "name": r.Name, "grants": grants,
		"assignments": map[string]any{"users": us},
	}
}

func (a *API) roleWithAssignments(ctx context.Context, id string) (map[string]any, error) {
	r, err := a.st.RoleByID(ctx, id)
	if err != nil {
		return nil, err
	}
	users, err := a.st.RoleUsers(ctx, id)
	if err != nil {
		return nil, err
	}
	return roleJSON(r, users), nil
}

// API-ROLE-LIST: GET /api/roles
func (a *API) listRoles(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	roles, err := a.st.Roles(r.Context())
	if err != nil {
		a.internal(w, "read roles", err)
		return
	}
	out := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		m, err := a.roleWithAssignments(r.Context(), role.ID)
		if err != nil {
			a.internal(w, "read role", err)
			return
		}
		out = append(out, m)
	}
	templates := make([]map[string]any, 0, len(authz.Templates))
	for _, tm := range authz.Templates {
		templates = append(templates, map[string]any{"name": tm.Name, "functions": functionNames(tm.Functions)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"roles": out, "templates": templates})
}

// API-ROLE-SAVE: POST /api/roles
func (a *API) createRole(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	in, ok := a.readRoleInput(w, r)
	if !ok {
		return
	}
	id, err := store.NewID()
	if err != nil {
		a.internal(w, "new role id", err)
		return
	}
	in.ID = id
	if err := a.st.CreateRole(r.Context(), in); err != nil {
		a.roleError(w, err)
		return
	}
	auditShareChange(r, in.Name, nil, in.Grants)
	role, err := a.roleWithAssignments(r.Context(), id)
	if err != nil {
		a.internal(w, "read role", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"role": role})
}

// API-ROLE-SAVE: PUT /api/roles/{id}
func (a *API) updateRole(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	id := r.PathValue("id")
	in, ok := a.readRoleInput(w, r)
	if !ok {
		return
	}
	in.ID = id
	before, err := a.st.RoleByID(r.Context(), id)
	if err != nil {
		a.roleError(w, err)
		return
	}
	affected, err := a.st.RoleAffectedUserIDs(r.Context(), id)
	if err != nil {
		a.internal(w, "read role users", err)
		return
	}
	if err := a.st.UpdateRole(r.Context(), in); err != nil {
		a.roleError(w, err)
		return
	}
	auditShareChange(r, in.Name, before.Grants, in.Grants)
	a.closeStaleDBSessions(r.Context(), affected)
	role, err := a.roleWithAssignments(r.Context(), id)
	if err != nil {
		a.internal(w, "read role", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"role": role})
}

// API-ROLE-DELETE: DELETE /api/roles/{id}
func (a *API) deleteRole(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	id := r.PathValue("id")
	before, err := a.st.RoleByID(r.Context(), id)
	if err != nil {
		a.roleError(w, err)
		return
	}
	affected, err := a.st.RoleAffectedUserIDs(r.Context(), id)
	if err != nil {
		a.internal(w, "read role users", err)
		return
	}
	if err := a.st.DeleteRole(r.Context(), id); err != nil {
		a.roleError(w, err)
		return
	}
	auditShareChange(r, before.Name, before.Grants, nil)
	a.closeStaleDBSessions(r.Context(), affected)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// API-ROLE-ASSIGN: POST /api/roles/{id}/assignments
func (a *API) assignRole(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	roleID := r.PathValue("id")
	if _, err := a.st.RoleByID(r.Context(), roleID); err != nil {
		a.roleError(w, err)
		return
	}
	userID, ok := a.assignmentTarget(w, r)
	if !ok {
		return
	}
	if _, err := a.st.UserByID(r.Context(), userID); err != nil {
		a.userError(w, err)
		return
	}
	if err := a.st.AssignRoleToUser(r.Context(), roleID, userID); err != nil {
		a.internal(w, "assign role", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// API-ROLE-ASSIGN: DELETE /api/roles/{id}/assignments
func (a *API) unassignRole(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	roleID := r.PathValue("id")
	userID, ok := a.assignmentTarget(w, r)
	if !ok {
		return
	}
	if err := a.st.UnassignRoleFromUser(r.Context(), roleID, userID); err != nil {
		a.roleError(w, err)
		return
	}
	a.closeStaleDBSessions(r.Context(), []string{userID})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) assignmentTarget(w http.ResponseWriter, r *http.Request) (string, bool) {
	var in struct {
		UserID string `json:"userId"`
	}
	if !readJSON(w, r, &in) {
		return "", false
	}
	userID := strings.TrimSpace(in.UserID)
	if userID == "" {
		writeError(w, http.StatusBadRequest, "assign a role to one user (userId)")
		return "", false
	}
	return userID, true
}

// API-PERM-ME: GET /api/me/permissions
func (a *API) myPermissions(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	perms, err := authz.Permissions(r.Context(), a.st, s.user.ID)
	if err != nil {
		a.internal(w, "read permissions", err)
		return
	}
	out := make([]map[string]any, 0, len(perms))
	for _, p := range perms {
		dbs := p.Databases
		if dbs == nil {
			dbs = []string{}
		}
		m := map[string]any{
			"roleId": p.RoleID, "role": p.RoleName,
			"connection": p.Connection, "databases": dbs,
			"functions": functionNames(p.Functions), "profile": p.Profile,
		}
		out = append(out, m)
	}
	shareOn, err := a.st.ShareEnabled(r.Context())
	if err != nil {
		a.internal(w, "read share switch", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"permissions": out, "shareEnabled": shareOn})
}

func (a *API) readRoleInput(w http.ResponseWriter, r *http.Request) (store.RoleRow, bool) {
	var in roleInput
	if !readJSON(w, r, &in) {
		return store.RoleRow{}, false
	}
	out := store.RoleRow{Name: strings.TrimSpace(in.Name)}
	if out.Name == "" || len(out.Name) > 80 {
		writeError(w, http.StatusBadRequest, "a role needs a name of at most 80 characters")
		return store.RoleRow{}, false
	}
	if len(in.Grants) == 0 || len(in.Grants) > 50 {
		writeError(w, http.StatusBadRequest, "a role needs one to fifty grants")
		return store.RoleRow{}, false
	}
	seen := map[string]bool{}
	for i, g := range in.Grants {
		connectionID := strings.TrimSpace(g.Connection)
		row, err := a.st.ConnectionByID(r.Context(), connectionID)
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("grant %d: connection %q not found", i+1, connectionID))
			return store.RoleRow{}, false
		}
		if err != nil {
			a.internal(w, "read connection", err)
			return store.RoleRow{}, false
		}
		databases, ok := normalizeDatabases(g.Databases)
		if !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("grant %d: databases is either [\"*\"] or a list of names", i+1))
			return store.RoleRow{}, false
		}
		functions, ok := normalizeFunctions(g.Functions)
		if !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("grant %d: functions are %s", i+1, functionList()))
			return store.RoleRow{}, false
		}
		profile, ok := canonicalProfile(row.Profiles, g.Profile)
		if !ok {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("grant %d: connection %q has no profile %q", i+1, row.Name, strings.TrimSpace(g.Profile)))
			return store.RoleRow{}, false
		}
		grant := store.RoleGrantRow{ConnectionID: connectionID, Databases: databases, Functions: functions, Profile: profile}
		key := strings.Join([]string{connectionID, strings.Join(databases, "\x00"), strings.Join(functions, "\x00"), profile}, "\x01")
		if seen[key] {
			continue
		}
		seen[key] = true
		out.Grants = append(out.Grants, grant)
	}
	return out, true
}

func normalizeDatabases(in []string) ([]string, bool) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, d := range in {
		d = strings.TrimSpace(d)
		if d == "" || (d == "*" && len(in) > 1) {
			return nil, false
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out, len(out) > 0
}

func normalizeFunctions(in []string) ([]string, bool) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, name := range in {
		name = strings.TrimSpace(name)
		f := authz.Function(name)
		if !authz.Valid(f) {
			return nil, false
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out, len(out) > 0
}

func functionList() string {
	names := functionNames(authz.All)
	return strings.Join(names, ", ")
}

func canonicalProfile(profiles []store.ProfileRow, name string) (string, bool) {
	name = strings.TrimSpace(name)
	for _, p := range profiles {
		if strings.EqualFold(p.Name, name) {
			return p.Name, true
		}
	}
	return "", false
}

// roleError answers a failed role call; it shares store.ErrNotFound with role
// assignments.
func (a *API) roleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "role or assignment not found")
	case errors.Is(err, store.ErrRoleName):
		writeError(w, http.StatusConflict, "a role with that name already exists")
	default:
		a.internal(w, "role", err)
	}
}

func (a *API) userError(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	a.internal(w, "user", err)
}

// closeStaleDBSessions closes the live sessions of these users whose
// (connection, profile) a role change no longer grants (AC7).
func (a *API) closeStaleDBSessions(ctx context.Context, userIDs []string) {
	seen := map[string]bool{}
	for _, id := range userIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		perms, err := authz.Permissions(ctx, a.st, id)
		if err != nil {
			slog.Error("permissions after a role change", "err", err)
			continue
		}
		allowed := make(map[string]bool, len(perms))
		for _, p := range perms {
			allowed[p.Connection+"\x00"+p.Profile] = true
		}
		a.dbSessions.CloseDisallowed(id, func(connection, profile string) bool {
			return allowed[connection+"\x00"+profile]
		})
	}
}

// authorize checks (connection, database, function) before a DB request (AC3)
// and picks the profile the request runs as (AC4); it writes the 403 itself
// and ok is false when it did. DB handlers call it before opening a session.
func (a *API) authorize(w http.ResponseWriter, r *http.Request, s sessionCtx, connectionID, database string, fn authz.Function, sql string) (authz.Decision, bool) {
	return a.authorizeAt(w, r, s, connectionID, database, fn, sql, true)
}

// authorizeConnection is authorize for a request about the connection itself
// (opening it, listing the databases it offers, classifying SQL): a blank
// database there means the whole connection, not the database it opens in.
func (a *API) authorizeConnection(w http.ResponseWriter, r *http.Request, s sessionCtx, connectionID, database string, fn authz.Function, sql string) (authz.Decision, bool) {
	return a.authorizeAt(w, r, s, connectionID, database, fn, sql, false)
}

func (a *API) authorizeAt(w http.ResponseWriter, r *http.Request, s sessionCtx, connectionID, database string, fn authz.Function, sql string, own bool) (authz.Decision, bool) {
	row, err := a.st.ConnectionByID(r.Context(), connectionID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "connection not found")
		return authz.Decision{}, false
	}
	if err != nil {
		a.internal(w, "read connection", err)
		return authz.Decision{}, false
	}
	// A data request that names no database runs in the connection's own: the
	// grant must cover that database, not the connection as a whole.
	if own {
		database = authDatabase(row.Driver, database, "", row.Database)
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(connectionID, database, string(fn), "", sql)
	}
	perms, err := authz.Permissions(r.Context(), a.st, s.user.ID)
	if err != nil {
		a.internal(w, "read permissions", err)
		return authz.Decision{}, false
	}
	profiles := make([]authz.ProfileInfo, 0, len(row.Profiles))
	for _, p := range row.Profiles {
		profiles = append(profiles, authz.ProfileInfo{Name: p.Name, ReadOnly: p.ReadOnly})
	}
	decision, err := authz.Check(perms, authz.Request{
		Connection: connectionID, Database: database, Function: fn, SQL: sql, Driver: row.Driver,
	}, profiles, authz.Options{})
	if err != nil {
		var denied *authz.Denied
		if errors.As(err, &denied) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "function": string(denied.Function)})
			return authz.Decision{}, false
		}
		a.internal(w, "authorize", err)
		return authz.Decision{}, false
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetProfile(decision.Profile)
	}
	return decision, true
}

// TrackDBSession registers a live DB session so a role change closes it when
// its connection and profile are no longer granted (AC7). US-DBS1.4.1 calls
// it on Open and closes the handle on EndSession.
func (a *API) TrackDBSession(userID, connectionID, profile string, closer func() error) *authz.Opened {
	return a.dbSessions.Track(userID, connectionID, profile, closer)
}
