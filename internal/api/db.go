// SPDX-License-Identifier: Apache-2.0

// The Database tool's HTTP API (US-DBS1.4.1): each DB* method the desktop
// calls over Wails has a POST /api/db/{action} route that checks
// (connection, database, function), runs dbc on the server and records what
// it did. A connection is always named by its id, never by a Spec.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/conn"
	dbsession "github.com/melaio/melaio-web-db/internal/session"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/web"
	"github.com/melaio/melaio-web-db/internal/ws"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// resultJSON is one dbc.Result with AC6's truncated flag beside it.
type resultJSON struct {
	dbc.Result
	Truncated bool `json:"truncated,omitempty"`
	// Transform: the table's transform that shaped this result (spec P5).
	Transform *transformNote `json:"transform,omitempty"`
}

func resultOf(r dbc.Result) resultJSON { return resultJSON{Result: r, Truncated: r.More} }

// dbColRule is one Data-grid column rule; it belongs to the user, not a
// connection.
type dbColRule struct {
	Pattern string `json:"pattern"`
	Place   string `json:"place"` // pin | first | last | hide | blur
}

// sweepDB closes idle database sessions (AC3) until the server stops.
func (a *API) sweepDB() {
	interval := a.db.Idle() / 2
	if interval < time.Second {
		interval = time.Second
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-a.stopSweep:
			return
		case now := <-t.C:
			a.db.Sweep(now)
			a.sweepRedis(now)
		}
	}
}

// publish tells this user's WebSockets what an operation did (AC4).
func (a *API) publish(r *http.Request, s sessionCtx, connection, sessionID string, data map[string]any) {
	if a.events == nil {
		return
	}
	apiID := ""
	if rt, ok := web.RouteFrom(r.Context()); ok {
		apiID = rt.ID
	}
	a.events.Publish(s.user.ID, ws.Event{
		Type: "db", APIID: apiID, Connection: connection, Session: sessionID,
		State: "ok", At: time.Now().UnixMilli(), Data: data,
	})
}

// openDB reuses the user's handle for the profile or opens it (AC3).
func (a *API) openDB(w http.ResponseWriter, r *http.Request, s sessionCtx, connectionID, profile string, readOnly bool) (*dbsession.Handle, bool) {
	if h, ok := a.db.Get(s.user.ID, connectionID, profile); ok {
		a.db.Touch(s.user.ID, connectionID, profile)
		return h, true
	}
	h, ok := a.newHandle(w, r, s.user.ID, connectionID, profile, readOnly)
	if !ok {
		return nil, false
	}
	return a.db.Put(h), true
}

// newHandle opens connectionID on profile for userID, tracked so a role change
// closes it (AC7); the registry does not keep it yet. It writes the error
// itself, and ok is false when it did.
func (a *API) newHandle(w http.ResponseWriter, r *http.Request, userID, connectionID, profile string, readOnly bool) (*dbsession.Handle, bool) {
	res, err := a.connections.OpenProfile(r.Context(), connectionID, profile)
	if err != nil {
		a.dbError(w, err)
		return nil, false
	}
	if res.DB == nil {
		if res.Tunnel != nil {
			_ = res.Tunnel.Close()
		}
		writeError(w, http.StatusBadRequest, "this engine has no SQL database to browse: Redis, Elasticsearch and S3 have their own browser")
		return nil, false
	}
	if readOnly || res.ReadOnly {
		res.DB.SetReadOnly(true) // ClickHouse: the server itself refuses writes (US-P2.1.1)
	}
	opened := a.TrackDBSession(userID, connectionID, profile, res.Close)
	h := dbsession.NewHandle(userID, connectionID, profile, res.DB, readOnly, opened.Close)
	h.Info = dbsession.Info{Driver: res.Info.Driver, Version: res.Info.Version, Database: res.Info.Database, Via: res.Info.Via, Databases: res.Info.Databases}
	return h, true
}

// sessionTab checks that the query-tab id is this user's and records it on
// the handle (AC3).
func (a *API) sessionTab(w http.ResponseWriter, s sessionCtx, connectionID, profile, clientID string) (*dbsession.Handle, bool) {
	if strings.TrimSpace(clientID) == "" {
		writeError(w, http.StatusBadRequest, "a query tab needs a session id")
		return nil, false
	}
	if owner, ok := a.db.Owner(clientID); ok && owner != s.user.ID {
		writeError(w, http.StatusNotFound, "db session not found")
		return nil, false
	}
	h, err := a.db.Tab(s.user.ID, connectionID, profile, clientID)
	if err != nil {
		a.dbError(w, err)
		return nil, false
	}
	return h, true
}

