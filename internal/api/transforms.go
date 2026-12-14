// SPDX-License-Identifier: Apache-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/dbc"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/transform"
)

// Per-table transforms (spec P5, API-DB-TRANSFORM-*): an admin's CEL computed
// columns and row filter for one table of a SQL connection, applied to that
// table's query results. Admin only: a transform changes what everyone sees.
// It is not a security layer: whoever can query the table can read it raw.

// transformDrivers are the engines a transform can be set on; P5 leaves the
// others (MongoDB, Redis, Elasticsearch, S3) out.
var transformDrivers = map[string]bool{dbc.Postgres: true, dbc.MySQL: true, dbc.SQLite: true, dbc.ClickHouse: true}

const transformNameMax = 256

type transformJSON struct {
	ID         string `json:"id"`
	Connection string `json:"connection"`
	Schema     string `json:"schema"`
	Table      string `json:"table"`
	transform.Spec
	Version   int    `json:"version"`
	UpdatedBy string `json:"updatedBy"`
	UpdatedAt int64  `json:"updatedAt"`
}

func transformOf(t store.Transform) (transformJSON, error) {
	var spec transform.Spec
	if err := json.Unmarshal([]byte(t.Body), &spec); err != nil {
		return transformJSON{}, err
	}
	return transformJSON{ID: t.ID, Connection: t.ConnID, Schema: t.Schema, Table: t.Table, Spec: spec,
		Version: t.Version, UpdatedBy: t.UpdatedBy, UpdatedAt: t.UpdatedAt}, nil
}

// auditTransform records which table's transform changed and to what.
func auditTransform(r *http.Request, t store.Transform, what string) {
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB(t.ConnID, t.Schema, "transform", "", fmt.Sprintf("%s %s.%s v%d: %s", what, t.Schema, t.Table, t.Version, t.Body))
	}
}

// API-DB-TRANSFORM-LIST: GET /api/db/transforms?connection=<id> — a
// connection's transforms, by schema and table.
func (a *API) dbTransformList(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	connID := r.URL.Query().Get("connection")
	if _, ok := a.connectionRow(w, r, connID); !ok {
		return
	}
	list, err := a.st.Transforms(r.Context(), connID)
	if err != nil {
		a.internal(w, "read transforms", err)
		return
	}
	out := make([]transformJSON, 0, len(list))
	for _, t := range list {
		tj, err := transformOf(t)
		if err != nil {
			a.internal(w, "read transform", err)
			return
		}
		out = append(out, tj)
	}
	writeJSON(w, http.StatusOK, out)
}

