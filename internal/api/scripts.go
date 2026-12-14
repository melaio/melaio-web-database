// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/melaio/melaio-web-db/internal/store"
)

// scriptJSON is a saved script as the Database tool keeps it (My scripts):
// the SQL, where it runs, and when it last changed.
type scriptJSON struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	SQL      string `json:"sql"`
	Conn     string `json:"conn,omitempty"`
	Database string `json:"database,omitempty"`
	// Chart (US-P3.2.1): how the result draws in the Chart view, with
	// version 1. Saving: absent keeps the saved one, null clears it.
	Chart   json.RawMessage `json:"chart,omitempty"`
	Updated int64           `json:"updated"`
}

func scriptJSONOf(s store.Script) scriptJSON {
	out := scriptJSON{ID: s.ID, Name: s.Name, SQL: s.SQL, Conn: s.Connection, Database: s.Database, Updated: s.UpdatedAt}
	if s.Chart != "" {
		out.Chart = json.RawMessage(s.Chart)
	}
	return out
}

// maxChart bounds a script's chart: a few column names, never data.
const maxChart = 4 << 10

var chartTypes = map[string]bool{"line": true, "bar": true, "area": true, "pie": true, "number": true}

// scriptChart checks the chart a save sends (US-P3.2.1): none keeps the
// saved one (keep), null clears it, else a JSON object with version 1 and a
// known type, stored as sent.
func scriptChart(raw json.RawMessage) (chart string, keep bool, err error) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return "", true, nil
	}
	if bytes.Equal(t, []byte("null")) {
		return "", false, nil
	}
	if len(t) > maxChart {
		return "", false, errors.New("the script's chart is too big")
	}
	var c struct {
		Version *int   `json:"version"`
		Type    string `json:"type"`
	}
	if json.Unmarshal(t, &c) != nil {
		return "", false, errors.New("the script's chart is not a JSON object")
	}
	if c.Version == nil || *c.Version != 1 {
		return "", false, errors.New("the script's chart needs version 1")
	}
	if !chartTypes[c.Type] {
		return "", false, errors.New("the script's chart has no known type")
	}
	return string(t), false, nil
}

// API-DB-SCRIPT-LIST: GET /api/db/scripts — the account's own scripts.
func (a *API) dbScriptList(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	list, err := a.st.ListScripts(r.Context(), s.user.ID)
	if err != nil {
		a.internal(w, "read scripts", err)
		return
	}
	out := make([]scriptJSON, 0, len(list))
	for _, sc := range list {
		out = append(out, scriptJSONOf(sc))
	}
	writeJSON(w, http.StatusOK, out)
}

// API-DB-SCRIPT-SAVE: POST /api/db/scripts — a new script, or the next
// version of one this account owns.
func (a *API) dbScriptSave(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in scriptJSON
	if !readJSON(w, r, &in) {
		return
	}
	in.ID = strings.TrimSpace(in.ID)
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		writeError(w, http.StatusBadRequest, "the script needs a name")
		return
	}
	if len(in.Name) > 200 {
		writeError(w, http.StatusBadRequest, "the script's name is too long")
		return
	}
	if strings.TrimSpace(in.SQL) == "" {
		writeError(w, http.StatusBadRequest, "the script has no SQL")
		return
	}
	chart, keep, err := scriptChart(in.Chart)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := a.st.SaveScript(r.Context(), s.user.ID, store.Script{
		ID: in.ID, Name: in.Name, SQL: in.SQL, Connection: in.Conn, Database: in.Database,
		Chart: chart, KeepChart: keep,
	})
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no script of yours has that id")
		return
	}
	if err != nil {
		a.internal(w, "save script", err)
		return
	}
	writeJSON(w, http.StatusOK, scriptJSONOf(saved))
}

// API-DB-SCRIPT-DELETE: DELETE /api/db/scripts/{id}
func (a *API) dbScriptDelete(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	if err := a.st.DeleteScript(r.Context(), s.user.ID, r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "no script of yours has that id")
			return
		}
		a.internal(w, "delete script", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
