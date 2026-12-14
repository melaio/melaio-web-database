// SPDX-License-Identifier: Apache-2.0

// Export, import, dump, compare, sync, alter and the data operations behind
// them (US-DBS1.4.2). A request names a connection by id and a file by its
// fileId; a path on the server is never taken from the body.
package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/files"
	"github.com/melaio/melaio-web-db/internal/ops"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/ws"
	"github.com/melaio/melaio-web-db/internal/dbc"
)

// opSide is one side of a two-connection operation, named as the desktop
// names it.
type opSide struct {
	Conn     string `json:"conn"`
	Database string `json:"database,omitempty"`
	Schema   string `json:"schema"`
}

func (o opSide) ops() ops.Side {
	return ops.Side{Conn: strings.TrimSpace(o.Conn), Database: o.Database, Schema: o.Schema}
}

// connAuth checks (connection, database, function) and picks the profile; fns
// is tried in order, so a request that one function allows passes.
func (a *API) connAuth(w http.ResponseWriter, r *http.Request, s sessionCtx, connectionID, database, schema string, fns ...authz.Function) (authz.Decision, bool) {
	if strings.TrimSpace(connectionID) == "" {
		writeError(w, http.StatusBadRequest, "this action needs a connection")
		return authz.Decision{}, false
	}
	row, err := a.st.ConnectionByID(r.Context(), connectionID)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "connection not found")
		return authz.Decision{}, false
	}
	if err != nil {
		a.internal(w, "read connection", err)
		return authz.Decision{}, false
	}
	if len(fns) == 0 {
		fns = []authz.Function{authz.Browse}
	}
	database = authDatabase(row.Driver, database, schema, row.Database)
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(connectionID, database, string(fns[0]), "", "")
	}
	perms, err := authz.Permissions(r.Context(), a.st, s.user.ID)
	if err != nil {
		a.internal(w, "read permissions", err)
		return authz.Decision{}, false
	}
	profiles := profileInfos(row)
	var denied *authz.Denied
	for _, fn := range fns {
		d, err := authz.Check(perms, authz.Request{Connection: connectionID, Database: database, Function: fn, Driver: row.Driver}, profiles, authz.Options{})
		if err == nil {
			if rec, ok := audit.From(r.Context()); ok {
				rec.SetProfile(d.Profile)
			}
			return d, true
		}
		if !errors.As(err, &denied) {
			a.internal(w, "authorize", err)
			return authz.Decision{}, false
		}
	}
	fn := fns[len(fns)-1]
	if denied != nil {
		fn = denied.Function
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "function": string(fn)})
	return authz.Decision{}, false
}

func (a *API) sideAuth(w http.ResponseWriter, r *http.Request, s sessionCtx, side ops.Side, fns ...authz.Function) (authz.Decision, bool) {
	return a.connAuth(w, r, s, side.Conn, side.Database, side.Schema, fns...)
}