// API-DB-TRANSFORM-SAVE: POST /api/db/transforms — the transform of one table
// of a SQL connection: new at version 1, or in place of the table's current
// one, one version up. Checked before it is stored (US-P5.2.1 AC2).
func (a *API) dbTransformSave(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Schema     string `json:"schema"`
		Table      string `json:"table"`
		transform.Spec
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Schema, in.Table = strings.TrimSpace(in.Schema), strings.TrimSpace(in.Table)
	if in.Table == "" || len(in.Table) > transformNameMax || len(in.Schema) > transformNameMax {
		writeError(w, http.StatusBadRequest, "a transform needs its table's name")
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	if !transformDrivers[row.Driver] {
		writeError(w, http.StatusBadRequest, "transforms are for SQL connections: PostgreSQL, MySQL, SQLite, ClickHouse")
		return
	}
	if err := in.Spec.Validate(); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	body, err := json.Marshal(in.Spec)
	if err != nil {
		a.internal(w, "encode transform", err)
		return
	}
	t, err := a.st.SaveTransform(r.Context(), s.user.ID, store.Transform{ConnID: in.Connection, Schema: in.Schema, Table: in.Table, Body: string(body)})
	if err != nil {
		a.internal(w, "save transform", err)
		return
	}
	auditTransform(r, t, "save")
	tj, err := transformOf(t)
	if err != nil {
		a.internal(w, "read transform", err)
		return
	}
	writeJSON(w, http.StatusOK, tj)
}

// transformNote is what a table's transform did to one result (US-P5.3.1):
// which transform, its version, and the rows before and after.
type transformNote struct {
	ID      string `json:"id"`
	Schema  string `json:"schema"`
	Table   string `json:"table"`
	Version int    `json:"version"`
	transform.Outcome
}

// defaultSchemas are the schemas a statement without one reads by default.
var defaultSchemas = map[string]bool{"public": true, "main": true}

// transformFor is the transform of the one table stmt reads, if it has one.
// A statement that names no schema matches the only transform of that table
// name, or among several the one of the database in use or a default schema.
func transformFor(list []store.Transform, stmt, driver, database string) (store.Transform, bool) {
	schema, table, ok := dbc.SingleTable(stmt, driver)
	if !ok {
		return store.Transform{}, false
	}
	return matchTransform(list, schema, table, database)
}

// matchTransform is the transform of schema.table (schema "": the one the
// session reads by default).
func matchTransform(list []store.Transform, schema, table, database string) (store.Transform, bool) {
	var hits []store.Transform
	for _, t := range list {
		if strings.EqualFold(t.Table, table) && (schema == "" || strings.EqualFold(t.Schema, schema)) {
			hits = append(hits, t)
		}
	}
	if len(hits) == 1 {
		return hits[0], true
	}
	for _, t := range hits {
		if t.Schema == "" || strings.EqualFold(t.Schema, database) || defaultSchemas[strings.ToLower(t.Schema)] {
			return t, true
		}
	}
	return store.Transform{}, false
}

// applyTransforms runs, on each result of out, the transform of the one table
// its statement reads; the notes say what each did (nil: none ran). A
// transform shapes results, it guards nothing: when they can't be read the
// results go out as they are, and the failure is logged.
func (a *API) applyTransforms(r *http.Request, driver, connID, database string, out []dbc.Result) []*transformNote {
	notes := make([]*transformNote, len(out))
	if !transformDrivers[driver] {
		return notes
	}
	list, err := a.st.Transforms(r.Context(), connID)
	if err != nil {
		slog.Error("read transforms", "connection", connID, "err", err)
		return notes
	}
	if len(list) == 0 {
		return notes
	}
	for i := range out {
		t, ok := transformFor(list, out[i].Statement, driver, database)
		if !ok {
			continue
		}
		var spec transform.Spec
		if err := json.Unmarshal([]byte(t.Body), &spec); err != nil {
			slog.Error("read transform", "id", t.ID, "err", err)
			continue
		}
		o := transform.Apply(r.Context(), spec, &out[i])
		if !o.Applied && o.Skipped == "" {
			continue // not rows (an error, or nothing returned)
		}
		notes[i] = &transformNote{ID: t.ID, Schema: t.Schema, Table: t.Table, Version: t.Version, Outcome: o}
	}
	return notes
}

// exportShape runs a table's transform on an export's rows as they stream
// (US-P5.3.2): dbc.RowShaper, counting what it did into note.
type exportShape struct {
	spec transform.Spec
	run  *transform.Runner
	note transformNote
}

func (e *exportShape) Head(cols []dbc.ResultCol) ([]dbc.ResultCol, error) {
	run, err := transform.Prepare(e.spec, cols)
	if err != nil {
		e.note.Skipped = err.Error()
		return nil, err
	}
	e.run, e.note.Applied = run, true
	return run.Columns(cols), nil
}

func (e *exportShape) Row(ctx context.Context, row []any) ([]any, bool) {
	e.note.Total++
	out, keep, err := e.run.Row(ctx, row)
	if err != nil {
		e.note.Errors++
		if e.note.Error == "" {
			e.note.Error = err.Error()
		}
	}
	if keep {
		e.note.Kept++
	}
	return out, keep
}

// exportShape is the transform of the table an export reads (the table
// exported, or the one table its query reads), nil when it has none.
func (a *API) exportShape(r *http.Request, connID, database string, q dbc.ExportReq) *exportShape {
	row, err := a.st.ConnectionByID(r.Context(), connID)
	if err != nil || !transformDrivers[row.Driver] {
		return nil
	}
	list, err := a.st.Transforms(r.Context(), connID)
	if err != nil {
		slog.Error("read transforms", "connection", connID, "err", err)
		return nil
	}
	if len(list) == 0 {
		return nil
	}
	var t store.Transform
	var ok bool
	if strings.TrimSpace(q.Query) != "" {
		t, ok = transformFor(list, q.Query, row.Driver, database)
	} else {
		t, ok = matchTransform(list, q.Schema, q.Table, database)
	}
	if !ok {
		return nil
	}
	var spec transform.Spec
	if err := json.Unmarshal([]byte(t.Body), &spec); err != nil {
		slog.Error("read transform", "id", t.ID, "err", err)
		return nil
	}
	return &exportShape{spec: spec, note: transformNote{ID: t.ID, Schema: t.Schema, Table: t.Table, Version: t.Version}}
}

// transformsUsed names, for the audit, each transform applied: "<id> vN".
func transformsUsed(notes []*transformNote) string {
	var used []string
	for _, n := range notes {
		if n != nil && n.Applied {
			used = append(used, fmt.Sprintf("%s v%d", n.ID, n.Version))
		}
	}
	return strings.Join(used, ", ")
}

// API-DB-TRANSFORM-DELETE: DELETE /api/db/transforms/{id} — the table's
// results are its own again from the next query.
func (a *API) dbTransformDelete(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	t, err := a.st.TransformByID(r.Context(), r.PathValue("id"))
	if err == nil {
		err = a.st.DeleteTransform(r.Context(), t.ID)
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "no transform has that id")
			return
		}
		a.internal(w, "delete transform", err)
		return
	}
	auditTransform(r, t, "delete")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
