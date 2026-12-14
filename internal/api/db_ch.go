package api

import (
	"net/http"

	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// API-DB-CH-MONITOR: POST /api/db/ch/monitor — one view of a ClickHouse
// database's activity (queries, mutations, merges, storage); the monitor tab
// refreshes it while open.
func (a *API) dbCHMonitor(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
		View       string `json:"view"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, in.Database, authz.Monitor, "")
	if !ok {
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, d.ReadOnly)
	if !ok {
		return
	}
	out, err := h.DB.CHMonitor(r.Context(), in.Database, in.View)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
	a.publish(r, s, in.Connection, "", map[string]any{"view": in.View})
}

// API-DB-CH-TABLE-STATS: POST /api/db/ch/table-stats — a ClickHouse table's
// Info page: engine and keys, size on disk, compression by column, partitions.
func (a *API) dbCHTableStats(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
		Schema     string `json:"schema"`
		Table      string `json:"table"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, authDatabase(row.Driver, in.Database, in.Schema), authz.Browse, "")
	if !ok {
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, d.ReadOnly)
	if !ok {
		return
	}
	st, err := h.DB.CHTableStats(r.Context(), in.Schema, in.Table)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
	a.publish(r, s, in.Connection, "", nil)
}

// API-DB-CH-QUERYLOG: POST /api/db/ch/query-log — what ran in a ClickHouse
// database, read from system.query_log: query by query (view "history") or
// grouped by normalized_query_hash (view "top"). Only the connection's own
// ClickHouse user's; mine: only what this account ran from db-server (its
// log_comment). Read only, behind the Monitor grant (spec P2, FR-P2.3).
func (a *API) dbCHQueryLog(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Mine       bool   `json:"mine"`
		dbc.CHLogReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, in.Database, authz.Monitor, "")
	if !ok {
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, d.ReadOnly)
	if !ok {
		return
	}
	in.Comment = ""
	if in.Mine {
		in.Comment = dbc.LogComment(s.user.ID)
	}
	out, err := h.DB.CHQueryLog(r.Context(), in.CHLogReq)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
	a.publish(r, s, in.Connection, "", map[string]any{"view": in.View})
}

// API-DB-CH-KILL: POST /api/db/ch/kill — kills a query running in a ClickHouse
// database (only the connection's own user's), or one of its mutations.
func (a *API) dbCHKill(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
		Kind       string `json:"kind"` // query, mutation
		ID         string `json:"id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, in.Database, authz.Terminate, "")
	if !ok {
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, false)
	if !ok {
		return
	}
	if err := h.DB.CHKill(r.Context(), in.Database, in.Kind, in.ID); err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	a.publish(r, s, in.Connection, "", map[string]any{"kind": in.Kind, "id": in.ID})
}