// hasFunctionAnywhere reports whether some grant of the user carries fn.
func (a *API) hasFunctionAnywhere(ctx context.Context, userID string, fns ...authz.Function) (bool, error) {
	perms, err := authz.Permissions(ctx, a.st, userID)
	if err != nil {
		return false, err
	}
	for _, p := range perms {
		for _, f := range fns {
			for _, got := range p.Functions {
				if got == f {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

// planRefused answers 403 when no grant of the user carries fns; a plan-based
// route checks its function before the plan is looked up.
func (a *API) planRefused(w http.ResponseWriter, r *http.Request, s sessionCtx, fns ...authz.Function) bool {
	ok, err := a.hasFunctionAnywhere(r.Context(), s.user.ID, fns...)
	if err != nil {
		a.internal(w, "read permissions", err)
		return true
	}
	if ok {
		return false
	}
	fn := authz.Browse
	if len(fns) > 0 {
		fn = fns[0]
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "function": string(fn)})
	return true
}

func (a *API) opsError(w http.ResponseWriter, err error) {
	var oe *ops.Error
	if errors.As(err, &oe) {
		status := http.StatusBadRequest
		switch oe.Code {
		case "PLAN_NOT_FOUND", "OPERATION_NOT_FOUND", "RECIPE_NOT_FOUND":
			status = http.StatusNotFound
		case "PLAN_STALE", "PLAN_EXPIRED", "REQUEST_CONFLICT", "RECIPE_STALE":
			status = http.StatusConflict
		}
		writeJSON(w, status, map[string]any{"error": oe.Message, "code": oe.Code})
		return
	}
	a.dbError(w, err)
}

func (a *API) publishEvent(userID, apiID, connection, state string, data map[string]any) {
	if a.events == nil {
		return
	}
	a.events.Publish(userID, ws.Event{Type: "db", APIID: apiID, Connection: connection, State: state, At: time.Now().UnixMilli(), Data: data})
}

func (a *API) tokenFor(want string) string {
	if t := strings.TrimSpace(want); t != "" {
		return t
	}
	return ops.NewID()
}

// progressCounter records the rows a running operation wrote and publishes
// them on /ws at most twice a second.
func (a *API) progressCounter(userID, connection, token, apiID string) func(int64) {
	a.ops.StartProgress(userID, token)
	last := time.Now()
	return func(n int64) {
		a.ops.SetProgress(userID, token, n)
		if time.Since(last) < 500*time.Millisecond {
			return
		}
		last = time.Now()
		a.publishEvent(userID, apiID, connection, "running", map[string]any{"token": token, "rows": n})
	}
}

// openSingle opens the connection through the user's session registry.
func (a *API) openSingle(w http.ResponseWriter, r *http.Request, s sessionCtx, connectionID, database string, d authz.Decision) (*dbc.DB, bool) {
	h, ok := a.openDB(w, r, s, connectionID, d.Profile, d.ReadOnly)
	if !ok {
		return nil, false
	}
	db, err := h.DB.At(r.Context(), database)
	if err != nil {
		a.dbError(w, err)
		return nil, false
	}
	return db, true
}

var errNoSQLOperation = errors.New("this engine has no SQL database for this operation")

// openOpSide opens one side of a long operation outside a request session.
func (a *API) openOpSide(ctx context.Context, side ops.Side, profile string) (*dbc.DB, func() error, error) {
	res, err := a.connections.OpenProfile(ctx, side.Conn, profile)
	if err != nil {
		return nil, nil, err
	}
	if res.DB == nil {
		_ = res.Close()
		return nil, nil, errNoSQLOperation
	}
	db, err := res.DB.At(ctx, side.Database)
	if err != nil {
		_ = res.Close()
		return nil, nil, err
	}
	return db, res.Close, nil
}

func stamp() string { return fmt.Sprintf("%d", time.Now().UnixNano()) }

func exportExt(format string) string {
	switch format {
	case dbc.FormatCSV:
		return ".csv"
	case dbc.FormatJSON:
		return ".json"
	case dbc.FormatJSONL:
		return ".jsonl"
	case dbc.FormatMarkdown:
		return ".md"
	case dbc.FormatInsert:
		return ".sql"
	case dbc.FormatXLSX:
		return ".xlsx"
	}
	return ".out"
}

func fileNote(kind string, f files.File, rows int64) string {
	return fmt.Sprintf("-- %s %s (%d bytes, %d rows)", kind, f.Name, f.Size, rows)
}

// scriptNote is the audit row's statement for API-DB-RUN-SCRIPT: what the file
// is and what it does. The SQL itself never goes in (it may hold values).
func scriptNote(f files.File, res dbc.ScriptRes) string {
	var b strings.Builder
	fmt.Fprintf(&b, "-- script %s (%d bytes", f.Name, f.Size)
	if res.Digest != "" {
		fmt.Fprintf(&b, ", sha256 %s", res.Digest)
	}
	b.WriteString(")")
	if res.Total > 0 {
		fmt.Fprintf(&b, "\n%d statements", res.Total)
		if len(res.Kinds) > 0 {
			parts := make([]string, len(res.Kinds))
			for i, k := range res.Kinds {
				parts[i] = fmt.Sprintf("%s ×%d", k.Kind, k.Count)
			}
			fmt.Fprintf(&b, ": %s", strings.Join(parts, ", "))
		}
	}
	if res.FailedAt > 0 {
		fmt.Fprintf(&b, " — failed at statement %d", res.FailedAt)
	}
	if len(res.Objects) > 0 {
		fmt.Fprintf(&b, "\nobjects: %s", strings.Join(res.Objects, ", "))
	}
	return b.String()
}

func planStatementsText(p dbc.Plan) string {
	parts := make([]string, 0, len(p.Statements))
	for _, st := range p.Statements {
		t := st.Text
		if t == "" {
			t = st.SQL
		}
		parts = append(parts, t+";")
	}
	return strings.Join(parts, "\n")
}

// API-DB-EXPORT: a table's or a query's rows into a result file.
func (a *API) dbExport(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Token      string `json:"token"`
		dbc.ExportReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.connAuth(w, r, s, in.Connection, in.Database, in.Schema, authz.Export)
	if !ok {
		return
	}
	if strings.TrimSpace(in.Format) == "" {
		writeError(w, http.StatusBadRequest, "an export needs a format")
		return
	}
	pending, err := a.files.Result(s.user.ID, "export-"+stamp()+exportExt(in.Format))
	if err != nil {
		a.internal(w, "create export file", err)
		return
	}
	in.Path = pending.Path
	kept := false
	defer func() {
		if !kept {
			a.files.Discard(pending)
		}
	}()
	db, ok := a.openSingle(w, r, s, in.Connection, in.Database, d)
	if !ok {
		return
	}
	token := a.tokenFor(in.Token)
	defer a.ops.DropProgress(s.user.ID, token)
	// Spec P5 (US-P5.3.2): the file holds the rows the table's transform shapes, as on screen.
	shape := a.exportShape(r, in.Connection, in.Database, in.ExportReq)
	in.ExportReq.Shape = nil
	if shape != nil {
		in.ExportReq.Shape = shape
	}
	res, err := db.Export(r.Context(), in.ExportReq, a.progressCounter(s.user.ID, in.Connection, token, "API-DB-EXPORT"))
	if err != nil {
		a.dbError(w, err)
		return
	}
	f, err := a.files.Commit(pending)
	if err != nil {
		a.internal(w, "store export file", err)
		return
	}
	kept = true
	var note *transformNote
	if shape != nil {
		note = &shape.note
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(res.Rows)
		what := fileNote("export", f, res.Rows)
		if used := transformsUsed([]*transformNote{note}); used != "" {
			what += "\n-- transforms: " + used
		}
		rec.SetDB(in.Connection, in.Database, string(authz.Export), d.Profile, what)
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": res.Rows, "ms": res.Ms, "cut": res.Cut, "token": token, "fileId": f.ID, "file": f, "transform": note})
	a.publishEvent(s.user.ID, "API-DB-EXPORT", in.Connection, "ok", map[string]any{"rows": res.Rows, "fileId": f.ID})
}

// API-DB-EXPORT-PROGRESS: rows an export wrote under a token.
func (a *API) dbExportProgress(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Token string `json:"token"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": in.Token, "rows": a.ops.Progress(s.user.ID, in.Token)})
}

// API-DB-IMPORT-PREVIEW: the columns, sample and types of an uploaded file.
func (a *API) dbImportPreview(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		FileID     string `json:"fileId"`
		dbc.ImportOpts
	}
	if !readJSON(w, r, &in) {
		return
	}
	if _, ok := a.connAuth(w, r, s, in.Connection, "", "", authz.Import); !ok {
		return
	}
	path, f, err := a.files.Path(s.user.ID, in.FileID)
	if errors.Is(err, files.ErrNotFound) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		a.internal(w, "read file", err)
		return
	}
	in.Path = path
	prev, err := dbc.Preview(r.Context(), in.ImportOpts)
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(prev.Rows)
		rec.SetDB(in.Connection, "", string(authz.Import), "", fileNote("import preview", f, prev.Rows))
	}
	writeJSON(w, http.StatusOK, prev)
}

// API-DB-IMPORT: an uploaded and previewed file into a table.
func (a *API) dbImport(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		FileID     string `json:"fileId"`
		Token      string `json:"token"`
		dbc.ImportReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.connAuth(w, r, s, in.Connection, in.Database, in.Schema, authz.Import)
	if !ok {
		return
	}
	path, f, err := a.files.Path(s.user.ID, in.FileID)
	if errors.Is(err, files.ErrNotFound) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		a.internal(w, "read file", err)
		return
	}
	in.Path = path
	db, ok := a.openSingle(w, r, s, in.Connection, in.Database, d)
	if !ok {
		return
	}
	token := a.tokenFor(in.Token)
	defer a.ops.DropProgress(s.user.ID, token)
	res, err := db.Import(r.Context(), in.ImportReq, a.progressCounter(s.user.ID, in.Connection, token, "API-DB-IMPORT"))
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(res.Rows)
		rec.SetDB(in.Connection, in.Database, string(authz.Import), d.Profile, fileNote("import", f, res.Rows))
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": res.Rows, "batches": res.Batches, "ms": res.Ms, "created": res.Created, "token": token})
	a.publishEvent(s.user.ID, "API-DB-IMPORT", in.Connection, "ok", map[string]any{"rows": res.Rows})
}

// API-DB-IMPORT-PROGRESS: rows an import sent under a token.
func (a *API) dbImportProgress(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Token string `json:"token"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": in.Token, "rows": a.ops.Progress(s.user.ID, in.Token)})
}

// API-DB-DUMP: a schema into a .sql (or .sql.gz) result file.
func (a *API) dbDump(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Token      string `json:"token"`
		Gzip       bool   `json:"gzip"`
		dbc.DumpReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.connAuth(w, r, s, in.Connection, in.Database, in.Schema, authz.Dump)
	if !ok {
		return
	}
	name := "dump-" + stamp() + ".sql"
	if in.Gzip || strings.HasSuffix(strings.ToLower(in.Path), ".gz") {
		name += ".gz"
	}
	pending, err := a.files.Result(s.user.ID, name)
	if err != nil {
		a.internal(w, "create dump file", err)
		return
	}
	in.Path = pending.Path
	kept := false
	defer func() {
		if !kept {
			a.files.Discard(pending)
		}
	}()
	db, ok := a.openSingle(w, r, s, in.Connection, in.Database, d)
	if !ok {
		return
	}
	token := a.tokenFor(in.Token)
	defer a.ops.DropProgress(s.user.ID, token)
	res, err := db.Dump(r.Context(), in.DumpReq, a.progressCounter(s.user.ID, in.Connection, token, "API-DB-DUMP"))
	if err != nil {
		a.dbError(w, err)
		return
	}
	f, err := a.files.Commit(pending)
	if err != nil {
		a.internal(w, "store dump file", err)
		return
	}
	kept = true
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(res.Rows)
		rec.SetDB(in.Connection, in.Database, string(authz.Dump), d.Profile, fileNote("dump", f, res.Rows))
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": res.Tables, "rows": res.Rows, "ms": res.Ms, "native": res.Native, "warnings": res.Warnings, "token": token, "fileId": f.ID, "file": f})
	a.publishEvent(s.user.ID, "API-DB-DUMP", in.Connection, "ok", map[string]any{"rows": res.Rows, "fileId": f.ID})
}

// API-DB-RUN-SCRIPT: an uploaded .sql / .sql.gz file on a connection.
func (a *API) dbRunScript(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		FileID     string `json:"fileId"`
		Token      string `json:"token"`
		dbc.ScriptReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.connAuth(w, r, s, in.Connection, in.Database, in.Schema, authz.DDL)
	if !ok {
		return
	}
	path, f, err := a.files.Path(s.user.ID, in.FileID)
	if errors.Is(err, files.ErrNotFound) {
		writeError(w, http.StatusNotFound, "file not found")
		return
	}
	if err != nil {
		a.internal(w, "read file", err)
		return
	}
	in.Path = path
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(in.Connection, in.Database, string(authz.DDL), d.Profile, fileNote("script", f, 0))
	}
	db, ok := a.openSingle(w, r, s, in.Connection, in.Database, d)
	if !ok {
		return
	}
	token := a.tokenFor(in.Token)
	defer a.ops.DropProgress(s.user.ID, token)
	res, err := db.RunScript(r.Context(), in.ScriptReq, a.progressCounter(s.user.ID, in.Connection, token, "API-DB-RUN-SCRIPT"))
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(0)
		rec.SetDB(in.Connection, in.Database, string(authz.DDL), d.Profile, scriptNote(f, res))
	}
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"statements": res.Statements, "ms": res.Ms, "atomic": res.Atomic, "token": token})
	a.publishEvent(s.user.ID, "API-DB-RUN-SCRIPT", in.Connection, "ok", map[string]any{"statements": res.Statements})
}

// API-DB-COMPARE: two tables' rows matched by a key (AC4 checks both sides).
func (a *API) dbCompare(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Src      opSide   `json:"src"`
		Dst      opSide   `json:"dst"`
		SrcTable string   `json:"srcTable"`
		DstTable string   `json:"dstTable"`
		Key      []string `json:"key,omitempty"`
		Limit    int      `json:"limit,omitempty"`
		Sample   int      `json:"sample,omitempty"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	srcD, ok := a.sideAuth(w, r, s, in.Src.ops(), authz.Compare)
	if !ok {
		return
	}
	dstD, ok := a.sideAuth(w, r, s, in.Dst.ops(), authz.Write, authz.DDL)
	if !ok {
		return
	}
	if in.Src.ops() == in.Dst.ops() && strings.TrimSpace(in.SrcTable) == strings.TrimSpace(in.DstTable) {
		writeError(w, http.StatusBadRequest, "that's the same table on both sides")
		return
	}
	srcDB, closeSrc, err := a.openOpSide(r.Context(), in.Src.ops(), srcD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeSrc()
	dstDB, closeDst, err := a.openOpSide(r.Context(), in.Dst.ops(), dstD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDst()
	res, err := dbc.Compare(r.Context(), srcDB, dstDB, dbc.CompareReq{SrcSchema: in.Src.Schema, SrcTable: in.SrcTable, DstSchema: in.Dst.Schema, DstTable: in.DstTable, Key: in.Key, Limit: in.Limit, Sample: in.Sample})
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
	a.publishEvent(s.user.ID, "API-DB-COMPARE", in.Src.Conn, "ok", map[string]any{"same": res.Same, "added": res.AddedN, "removed": res.RemovedN, "modified": res.ModifiedN})
}

// API-DB-DIFF-SCHEMA: two schemas' tables compared.
func (a *API) dbDiffSchema(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Src opSide `json:"src"`
		Dst opSide `json:"dst"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	srcD, ok := a.sideAuth(w, r, s, in.Src.ops(), authz.Compare)
	if !ok {
		return
	}
	dstD, ok := a.sideAuth(w, r, s, in.Dst.ops(), authz.Compare)
	if !ok {
		return
	}
	srcDB, closeSrc, err := a.openOpSide(r.Context(), in.Src.ops(), srcD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeSrc()
	dstDB, closeDst, err := a.openOpSide(r.Context(), in.Dst.ops(), dstD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDst()
	srcTables, err := srcDB.SchemaTables(r.Context(), in.Src.Schema)
	if err != nil {
		a.dbError(w, err)
		return
	}
	dstTables, err := dstDB.SchemaTables(r.Context(), in.Dst.Schema)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dbc.DiffSchemas(srcTables, dstTables))
}

// API-DB-PLAN-ALTER: what saving the structure editor's draft would run.
func (a *API) dbPlanAlter(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	a.alter(w, r, s, false)
}

// API-DB-ALTER: the draft, run.
func (a *API) dbAlter(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	a.alter(w, r, s, true)
}

func (a *API) alter(w http.ResponseWriter, r *http.Request, s sessionCtx, run bool) {
	var in struct {
		Connection string `json:"connection"`
		dbc.TableDraft
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.connAuth(w, r, s, in.Connection, in.Database, in.Schema, authz.DDL)
	if !ok {
		return
	}
	db, ok := a.openSingle(w, r, s, in.Connection, in.Database, d)
	if !ok {
		return
	}
	var (
		plan dbc.Plan
		err  error
	)
	if run {
		plan, err = db.RunAlter(r.Context(), in.TableDraft)
	} else {
		plan, err = db.PlanAlter(r.Context(), in.TableDraft)
	}
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(in.Connection, in.Database, string(authz.DDL), d.Profile, planStatementsText(plan))
	}
	apiID := "API-DB-PLAN-ALTER"
	if run {
		apiID = "API-DB-ALTER"
	}
	writeJSON(w, http.StatusOK, plan)
	a.publishEvent(s.user.ID, apiID, in.Connection, "ok", map[string]any{"statements": len(plan.Statements)})
}

// API-DB-PLAN-SYNC: what syncing the picked tables would run.
func (a *API) dbPlanSync(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	a.syncSchemas(w, r, s, false)
}

// API-DB-SYNC: the sync, run (AC4 checks both sides).
func (a *API) dbSync(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	a.syncSchemas(w, r, s, true)
}

func (a *API) syncSchemas(w http.ResponseWriter, r *http.Request, s sessionCtx, run bool) {
	var in struct {
		Src    opSide   `json:"src"`
		Dst    opSide   `json:"dst"`
		Tables []string `json:"tables,omitempty"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	srcD, ok := a.sideAuth(w, r, s, in.Src.ops(), authz.Export, authz.Compare)
	if !ok {
		return
	}
	dstD, ok := a.sideAuth(w, r, s, in.Dst.ops(), authz.DDL)
	if !ok {
		return
	}
	if in.Src.ops() == in.Dst.ops() {
		writeError(w, http.StatusBadRequest, "the source and the target are the same schema")
		return
	}
	srcDB, closeSrc, err := a.openOpSide(r.Context(), in.Src.ops(), srcD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeSrc()
	dstDB, closeDst, err := a.openOpSide(r.Context(), in.Dst.ops(), dstD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDst()
	if srcDB.Driver() != dstDB.Driver() {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("comparing %s with %s needs their types mapped — pick two of the same engine", srcDB.Driver(), dstDB.Driver()))
		return
	}
	srcTables, err := srcDB.SchemaTables(r.Context(), in.Src.Schema)
	if err != nil {
		a.dbError(w, err)
		return
	}
	var plan dbc.Plan
	if run {
		plan, err = dstDB.RunSync(r.Context(), srcTables, in.Src.Schema, in.Dst.Schema, in.Tables)
	} else {
		plan, err = dstDB.PlanSync(r.Context(), srcTables, in.Src.Schema, in.Dst.Schema, in.Tables)
	}
	if err != nil {
		a.dbError(w, err)
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(in.Dst.Conn, in.Dst.Database, string(authz.DDL), dstD.Profile, planStatementsText(plan))
	}
	apiID := "API-DB-PLAN-SYNC"
	if run {
		apiID = "API-DB-SYNC"
	}
	writeJSON(w, http.StatusOK, plan)
	a.publishEvent(s.user.ID, apiID, in.Dst.Conn, "ok", map[string]any{"statements": len(plan.Statements)})
}

// API-DB-TRANSFER: tables copied between schemas (AC4 checks both sides).
func (a *API) dbTransfer(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Src       opSide            `json:"src"`
		Dst       opSide            `json:"dst"`
		Tables    []string          `json:"tables,omitempty"`
		Structure bool              `json:"structure"`
		Data      bool              `json:"data"`
		Mode      string            `json:"mode,omitempty"`
		Filters   map[string]string `json:"filters,omitempty"`
		Token     string            `json:"token"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if _, ok := a.sideAuth(w, r, s, in.Src.ops(), authz.DataOps); !ok {
		return
	}
	srcD, ok := a.sideAuth(w, r, s, in.Src.ops(), authz.Export, authz.Compare)
	if !ok {
		return
	}
	dstD, ok := a.sideAuth(w, r, s, in.Dst.ops(), authz.Write, authz.DDL)
	if !ok {
		return
	}
	if in.Src.ops() == in.Dst.ops() {
		writeError(w, http.StatusBadRequest, "the source and the target are the same schema")
		return
	}
	srcDB, closeSrc, err := a.openOpSide(r.Context(), in.Src.ops(), srcD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeSrc()
	dstDB, closeDst, err := a.openOpSide(r.Context(), in.Dst.ops(), dstD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDst()
	token := a.tokenFor(in.Token)
	defer a.ops.DropProgress(s.user.ID, token)
	n := int64(0)
	res, err := dbc.Transfer(r.Context(), srcDB, dstDB, dbc.TransferReq{SrcSchema: in.Src.Schema, DstSchema: in.Dst.Schema, Tables: in.Tables, Structure: in.Structure, Data: in.Data, Mode: in.Mode, Filters: in.Filters}, func(rows int64) {
		n = rows
		a.ops.SetProgress(s.user.ID, token, rows)
		a.publishEvent(s.user.ID, "API-DB-TRANSFER", in.Dst.Conn, "running", map[string]any{"token": token, "rows": rows})
	})
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetRows(n)
		rec.SetDB(in.Dst.Conn, in.Dst.Database, string(authz.DataOps), dstD.Profile, fmt.Sprintf("-- copied %d rows of %d tables from %s", res.Rows, res.Tables, in.Src.Schema))
	}
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": res.Tables, "rows": res.Rows, "ms": res.Ms, "ran": res.Ran, "warnings": res.Warnings, "token": token})
}

// API-DB-ANALYZE-TRANSFER: bind a reviewed transfer plan.
func (a *API) dbAnalyzeTransfer(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Src            opSide                      `json:"src"`
		Dst            opSide                      `json:"dst"`
		Tables         []dbc.DataTransferTablePair `json:"tables"`
		Options        dbc.DataTransferOptions     `json:"options"`
		RecipeID       string                      `json:"recipeId,omitempty"`
		RecipeRevision int64                       `json:"recipeRevision,omitempty"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	src, dst := in.Src.ops(), in.Dst.ops()
	recipeID, recipeRevision := "", int64(0)
	if id := strings.TrimSpace(in.RecipeID); id != "" {
		rec, err := a.ops.Recipe(r.Context(), s.user.ID, id)
		if err != nil {
			a.opsError(w, err)
			return
		}
		if rec.Kind != ops.RecipeTransfer {
			a.opsError(w, ops.Errorf("RECIPE_KIND_INVALID", "recipe %s is a %s recipe, not a transfer one", rec.ID, rec.Kind))
			return
		}
		if in.RecipeRevision != 0 && rec.Revision != in.RecipeRevision {
			a.opsError(w, ops.Errorf("RECIPE_STALE", "the recipe changed since it was opened (revision %d, now %d); reload it and analyze again", in.RecipeRevision, rec.Revision))
			return
		}
		src = rec.Src
		dst = rec.Dst
		recipeID, recipeRevision = rec.ID, rec.Revision
	}
	if _, ok := a.sideAuth(w, r, s, src, authz.DataOps); !ok {
		return
	}
	srcD, ok := a.sideAuth(w, r, s, src, authz.Export, authz.Compare)
	if !ok {
		return
	}
	dstD, ok := a.sideAuth(w, r, s, dst, authz.Write, authz.DDL)
	if !ok {
		return
	}
	if src == dst {
		writeError(w, http.StatusBadRequest, "the source and the target are the same schema")
		return
	}
	if len(in.Tables) == 0 {
		writeError(w, http.StatusBadRequest, "pick at least one table to transfer")
		return
	}
	srcDB, closeSrc, err := a.openOpSide(r.Context(), src, srcD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeSrc()
	dstDB, closeDst, err := a.openOpSide(r.Context(), dst, dstD.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDst()
	metadata, err := dbc.InspectDataTransfer(r.Context(), srcDB, dstDB, dbc.DataTransferMetadataReq{SrcSchema: src.Schema, DstSchema: dst.Schema, Tables: in.Tables})
	if err != nil {
		a.dbError(w, err)
		return
	}
	plan, assessment, err := dbc.BindDataTransferPlan(metadata, in.Options)
	if err != nil {
		if dbc.DataTransferBlocked(assessment) {
			writeJSON(w, http.StatusOK, map[string]any{"assessment": assessment})
			return
		}
		a.dbError(w, err)
		return
	}
	p := a.ops.PutPlan(s.user.ID, ops.Plan{Kind: ops.PlanTransfer, Src: src, Dst: dst, Transfer: plan, RecipeID: recipeID, RecipeRevision: recipeRevision})
	writeJSON(w, http.StatusOK, map[string]any{"planId": p.ID, "expiresAt": p.ExpiresAt, "digest": p.Digest, "plan": plan, "assessment": assessment})
}

// API-DB-ANALYZE-SEED: bind a reviewed seed plan.
func (a *API) dbAnalyzeSeed(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Side           opSide              `json:"side"`
		Tables         []string            `json:"tables"`
		Recipe         dbc.DataSeedRequest `json:"recipe"`
		RecipeID       string              `json:"recipeId,omitempty"`
		RecipeRevision int64               `json:"recipeRevision,omitempty"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	side := in.Side.ops()
	recipeID, recipeRevision := "", int64(0)
	if id := strings.TrimSpace(in.RecipeID); id != "" {
		rec, err := a.ops.Recipe(r.Context(), s.user.ID, id)
		if err != nil {
			a.opsError(w, err)
			return
		}
		if rec.Kind != ops.RecipeSeed {
			a.opsError(w, ops.Errorf("RECIPE_KIND_INVALID", "recipe %s is a %s recipe, not a seed one", rec.ID, rec.Kind))
			return
		}
		if in.RecipeRevision != 0 && rec.Revision != in.RecipeRevision {
			a.opsError(w, ops.Errorf("RECIPE_STALE", "the recipe changed since it was opened (revision %d, now %d); reload it and analyze again", in.RecipeRevision, rec.Revision))
			return
		}
		side = rec.Dst
		recipeID, recipeRevision = rec.ID, rec.Revision
	}
	d, ok := a.sideAuth(w, r, s, side, authz.DataOps)
	if !ok {
		return
	}
	if len(in.Tables) == 0 {
		writeError(w, http.StatusBadRequest, "pick at least one table to seed")
		return
	}
	db, closeDB, err := a.openOpSide(r.Context(), side, d.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDB()
	metadata, err := dbc.InspectDataSeed(r.Context(), db, side.Schema, in.Tables)
	if err != nil {
		a.dbError(w, err)
		return
	}
	plan, assessment, err := dbc.BindDataSeedPlan(metadata, in.Recipe)
	if err != nil {
		if dbc.DataSeedBlocked(assessment) {
			writeJSON(w, http.StatusOK, map[string]any{"assessment": assessment})
			return
		}
		a.dbError(w, err)
		return
	}
	p := a.ops.PutPlan(s.user.ID, ops.Plan{Kind: ops.PlanSeed, Src: side, Dst: side, Seed: plan, RecipeID: recipeID, RecipeRevision: recipeRevision})
	writeJSON(w, http.StatusOK, map[string]any{"planId": p.ID, "expiresAt": p.ExpiresAt, "digest": p.Digest, "plan": plan, "assessment": assessment})
}

// API-DB-PREVIEW-SEED: the first generated rows of a reviewed seed plan.
func (a *API) dbPreviewSeed(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		PlanID string `json:"planId"`
		Digest string `json:"digest"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := a.ops.PlanFor(s.user.ID, ops.PlanSeed, in.PlanID, in.Digest)
	if err != nil {
		if a.planRefused(w, r, s, authz.DataOps) {
			return
		}
		a.opsError(w, err)
		return
	}
	if _, ok := a.sideAuth(w, r, s, p.Src, authz.DataOps); !ok {
		return
	}
	prev, err := dbc.PreviewDataSeed(p.Seed)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prev)
}

// API-DB-EXPORT-SEED: one table's generated rows into a result file.
func (a *API) dbExportSeed(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		PlanID string `json:"planId"`
		Digest string `json:"digest"`
		Table  string `json:"table"`
		Format string `json:"format"`
		Token  string `json:"token"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if a.planRefused(w, r, s, authz.Export) {
		return
	}
	p, err := a.ops.PlanFor(s.user.ID, ops.PlanSeed, in.PlanID, in.Digest)
	if err != nil {
		a.opsError(w, err)
		return
	}
	if _, ok := a.sideAuth(w, r, s, p.Src, authz.Export); !ok {
		return
	}
	pending, err := a.files.Result(s.user.ID, "seed-"+stamp()+exportExt(in.Format))
	if err != nil {
		a.internal(w, "create seed file", err)
		return
	}
	kept := false
	defer func() {
		if !kept {
			a.files.Discard(pending)
		}
	}()
	token := a.tokenFor(in.Token)
	defer a.ops.DropProgress(s.user.ID, token)
	res, err := dbc.ExportDataSeed(r.Context(), p.Seed, dbc.DataSeedExportReq{Table: in.Table, Format: in.Format, Path: pending.Path}, a.progressCounter(s.user.ID, p.Src.Conn, token, "API-DB-EXPORT-SEED"))
	if err != nil {
		a.dbError(w, err)
		return
	}
	f, err := a.files.Commit(pending)
	if err != nil {
		a.internal(w, "store seed file", err)
		return
	}
	kept = true
	writeJSON(w, http.StatusOK, map[string]any{"rows": res.Rows, "ms": res.Ms, "token": token, "fileId": f.ID, "file": f})
}

// API-DB-ANALYZE-SUBSET: bind a reviewed subset plan.
func (a *API) dbAnalyzeSubset(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Side   opSide                `json:"side"`
		Tables []string              `json:"tables"`
		Recipe dbc.DataSubsetRequest `json:"recipe"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	side := in.Side.ops()
	d, ok := a.sideAuth(w, r, s, side, authz.DataOps)
	if !ok {
		return
	}
	tables := subsetTables(in.Recipe)
	if len(tables) == 0 {
		writeError(w, http.StatusBadRequest, "pick at least one table to inspect")
		return
	}
	db, closeDB, err := a.openOpSide(r.Context(), side, d.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDB()
	metadata, err := dbc.InspectDataSubset(r.Context(), db, side.Schema, tables)
	if err != nil {
		a.dbError(w, err)
		return
	}
	plan, assessment, err := dbc.BindDataSubsetPlan(metadata, in.Recipe)
	if err != nil {
		if dbc.DataSubsetBlocked(assessment) {
			writeJSON(w, http.StatusOK, map[string]any{"assessment": assessment})
			return
		}
		a.dbError(w, err)
		return
	}
	p := a.ops.PutPlan(s.user.ID, ops.Plan{Kind: ops.PlanSubset, Src: side, Dst: side, Subset: plan})
	writeJSON(w, http.StatusOK, map[string]any{"planId": p.ID, "expiresAt": p.ExpiresAt, "digest": p.Digest, "plan": plan, "assessment": assessment})
}

// API-DB-PREVIEW-SUBSET: a reviewed subset plan's closure.
func (a *API) dbPreviewSubset(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		PlanID       string `json:"planId"`
		Digest       string `json:"digest"`
		RowsPerTable int    `json:"rowsPerTable,omitempty"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := a.ops.PlanFor(s.user.ID, ops.PlanSubset, in.PlanID, in.Digest)
	if err != nil {
		if a.planRefused(w, r, s, authz.DataOps) {
			return
		}
		a.opsError(w, err)
		return
	}
	d, ok := a.sideAuth(w, r, s, p.Src, authz.DataOps)
	if !ok {
		return
	}
	db, closeDB, err := a.openOpSide(r.Context(), p.Src, d.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDB()
	prev, err := dbc.PreviewDataSubset(r.Context(), db, p.Subset, dbc.DataSubsetPreviewOptions{RowsPerTable: in.RowsPerTable})
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prev)
}

// API-DB-ANALYZE-MASK: bind a reviewed masking plan.
func (a *API) dbAnalyzeMask(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Side   opSide              `json:"side"`
		Tables []string            `json:"tables,omitempty"`
		Recipe dbc.DataMaskRequest `json:"recipe"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	side := in.Side.ops()
	d, ok := a.sideAuth(w, r, s, side, authz.DataOps)
	if !ok {
		return
	}
	if len(in.Recipe.Rules) == 0 {
		writeError(w, http.StatusBadRequest, "add at least one masking rule")
		return
	}
	tables := maskTables(in.Tables, in.Recipe.Rules)
	if len(tables) == 0 {
		writeError(w, http.StatusBadRequest, "pick at least one table to mask")
		return
	}
	db, closeDB, err := a.openOpSide(r.Context(), side, d.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDB()
	metadata, err := dbc.InspectDataSubset(r.Context(), db, side.Schema, tables)
	if err != nil {
		a.dbError(w, err)
		return
	}
	plan, assessment, err := dbc.BindDataMaskPlan(metadata, in.Recipe)
	if err != nil {
		if dbc.DataMaskBlocked(assessment) {
			writeJSON(w, http.StatusOK, map[string]any{"assessment": assessment})
			return
		}
		a.dbError(w, err)
		return
	}
	p := a.ops.PutPlan(s.user.ID, ops.Plan{Kind: ops.PlanMask, Src: side, Dst: side, Mask: plan})
	writeJSON(w, http.StatusOK, map[string]any{"planId": p.ID, "expiresAt": p.ExpiresAt, "digest": p.Digest, "plan": plan, "assessment": assessment})
}

// API-DB-PREVIEW-MASK: a reviewed masking plan's masked sample.
func (a *API) dbPreviewMask(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		PlanID       string `json:"planId"`
		Digest       string `json:"digest"`
		RowsPerTable int    `json:"rowsPerTable,omitempty"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := a.ops.PlanFor(s.user.ID, ops.PlanMask, in.PlanID, in.Digest)
	if err != nil {
		if a.planRefused(w, r, s, authz.DataOps) {
			return
		}
		a.opsError(w, err)
		return
	}
	d, ok := a.sideAuth(w, r, s, p.Src, authz.DataOps)
	if !ok {
		return
	}
	key, err := a.ops.MaskKey(r.Context(), s.user.ID, p.Mask.Request.KeyRef)
	if err != nil {
		a.opsError(w, err)
		return
	}
	db, closeDB, err := a.openOpSide(r.Context(), p.Src, d.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDB()
	prev, err := dbc.PreviewDataMask(r.Context(), db, p.Mask, dbc.DataMaskPreviewOptions{RowsPerTable: in.RowsPerTable}, key)
	if err != nil {
		a.dbError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, prev)
}

// API-DB-GENERATE-MASK-KEY: a new masking key; only its reference comes back.
func (a *API) dbGenerateMaskKey(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Name string `json:"name,omitempty"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	if a.planRefused(w, r, s, authz.DataOps) {
		return
	}
	ref, err := a.ops.NewMaskKey(r.Context(), s.user.ID)
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ref": ref})
}

// API-DB-EXPORT-MASK: one table of a masking plan into a result file.
func (a *API) dbExportMask(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		PlanID string `json:"planId"`
		Digest string `json:"digest"`
		Table  string `json:"table,omitempty"`
		Format string `json:"format"`
		Token  string `json:"token"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if a.planRefused(w, r, s, authz.Export) {
		return
	}
	p, err := a.ops.PlanFor(s.user.ID, ops.PlanMask, in.PlanID, in.Digest)
	if err != nil {
		a.opsError(w, err)
		return
	}
	d, ok := a.sideAuth(w, r, s, p.Src, authz.Export)
	if !ok {
		return
	}
	key, err := a.ops.MaskKey(r.Context(), s.user.ID, p.Mask.Request.KeyRef)
	if err != nil {
		a.opsError(w, err)
		return
	}
	pending, err := a.files.Result(s.user.ID, "masked-"+stamp()+exportExt(in.Format))
	if err != nil {
		a.internal(w, "create masked file", err)
		return
	}
	kept := false
	defer func() {
		if !kept {
			a.files.Discard(pending)
		}
	}()
	db, closeDB, err := a.openOpSide(r.Context(), p.Src, d.Profile)
	if err != nil {
		a.dbError(w, err)
		return
	}
	defer closeDB()
	token := a.tokenFor(in.Token)
	defer a.ops.DropProgress(s.user.ID, token)
	res, err := dbc.ExportDataMask(r.Context(), db, p.Mask, dbc.DataMaskExportReq{Table: in.Table, Format: in.Format, Path: pending.Path}, key, a.progressCounter(s.user.ID, p.Src.Conn, token, "API-DB-EXPORT-MASK"))
	if err != nil {
		a.dbError(w, err)
		return
	}
	f, err := a.files.Commit(pending)
	if err != nil {
		a.internal(w, "store masked file", err)
		return
	}
	kept = true
	writeJSON(w, http.StatusOK, map[string]any{"rows": res.Rows, "ms": res.Ms, "table": res.Table, "masked": res.Masked, "unmasked": res.Unmasked, "digest": res.Digest, "issues": res.Issues, "token": token, "fileId": f.ID, "file": f})
}

// API-DB-START-OPERATION: start a reviewed transfer plan.
func (a *API) dbStartOperation(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		PlanID    string `json:"planId"`
		Digest    string `json:"digest"`
		RequestID string `json:"requestId"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := a.ops.PlanFor(s.user.ID, ops.PlanTransfer, in.PlanID, in.Digest)
	if err != nil {
		if a.planRefused(w, r, s, authz.DataOps) {
			return
		}
		a.opsError(w, err)
		return
	}
	if _, ok := a.sideAuth(w, r, s, p.Src, authz.DataOps); !ok {
		return
	}
	srcD, ok := a.sideAuth(w, r, s, p.Src, authz.Export, authz.Compare)
	if !ok {
		return
	}
	dstD, ok := a.sideAuth(w, r, s, p.Dst, authz.Write, authz.DDL)
	if !ok {
		return
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = ops.NewID()
	}
	plan := p.Transfer
	run := ops.Run{
		UserID: s.user.ID, RequestID: requestID, Kind: "transfer", PlanID: p.ID, Digest: p.Digest,
		Plan: &plan, Src: p.Src, Dst: p.Dst, RecipeID: p.RecipeID, RecipeRevision: p.RecipeRevision,
		State: ops.StateQueued, WriteOutcome: ops.WriteNone, CreatedAt: time.Now().UnixMilli(),
		Tables: []ops.TableProgress{}, Issues: []ops.Issue{},
	}
	h, started, err := a.ops.StartRun(run)
	if err != nil {
		a.opsError(w, err)
		return
	}
	if started {
		go a.runTransferOp(s.user.ID, h, p.Src, p.Dst, srcD.Profile, dstD.Profile, plan)
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(p.Dst.Conn, p.Dst.Database, string(authz.DataOps), dstD.Profile, "-- start transfer")
	}
	writeJSON(w, http.StatusOK, h.Snapshot())
}

// API-DB-START-SEED-OPERATION: start a reviewed seed plan.
func (a *API) dbStartSeedOperation(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		PlanID    string `json:"planId"`
		Digest    string `json:"digest"`
		RequestID string `json:"requestId"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := a.ops.PlanFor(s.user.ID, ops.PlanSeed, in.PlanID, in.Digest)
	if err != nil {
		if a.planRefused(w, r, s, authz.DataOps) {
			return
		}
		a.opsError(w, err)
		return
	}
	d, ok := a.sideAuth(w, r, s, p.Src, authz.DataOps)
	if !ok {
		return
	}
	requestID := strings.TrimSpace(in.RequestID)
	if requestID == "" {
		requestID = ops.NewID()
	}
	plan := p.Seed
	run := ops.Run{
		UserID: s.user.ID, RequestID: requestID, Kind: "seed", PlanID: p.ID, Digest: p.Digest,
		SeedPlan: &plan, Src: p.Src, Dst: p.Src, RecipeID: p.RecipeID, RecipeRevision: p.RecipeRevision,
		State: ops.StateQueued, WriteOutcome: ops.WriteNone, CreatedAt: time.Now().UnixMilli(),
		Tables: []ops.TableProgress{}, Issues: []ops.Issue{},
	}
	h, started, err := a.ops.StartRun(run)
	if err != nil {
		a.opsError(w, err)
		return
	}
	if started {
		go a.runSeedOp(s.user.ID, h, p.Src, d.Profile, plan)
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(p.Src.Conn, p.Src.Database, string(authz.DataOps), d.Profile, "-- start seed")
	}
	writeJSON(w, http.StatusOK, h.Snapshot())
}

// API-DB-OPERATION: one run's state (AC5: its starter or an admin).
func (a *API) dbOperation(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		ID          string `json:"id"`
		OperationID string `json:"operationId"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = strings.TrimSpace(in.OperationID)
	}
	run, err := a.ops.LookupRun(s.user.ID, id, s.user.IsAdmin)
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// API-DB-CANCEL-OPERATION: ask a run to stop (AC5).
func (a *API) dbCancelOperation(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		ID          string `json:"id"`
		OperationID string `json:"operationId"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = strings.TrimSpace(in.OperationID)
	}
	run, err := a.ops.CancelRun(s.user.ID, id, s.user.IsAdmin)
	if err != nil {
		a.opsError(w, err)
		return
	}
	a.publishRun(s.user.ID, run)
	writeJSON(w, http.StatusOK, run)
}

// API-DB-OPERATION-RUNS: the newest runs, the newest first.
func (a *API) dbOperationRuns(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Limit int `json:"limit,omitempty"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	runs := a.ops.ListRuns(s.user.ID, s.user.IsAdmin, in.Limit)
	for i := range runs {
		runs[i].Plan = nil
		runs[i].SeedPlan = nil
	}
	writeJSON(w, http.StatusOK, runs)
}

// API-DB-RECIPE-LIST
func (a *API) dbRecipeList(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	list, err := a.ops.Recipes(r.Context(), s.user.ID)
	if err != nil {
		a.internal(w, "read recipes", err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// API-DB-RECIPE-GET
func (a *API) dbRecipeGet(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	rec, err := a.ops.Recipe(r.Context(), s.user.ID, r.PathValue("id"))
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// API-DB-RECIPE-SAVE
func (a *API) dbRecipeSave(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in ops.Recipe
	if !readJSON(w, r, &in) {
		return
	}
	rec, err := a.ops.SaveRecipe(r.Context(), s.user.ID, in)
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// API-DB-RECIPE-DUPLICATE
func (a *API) dbRecipeDuplicate(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Name string `json:"name,omitempty"`
	}
	if !readJSONOptional(w, r, &in) {
		return
	}
	rec, err := a.ops.DuplicateRecipe(r.Context(), s.user.ID, r.PathValue("id"), in.Name)
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// API-DB-RECIPE-RENAME
func (a *API) dbRecipeRename(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Name string `json:"name"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	rec, err := a.ops.RenameRecipe(r.Context(), s.user.ID, r.PathValue("id"), in.Name)
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

// API-DB-RECIPE-DELETE
func (a *API) dbRecipeDelete(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	if err := a.ops.DeleteRecipe(r.Context(), s.user.ID, r.PathValue("id")); err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// API-DB-RECIPE-EXPORT
func (a *API) dbRecipeExport(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	file, err := a.ops.ExportRecipe(r.Context(), s.user.ID, r.PathValue("id"))
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

// API-DB-RECIPE-IMPORT
func (a *API) dbRecipeImport(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in ops.RecipeImportReq
	if !readJSON(w, r, &in) {
		return
	}
	res, err := a.ops.ImportRecipe(r.Context(), s.user.ID, in)
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// API-DB-OPERATION-RETENTION: how many days a finished run's report is kept.
func (a *API) dbOperationRetention(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	if r.Method == http.MethodGet {
		days, err := a.ops.Retention(r.Context())
		if err != nil {
			a.internal(w, "read retention", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"days": days})
		return
	}
	var in struct {
		Days int `json:"days"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	days, err := a.ops.SetRetention(r.Context(), in.Days)
	if err != nil {
		a.opsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"days": days})
}

func subsetTables(req dbc.DataSubsetRequest) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, root := range req.Roots {
		add(root.Table)
	}
	for _, rel := range req.Relations {
		add(rel.From)
		add(rel.To)
	}
	return out
}

func maskTables(tables []string, rules []dbc.DataMaskRule) []string {
	out := []string{}
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		out = append(out, name)
	}
	for _, name := range tables {
		add(name)
	}
	for _, rule := range rules {
		add(rule.Table)
	}
	return out
}

func issuesOf(in []dbc.DataTransferIssue) []ops.Issue {
	out := make([]ops.Issue, 0, len(in))
	for _, i := range in {
		out = append(out, ops.Issue{Code: i.Code, Severity: i.Severity, Side: i.Side, Scope: i.Scope, Table: i.Table, Column: i.Column, Constraint: i.Constraint, Batch: i.Batch, Message: i.Message})
	}
	return out
}

func hasWarning(issues []ops.Issue) bool {
	for _, i := range issues {
		if i.Severity == "warning" {
			return true
		}
	}
	return false
}

func finalState(ctxErr error, outcome ops.WriteOutcome, err error, issues []ops.Issue) ops.State {
	switch {
	case outcome == ops.WriteUnknown:
		return ops.StateOutcomeUnknown
	case err == nil && outcome == ops.WriteComplete:
		if hasWarning(issues) {
			return ops.StateSucceededWarnings
		}
		return ops.StateSucceeded
	case ctxErr != nil:
		return ops.StateCancelled
	case err != nil:
		return ops.StateFailed
	}
	return ops.StateSucceeded
}

func runTotals(r *ops.Run) {
	var read, inserted, updated, deleted, unchanged, skipped, failed int64
	for _, t := range r.Tables {
		read += t.Read
		inserted += t.Inserted
		updated += t.Updated
		deleted += t.Deleted
		unchanged += t.Unchanged
		skipped += t.Skipped
		failed += t.Failed
	}
	r.RowsRead, r.Inserted, r.Updated, r.Deleted, r.Unchanged, r.Skipped, r.Failed = read, inserted, updated, deleted, unchanged, skipped, failed
}

func transferRunProgress(r *ops.Run, p dbc.DataTransferTableProgress) {
	idx := -1
	for i := range r.Tables {
		if r.Tables[i].Source == p.Source && r.Tables[i].Target == p.Target {
			idx = i
			break
		}
	}
	next := ops.TableProgress{Source: p.Source, Target: p.Target, Read: p.Read, Inserted: p.Inserted, Deleted: p.Deleted, Updated: p.Updated, Unchanged: p.Unchanged, Skipped: p.Skipped, Failed: p.RolledBack}
	if idx < 0 {
		r.Tables = append(r.Tables, next)
	} else {
		r.Tables[idx] = next
	}
	r.Table = p.Target
	if r.StartedAt > 0 {
		r.ElapsedMs = time.Now().UnixMilli() - r.StartedAt
	}
	runTotals(r)
}

func seedRunProgress(r *ops.Run, p dbc.DataSeedTableProgress) {
	idx := -1
	for i := range r.Tables {
		if r.Tables[i].Source == p.Table && r.Tables[i].Target == p.Table {
			idx = i
			break
		}
	}
	next := ops.TableProgress{Source: p.Table, Target: p.Table, Read: p.Read, Inserted: p.Inserted, Updated: p.Updated, Unchanged: p.Unchanged, Skipped: p.Skipped, Failed: p.RolledBack}
	if idx < 0 {
		r.Tables = append(r.Tables, next)
	} else {
		r.Tables[idx] = next
	}
	r.Table = p.Table
	if r.StartedAt > 0 {
		r.ElapsedMs = time.Now().UnixMilli() - r.StartedAt
	}
	runTotals(r)
}

func transferRunResult(r *ops.Run, res dbc.DataTransferRunResult) {
	if len(res.Tables) > 0 {
		r.Tables = make([]ops.TableProgress, 0, len(res.Tables))
		for _, t := range res.Tables {
			r.Tables = append(r.Tables, ops.TableProgress{Source: t.Source, Target: t.Target, Read: t.Read, Inserted: t.Inserted, Deleted: t.Deleted, Updated: t.Updated, Unchanged: t.Unchanged, Skipped: t.Skipped, Failed: t.RolledBack})
		}
	}
	runTotals(r)
}

func seedRunResult(r *ops.Run, res dbc.DataSeedRunResult) {
	if len(res.Tables) > 0 {
		r.Tables = make([]ops.TableProgress, 0, len(res.Tables))
		for _, t := range res.Tables {
			r.Tables = append(r.Tables, ops.TableProgress{Source: t.Table, Target: t.Table, Read: t.Read, Inserted: t.Inserted, Updated: t.Updated, Unchanged: t.Unchanged, Skipped: t.Skipped, Failed: t.RolledBack})
		}
	}
	runTotals(r)
}

func (a *API) publishRun(userID string, run ops.Run) {
	a.publishEvent(userID, "API-DB-OPERATION", run.Dst.Conn, string(run.State), map[string]any{
		"operationId": run.ID, "kind": run.Kind, "state": run.State, "phase": run.Phase,
		"rowsRead": run.RowsRead, "inserted": run.Inserted, "updated": run.Updated, "failed": run.Failed,
	})
}

func (a *API) runTransferOp(userID string, h *ops.RunHandle, src, dst ops.Side, srcProfile, dstProfile string, plan dbc.DataTransferPlan) {
	ctx, cancel := context.WithCancel(context.Background())
	h.SetCancel(cancel)
	defer cancel()
	now := time.Now().UnixMilli()
	h.Update(func(r *ops.Run) { r.State = ops.StateValidating; r.Phase = "validating"; r.StartedAt = now })
	a.publishRun(userID, h.Snapshot())
	finish := func(state ops.State, outcome ops.WriteOutcome, err error, issues []ops.Issue) {
		snap := h.Update(func(r *ops.Run) {
			r.State = state
			r.WriteOutcome = outcome
			r.EndedAt = time.Now().UnixMilli()
			r.Phase = string(state)
			if r.StartedAt > 0 {
				r.ElapsedMs = r.EndedAt - r.StartedAt
			}
			if err != nil && state != ops.StateCancelled {
				r.Error = err.Error()
			}
			if len(issues) > 0 {
				r.Issues = append(r.Issues, issues...)
			}
		})
		a.publishRun(userID, snap)
	}
	srcDB, closeSrc, err := a.openOpSide(ctx, src, srcProfile)
	if err != nil {
		if ctx.Err() != nil {
			finish(ops.StateCancelled, ops.WriteNone, ctx.Err(), nil)
		} else {
			finish(ops.StateFailed, ops.WriteNone, err, nil)
		}
		return
	}
	defer closeSrc()
	dstDB, closeDst, err := a.openOpSide(ctx, dst, dstProfile)
	if err != nil {
		if ctx.Err() != nil {
			finish(ops.StateCancelled, ops.WriteNone, ctx.Err(), nil)
		} else {
			finish(ops.StateFailed, ops.WriteNone, err, nil)
		}
		return
	}
	defer closeDst()
	if err := ctx.Err(); err != nil {
		finish(ops.StateCancelled, ops.WriteNone, err, nil)
		return
	}
	h.Update(func(r *ops.Run) { r.State = ops.StateRunning; r.Phase = "running" })
	a.publishRun(userID, h.Snapshot())
	last := time.Now()
	progress := func(p dbc.DataTransferTableProgress) {
		snap := h.Update(func(r *ops.Run) { transferRunProgress(r, p) })
		if time.Since(last) >= time.Second {
			last = time.Now()
			a.publishRun(userID, snap)
		}
	}
	res, err := dbc.ExecuteDataTransfer(ctx, srcDB, dstDB, plan, dbc.DataTransferExecOptions{}, progress)
	h.Update(func(r *ops.Run) { transferRunResult(r, res) })
	outcome := ops.WriteOutcome(res.WriteOutcome)
	if outcome == "" {
		outcome = ops.WriteNone
	}
	issues := issuesOf(res.Issues)
	finish(finalState(ctx.Err(), outcome, err, issues), outcome, err, issues)
}

func (a *API) runSeedOp(userID string, h *ops.RunHandle, side ops.Side, profile string, plan dbc.DataSeedPlan) {
	ctx, cancel := context.WithCancel(context.Background())
	h.SetCancel(cancel)
	defer cancel()
	now := time.Now().UnixMilli()
	h.Update(func(r *ops.Run) { r.State = ops.StateValidating; r.Phase = "validating"; r.StartedAt = now })
	a.publishRun(userID, h.Snapshot())
	finish := func(state ops.State, outcome ops.WriteOutcome, err error, issues []ops.Issue) {
		snap := h.Update(func(r *ops.Run) {
			r.State = state
			r.WriteOutcome = outcome
			r.EndedAt = time.Now().UnixMilli()
			r.Phase = string(state)
			if r.StartedAt > 0 {
				r.ElapsedMs = r.EndedAt - r.StartedAt
			}
			if err != nil && state != ops.StateCancelled {
				r.Error = err.Error()
			}
			if len(issues) > 0 {
				r.Issues = append(r.Issues, issues...)
			}
		})
		a.publishRun(userID, snap)
	}
	db, closeDB, err := a.openOpSide(ctx, side, profile)
	if err != nil {
		if ctx.Err() != nil {
			finish(ops.StateCancelled, ops.WriteNone, ctx.Err(), nil)
		} else {
			finish(ops.StateFailed, ops.WriteNone, err, nil)
		}
		return
	}
	defer closeDB()
	if err := ctx.Err(); err != nil {
		finish(ops.StateCancelled, ops.WriteNone, err, nil)
		return
	}
	h.Update(func(r *ops.Run) { r.State = ops.StateRunning; r.Phase = "running" })
	a.publishRun(userID, h.Snapshot())
	last := time.Now()
	progress := func(p dbc.DataSeedTableProgress) {
		snap := h.Update(func(r *ops.Run) { seedRunProgress(r, p) })
		if time.Since(last) >= time.Second {
			last = time.Now()
			a.publishRun(userID, snap)
		}
	}
	res, err := dbc.ExecuteDataSeed(ctx, db, plan, dbc.DataSeedExecOptions{}, progress)
	h.Update(func(r *ops.Run) { seedRunResult(r, res) })
	outcome := ops.WriteOutcome(res.WriteOutcome)
	if outcome == "" {
		outcome = ops.WriteNone
	}
	issues := issuesOf(res.Issues)
	finish(finalState(ctx.Err(), outcome, err, issues), outcome, err, issues)
}
