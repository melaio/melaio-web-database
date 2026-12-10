package api

import (
	"net/http"

	"github.com/melaio/melaio-web-db/internal/authz"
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

// API-DB-CH-KILL: POST /api/db/ch/kill — kills a query running in a ClickHouse
// database, or one of its mutations.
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