// connectionRow reads the declared connection.
func (a *API) connectionRow(w http.ResponseWriter, r *http.Request, connectionID string) (store.ConnectionRow, bool) {
	row, err := a.st.ConnectionByID(r.Context(), connectionID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "connection not found")
		return row, false
	}
	if err != nil {
		a.internal(w, "read connection", err)
		return row, false
	}
	return row, true
}

// dbError answers a database or session error.
func (a *API) dbError(w http.ResponseWriter, err error) {
	var hk *conn.HostKeyError
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "connection not found")
	case errors.Is(err, dbsession.ErrNotFound):
		writeError(w, http.StatusNotFound, "db session not found")
	case errors.As(err, &hk):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "unknown ssh host key", "fingerprint": hk.Fingerprint})
	case errors.Is(err, conn.ErrNoKey):
		a.internal(w, "database: no MASTER_KEY", err)
	case conn.IsValidation(err):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// grantedDatabases is the union of the databases fn grants on a connection.
func (a *API) grantedDatabases(ctx context.Context, userID, connection string, fn authz.Function) ([]string, error) {
	perms, err := authz.Permissions(ctx, a.st, userID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range perms {
		if p.Connection != connection {
			continue
		}
		has := false
		for _, f := range p.Functions {
			if f == fn {
				has = true
				break
			}
		}
		if !has {
			continue
		}
		for _, d := range p.Databases {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	return out, nil
}

// authDatabase is the database a request acts on: the named one (PostgreSQL's
// other database), the schema where the engine uses schemas as databases, or —
// when the request names none — the connection's own database. That last one is
// the database the session actually opens in, so a grant naming specific
// databases must include it: a blank database never means "the whole connection".
func authDatabase(driver, database, schema string, own ...string) string {
	if database != "" {
		return database
	}
	if (driver == dbc.MySQL || driver == dbc.ClickHouse) && schema != "" {
		return schema
	}
	if len(own) > 0 {
		return own[0]
	}
	return ""
}

func profileInfos(row store.ConnectionRow) []authz.ProfileInfo {
	out := make([]authz.ProfileInfo, 0, len(row.Profiles))
	for _, p := range row.Profiles {
		out = append(out, authz.ProfileInfo{Name: p.Name, ReadOnly: p.ReadOnly})
	}
	return out
}

// rowLimit applies MAX_ROWS (AC6).
func (a *API) rowLimit(want, def int) int {
	if want <= 0 {
		want = def
	}
	if max := a.cfg.MaxRowsOrDefault(); max > 0 && want > max {
		want = max
	}
	return want
}

// readJSONOptional reads a body, tolerating none at all.
func readJSONOptional(w http.ResponseWriter, r *http.Request, v any) bool {
	if r.Body == nil || r.ContentLength == 0 {
		return true
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v)
	if err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func planText(p dbc.Plan, req dbc.EditReq) string {
	parts := make([]string, 0, len(p.Statements))
	for _, st := range p.Statements {
		t := st.Text
		if t == "" {
			t = st.SQL
		}
		parts = append(parts, t+";")
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	return fmt.Sprintf("%d change(s) to %s.%s", len(req.Edits), req.Schema, req.Table)
}

func execFunctions(sts []dbc.Stmt) []authz.Function {
	var out []authz.Function
	seen := map[authz.Function]bool{}
	add := func(f authz.Function) {
		if !seen[f] {
			seen[f] = true
			out = append(out, f)
		}
	}
	for _, st := range sts {
		switch st.Risk {
		case dbc.RiskWrite:
			add(authz.Write)
		case dbc.RiskDDL:
			add(authz.DDL)
		default:
			add(authz.Query)
		}
	}
	return out
}

func strongest(fns []authz.Function) authz.Function {
	rank := map[authz.Function]int{authz.Query: 0, authz.Write: 1, authz.DDL: 2}
	best := authz.Query
	for _, f := range fns {
		if rank[f] > rank[best] {
			best = f
		}
	}
	return best
}

func readStatements(sts []dbc.Stmt) string {
	var b strings.Builder
	for _, st := range sts {
		if st.Risk == dbc.RiskWrite || st.Risk == dbc.RiskDDL {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(";\n")
		}
		b.WriteString(st.SQL)
	}
	return b.String()
}

// API-DB-OPEN: POST /api/db/open
func (a *API) dbOpen(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Browse, "")
	if !ok {
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	granted, err := a.grantedDatabases(r.Context(), s.user.ID, in.Connection, authz.Browse)
	if err != nil {
		a.internal(w, "read permissions", err)
		return
	}
	if row.Driver == dbc.Redis || row.Driver == dbc.Elasticsearch || row.Driver == dbc.S3 {
		res, err := a.connections.OpenProfile(r.Context(), in.Connection, d.Profile)
		if err != nil {
			a.dbError(w, err)
			return
		}
		res.Info.Databases = authz.FilterDatabases(res.Info.Databases, granted)
		writeJSON(w, http.StatusOK, res.Info)
		a.publish(r, s, in.Connection, "", nil)
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, d.ReadOnly)
	if !ok {
		return
	}
	h.Info.Databases = authz.FilterDatabases(h.Info.Databases, granted)
	writeJSON(w, http.StatusOK, h.Info)
	a.publish(r, s, in.Connection, "", nil)
}

// API-DB-END-SESSION: POST /api/db/end-session
func (a *API) dbEndSession(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Session    string `json:"session"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := a.db.EndSession(s.user.ID, in.Connection, in.Session); err != nil {
		if errors.Is(err, dbsession.ErrNotFound) {
			writeError(w, http.StatusNotFound, "db session not found")
		} else {
			a.internal(w, "end db session", err)
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	a.publish(r, s, in.Connection, in.Session, nil)
}

// API-DB-CLOSE: POST /api/db/close
func (a *API) dbClose(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	a.db.CloseConnection(s.user.ID, in.Connection)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	a.publish(r, s, in.Connection, "", nil)
}

// API-DB-OPEN-IDS: POST /api/db/open-ids
func (a *API) dbOpenIDs(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	ids := a.db.OpenIDs(s.user.ID)
	writeJSON(w, http.StatusOK, ids)
	a.publish(r, s, "", "", map[string]any{"open": len(ids)})
}

// API-DB-DATABASES: POST /api/db/databases
func (a *API) dbDatabases(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Browse, "")
	if !ok {
		return
	}
	if row.Driver != dbc.Postgres {
		writeJSON(w, http.StatusOK, []string{})
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, d.ReadOnly)
	if !ok {
		return
	}
	list, err := h.DB.Databases(r.Context())
	if err != nil {
		a.dbError(w, err)
		return
	}
	granted, err := a.grantedDatabases(r.Context(), s.user.ID, in.Connection, authz.Browse)
	if err != nil {
		a.internal(w, "read permissions", err)
		return
	}
	list = authz.FilterDatabases(list, granted)
	writeJSON(w, http.StatusOK, list)
	a.publish(r, s, in.Connection, "", map[string]any{"databases": len(list)})
}

// API-DB-TREE: POST /api/db/tree — kind is table or view; on PostgreSQL, type
// tells a matview, a foreign and a partitioned table apart (a partition isn't listed).
// A connection with showSystem also gets the server's own schemas, last, with system: true.
func (a *API) dbTree(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, in.Database, authz.Browse, "")
	if !ok {
		return
	}
	if row.Driver == dbc.Redis || row.Driver == dbc.Elasticsearch || row.Driver == dbc.S3 {
		writeJSON(w, http.StatusOK, []dbc.Schema{})
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, d.ReadOnly)
	if !ok {
		return
	}
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	readTree := db.Tree
	if row.ShowSystem {
		readTree = db.SystemTree
	}
	tree, err := readTree(r.Context())
	if err != nil {
		a.dbError(w, err)
		return
	}
	if row.Driver == dbc.MySQL || row.Driver == dbc.ClickHouse {
		granted, err := a.grantedDatabases(r.Context(), s.user.ID, in.Connection, authz.Browse)
		if err != nil {
			a.internal(w, "read permissions", err)
			return
		}
		names := make([]string, len(tree))
		for i := range tree {
			names[i] = tree[i].Name
		}
		keep := map[string]bool{}
		for _, n := range authz.FilterDatabases(names, granted) {
			keep[n] = true
		}
		filtered := make([]dbc.Schema, 0, len(tree))
		for _, sch := range tree {
			if keep[sch.Name] {
				filtered = append(filtered, sch)
			}
		}
		tree = filtered
	}
	writeJSON(w, http.StatusOK, tree)
	a.publish(r, s, in.Connection, "", map[string]any{"schemas": len(tree)})
}

// API-DB-TABLE: POST /api/db/table — kind and type are API-DB-TREE's.
func (a *API) dbTable(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
		Schema     string `json:"schema"`
		Name       string `json:"name"`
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	t, err := db.Table(r.Context(), in.Schema, in.Name)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
	a.publish(r, s, in.Connection, "", nil)
}

// API-DB-ROWS: POST /api/db/rows
func (a *API) dbRows(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		dbc.RowsReq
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	in.RowsReq.Limit = a.rowLimit(in.RowsReq.Limit, 200)
	res, err := db.Rows(r.Context(), in.RowsReq)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(int64(len(res.Rows)))
	}
	writeJSON(w, http.StatusOK, resultOf(res))
	a.publish(r, s, in.Connection, "", map[string]any{"rows": len(res.Rows), "truncated": res.More})
}

// API-DB-COUNT: POST /api/db/count
func (a *API) dbCount(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		dbc.RowsReq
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	n, err := db.Count(r.Context(), in.RowsReq)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(n)
	}
	writeJSON(w, http.StatusOK, n)
	a.publish(r, s, in.Connection, "", map[string]any{"rows": n})
}

// API-DB-DISTINCT: POST /api/db/distinct
func (a *API) dbDistinct(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		dbc.RowsReq
		Col string `json:"col"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Col) == "" {
		writeError(w, http.StatusBadRequest, "distinct needs a column")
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	in.RowsReq.Limit = a.rowLimit(in.RowsReq.Limit, 100)
	res, err := db.Distinct(r.Context(), in.RowsReq, in.Col)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(int64(len(res.Rows)))
	}
	writeJSON(w, http.StatusOK, resultOf(res))
	a.publish(r, s, in.Connection, "", map[string]any{"values": len(res.Rows), "truncated": res.More})
}

// API-DB-SEARCH-DATA: POST /api/db/search-data
func (a *API) dbSearchData(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		dbc.SearchReq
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	res, err := db.SearchData(r.Context(), in.SearchReq)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
	a.publish(r, s, in.Connection, "", map[string]any{"hits": len(res.Hits)})
}

// API-DB-OBJECTS: POST /api/db/objects — a schema's functions, procedures,
// triggers, sequences and indexes; of is a trigger's or an index's table. With
// table: that PostgreSQL table's direct partitions instead, each with its bound.
func (a *API) dbObjects(w http.ResponseWriter, r *http.Request, s sessionCtx) {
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if in.Table != "" {
		parts, err := db.Partitions(r.Context(), in.Schema, in.Table)
		if err != nil {
			a.dbError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, parts)
		a.publish(r, s, in.Connection, "", map[string]any{"partitions": len(parts)})
		return
	}
	list, err := db.Objects(r.Context(), in.Schema)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
	a.publish(r, s, in.Connection, "", map[string]any{"objects": len(list)})
}

// API-DB-OBJECT-DDL: POST /api/db/object-ddl
func (a *API) dbObjectDDL(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string           `json:"connection"`
		Database   string           `json:"database"`
		Schema     string           `json:"schema"`
		Object     dbc.SchemaObject `json:"object"`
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	ddl, err := db.ObjectDDL(r.Context(), in.Schema, in.Object)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ddl)
	a.publish(r, s, in.Connection, "", nil)
}

// API-DB-EXEC: POST /api/db/exec
func (a *API) dbExec(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Session    string `json:"session"`
		Database   string `json:"database"`
		SQL        string `json:"sql"`
		Limit      int    `json:"limit"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Session) == "" {
		writeError(w, http.StatusBadRequest, "a query tab needs a session id")
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	dbName := authDatabase(row.Driver, in.Database, "", row.Database)
	perms, err := authz.Permissions(r.Context(), a.st, s.user.ID)
	if err != nil {
		a.internal(w, "read permissions", err)
		return
	}
	profiles := profileInfos(row)
	sts := dbc.Classify(in.SQL, row.Driver)
	if len(sts) == 0 {
		writeError(w, http.StatusBadRequest, "nothing to run")
		return
	}
	fns := execFunctions(sts)
	top := strongest(fns)
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(in.Connection, dbName, string(top), "", in.SQL)
	}
	var decision authz.Decision
	for _, fn := range fns {
		sql := ""
		if fn == authz.Query {
			sql = readStatements(sts)
		}
		d, err := authz.Check(perms, authz.Request{
			Connection: in.Connection, Database: dbName, Function: fn, SQL: sql, Driver: row.Driver,
		}, profiles, authz.Options{})
		if err != nil {
			var denied *authz.Denied
			if errors.As(err, &denied) {
				writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "function": string(denied.Function)})
				return
			}
			a.internal(w, "authorize", err)
			return
		}
		if fn == top {
			decision = d
		}
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetProfile(decision.Profile)
	}
	// ClickHouse holds a read-only profile read only itself (readonly=1 with each
	// statement, US-P2.1.1): what the check can't tell (EXISTS…) runs, and a
	// statement that writes gets the server's own error.
	if decision.ReadOnly && row.Driver != dbc.ClickHouse {
		if err := dbc.ReadOnly(sts); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "function": string(authz.Write)})
			return
		}
	}
	if _, ok := a.openDB(w, r, s, in.Connection, decision.Profile, decision.ReadOnly); !ok {
		return
	}
	h, ok := a.sessionTab(w, s, in.Connection, decision.Profile, in.Session)
	if !ok {
		return
	}
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	schema := ""
	if db.IsMongo() {
		schema = in.Database
	}
	// ClickHouse: system.query_log names the account (log_comment), for History's Mine (US-P2.3.3).
	out, err := db.Exec(dbc.WithLogComment(r.Context(), dbc.LogComment(s.user.ID)), in.Session, schema, in.SQL, a.rowLimit(in.Limit, 1000))
	if err != nil {
		a.dbError(w, err)
		return
	}
	// Spec P5: a table's transform shapes its results before anyone sees them.
	notes := a.applyTransforms(r, row.Driver, in.Connection, in.Database, out)
	res := make([]resultJSON, len(out))
	var rows int64
	for i := range out {
		res[i] = resultOf(out[i])
		res[i].Transform = notes[i]
		rows += int64(len(out[i].Rows))
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(rows)
		if used := transformsUsed(notes); used != "" {
			rec.SetDB(in.Connection, dbName, string(top), decision.Profile, in.SQL+"\n-- transforms: "+used)
		}
	}
	writeJSON(w, http.StatusOK, res)
	a.publish(r, s, in.Connection, in.Session, map[string]any{"statements": len(res), "rows": rows})
}

// API-DB-APPLY: POST /api/db/apply
func (a *API) dbApply(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		dbc.EditReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, in.Database, authz.Write, "")
	if !ok {
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, false)
	if !ok {
		return
	}
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	plan, _ := db.PlanEdits(r.Context(), in.EditReq)
	n, err := db.Apply(r.Context(), in.EditReq)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(in.Connection, in.Database, "write", d.Profile, planText(plan, in.EditReq))
		rec.SetRows(n)
	}
	writeJSON(w, http.StatusOK, n)
	a.publish(r, s, in.Connection, "", map[string]any{"affected": n})
}

// API-DB-PLAN-EDITS: POST /api/db/plan-edits
func (a *API) dbPlanEdits(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		dbc.EditReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, in.Database, authz.Write, "")
	if !ok {
		return
	}
	h, ok := a.openDB(w, r, s, in.Connection, d.Profile, false)
	if !ok {
		return
	}
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	plan, err := db.PlanEdits(r.Context(), in.EditReq)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
	a.publish(r, s, in.Connection, "", map[string]any{"statements": len(plan.Statements)})
}

// API-DB-PREVIEW-DML: POST /api/db/preview-dml
func (a *API) dbPreviewDML(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Session    string `json:"session"`
		Database   string `json:"database"`
		SQL        string `json:"sql"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Session) == "" {
		writeError(w, http.StatusBadRequest, "a query tab needs a session id")
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	d, ok := a.authorize(w, r, s, in.Connection, in.Database, authz.Write, in.SQL)
	if !ok {
		return
	}
	sel, err := dbc.PreviewDML(in.SQL, row.Driver)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, ok := a.openDB(w, r, s, in.Connection, d.Profile, false); !ok {
		return
	}
	h, ok := a.sessionTab(w, s, in.Connection, d.Profile, in.Session)
	if !ok {
		return
	}
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	out, err := db.Exec(r.Context(), in.Session, "", sel, dbc.PreviewLimit)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if len(out) == 0 {
		writeError(w, http.StatusBadRequest, "nothing ran")
		return
	}
	if out[0].Error != "" {
		writeError(w, http.StatusBadRequest, out[0].Error)
		return
	}
	writeJSON(w, http.StatusOK, resultOf(out[0]))
	a.publish(r, s, in.Connection, in.Session, map[string]any{"rows": len(out[0].Rows)})
}

// API-DB-CLASSIFY: POST /api/db/classify
func (a *API) dbClassify(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		SQL        string `json:"sql"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	if _, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Query, ""); !ok {
		return
	}
	writeJSON(w, http.StatusOK, dbc.Classify(in.SQL, row.Driver))
}

// API-DB-HISTORY: POST /api/db/history
func (a *API) dbHistory(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Limit      int    `json:"limit"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 500
	}
	if limit > 2000 {
		limit = 2000
	}
	fetch := limit * 4
	if fetch > 5000 {
		fetch = 5000
	}
	rows, err := a.st.AuditRows(r.Context(), audit.Filter{User: s.user.ID, Connection: in.Connection, Limit: fetch})
	if err != nil {
		a.internal(w, "read audit", err)
		return
	}
	out := make([]map[string]any, 0, limit)
	for _, e := range rows {
		if e.Statement == "" || (e.APIID != "API-DB-EXEC" && e.APIID != "API-DB-APPLY") {
			continue
		}
		source := "editor"
		if e.APIID == "API-DB-APPLY" {
			source = "grid"
		}
		out = append(out, map[string]any{
			"id":       fmt.Sprintf("%d", e.TS.UnixMicro()),
			"conn":     e.Connection,
			"database": e.Database,
			"sql":      e.Statement,
			"at":       e.TS.UnixMilli(),
			"ms":       e.Duration.Milliseconds(),
			"affected": e.Rows,
			"source":   source,
		})
		if len(out) >= limit {
			break
		}
	}
	writeJSON(w, http.StatusOK, out)
	a.publish(r, s, in.Connection, "", map[string]any{"entries": len(out)})
}

// API-DB-COL-RULES: POST /api/db/col-rules
func (a *API) dbColRules(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Rules *[]dbColRule `json:"rules"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	name := "db.colrules." + s.user.ID
	if in.Rules != nil {
		rules, err := normalizeColRules(*in.Rules)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		b, err := json.Marshal(rules)
		if err != nil {
			a.internal(w, "encode column rules", err)
			return
		}
		if err := a.st.SetSetting(r.Context(), name, string(b)); err != nil {
			a.internal(w, "save column rules", err)
			return
		}
		writeJSON(w, http.StatusOK, rules)
		a.publish(r, s, "", "", map[string]any{"rules": len(rules)})
		return
	}
	v, ok, err := a.st.Setting(r.Context(), name)
	if err != nil {
		a.internal(w, "read column rules", err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	var rules []dbColRule
	if err := json.Unmarshal([]byte(v), &rules); err != nil {
		a.internal(w, "decode column rules", err)
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func normalizeColRules(in []dbColRule) ([]dbColRule, error) {
	out := make([]dbColRule, 0, len(in))
	for _, rule := range in {
		rule.Pattern = strings.TrimSpace(rule.Pattern)
		switch {
		case rule.Pattern == "":
			continue
		case rule.Place != "pin" && rule.Place != "first" && rule.Place != "last" && rule.Place != "hide" && rule.Place != "blur":
			return nil, fmt.Errorf("column rule %q: unknown place %q", rule.Pattern, rule.Place)
		}
		out = append(out, rule)
	}
	return out, nil
}

// API-DB-ACTIVITY: POST /api/db/activity
func (a *API) dbActivity(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	list, err := db.Activity(r.Context())
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
	a.publish(r, s, in.Connection, "", map[string]any{"sessions": len(list)})
}

// API-DB-LOCKS: POST /api/db/locks
func (a *API) dbLocks(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	list, err := db.Locks(r.Context())
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
	a.publish(r, s, in.Connection, "", map[string]any{"locks": len(list)})
}

// API-DB-DASHBOARD: POST /api/db/dashboard
func (a *API) dbDashboard(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	stats, err := db.Dashboard(r.Context())
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
	a.publish(r, s, in.Connection, "", nil)
}

// API-DB-TOP-TABLES: POST /api/db/top-tables
func (a *API) dbTopTables(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	list, err := db.TopTables(r.Context(), 10)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
	a.publish(r, s, in.Connection, "", map[string]any{"tables": len(list)})
}

// API-DB-TERMINATE: POST /api/db/terminate
func (a *API) dbTerminate(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Database   string `json:"database"`
		PID        int64  `json:"pid"`
		End        bool   `json:"end"`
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
	db, err := h.DB.At(r.Context(), in.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if err := db.Terminate(r.Context(), in.PID, in.End); err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	a.publish(r, s, in.Connection, "", map[string]any{"pid": in.PID, "end": in.End})
}
