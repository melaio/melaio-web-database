// SPDX-License-Identifier: Apache-2.0

package api

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/melaio/melaio-web-db/internal/conn"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/pkgs/brokerc"
)

// connectionJSON is what an admin sees: every field but a secret, which is
// only hasSecret (AC2).
func connectionJSON(c conn.Connection) map[string]any {
	profiles := make([]map[string]any, 0, len(c.Profiles))
	for _, p := range c.Profiles {
		profiles = append(profiles, map[string]any{
			"id": p.ID, "name": p.Name, "user": p.User,
			"readOnly": p.ReadOnly, "hasSecret": p.Secret != "",
		})
	}
	params := c.Params
	if c.Driver == conn.BrokerKafka {
		params = brokerc.RedactParams(params) // a service's saved password or token: there, empty
	}
	m := map[string]any{
		"id": c.ID, "name": c.Name, "driver": c.Driver,
		"host": c.Host, "port": c.Port, "database": c.Database, "params": params,
		"profiles": profiles, "showSystem": c.ShowSystem,
	}
	if c.SSH != nil {
		m["ssh"] = map[string]any{
			"host": c.SSH.Host, "port": c.SSH.Port, "user": c.SSH.User,
			"auth": c.SSH.Auth, "hasSecret": c.SSH.Secret != "", "knownHosts": c.SSH.KnownHosts,
		}
	}
	return m
}

// API-CONN-LIST: GET /api/connections
func (a *API) listConnections(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	// The account's own colours (API-CONN-COLOR) go with the list as "color".
	colors, err := a.st.ConnectionColors(r.Context(), s.user.ID)
	if err != nil {
		a.internal(w, "read connection colors", err)
		return
	}
	if s.user.IsAdmin {
		list, err := a.connections.List(r.Context())
		if !a.connectionError(w, err) {
			return
		}
		out := make([]map[string]any, 0, len(list))
		for _, c := range list {
			m := connectionJSON(c)
			if col := colors[c.ID]; col != "" {
				m["color"] = col
			}
			out = append(out, m)
		}
		writeJSON(w, http.StatusOK, map[string]any{"connections": out})
		return
	}
	list, err := a.connections.Visible(r.Context(), s.user.ID)
	if !a.connectionError(w, err) {
		return
	}
	out := make([]map[string]any, 0, len(list))
	for _, c := range list {
		dbs := c.Databases
		if dbs == nil {
			dbs = []string{}
		}
		m := map[string]any{"id": c.ID, "name": c.Name, "driver": c.Driver, "databases": dbs}
		if col := colors[c.ID]; col != "" {
			m["color"] = col
		}
		out = append(out, m)
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": out})
}

// connColor is the form of a connection's colour: #rrggbb.
var connColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// API-CONN-COLOR: PUT /api/connections/{id}/color — the account's own colour
// for a connection it may use; its tree row and its tabs show it, other
// accounts keep theirs. "" takes it away. A connection the account can't see
// is not found.
func (a *API) setConnectionColor(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Color string `json:"color"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	color := strings.ToLower(strings.TrimSpace(in.Color))
	if color != "" && !connColor.MatchString(color) {
		writeError(w, http.StatusBadRequest, "color must be #rrggbb")
		return
	}
	id := r.PathValue("id")
	if !s.user.IsAdmin {
		list, err := a.connections.Visible(r.Context(), s.user.ID)
		if !a.connectionError(w, err) {
			return
		}
		if !slices.ContainsFunc(list, func(c conn.VisibleConnection) bool { return c.ID == id }) {
			writeError(w, http.StatusNotFound, "connection not found")
			return
		}
	}
	if !a.connectionError(w, a.st.SetConnectionColor(r.Context(), s.user.ID, id, color)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"color": color})
}

// API-CONN-SAVE: POST /api/connections
func (a *API) createConnection(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	var in conn.Input
	if !readJSON(w, r, &in) {
		return
	}
	c, err := a.connections.Save(r.Context(), "", in)
	if !a.connectionError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"connection": connectionJSON(c)})
}

// API-CONN-SAVE: PUT /api/connections/{id}
func (a *API) updateConnection(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	var in conn.Input
	if !readJSON(w, r, &in) {
		return
	}
	c, err := a.connections.Save(r.Context(), r.PathValue("id"), in)
	if !a.connectionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connection": connectionJSON(c)})
}

// API-CONN-DELETE: DELETE /api/connections/{id}
func (a *API) deleteConnection(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	if !a.connectionError(w, a.connections.Delete(r.Context(), r.PathValue("id"))) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// API-CONN-TEST: POST /api/connections/{id}/test
func (a *API) testConnection(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	profiles, err := a.connections.Test(r.Context(), r.PathValue("id"))
	if !a.connectionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"profiles": profiles})
}

// API-CONN-PROBE: POST /api/connections/probe — the editor's Test connection:
// the connection as it is being filled in, before it is saved (admin only).
func (a *API) probeConnection(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	var in struct {
		conn.Input
		ID string `json:"id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p, err := a.connections.ProbeDraft(r.Context(), in.ID, in.Input)
	if !a.connectionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// API-CONN-HOSTKEY: GET /api/connections/{id}/host-keys
func (a *API) listHostKeys(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	keys, err := a.connections.HostKeys(r.Context(), r.PathValue("id"))
	if !a.connectionError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"fingerprints": keys})
}

// API-CONN-HOSTKEY: POST /api/connections/{id}/host-keys
func (a *API) acceptHostKey(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	var in struct {
		Fingerprint string `json:"fingerprint"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !a.connectionError(w, a.connections.AcceptHostKey(r.Context(), r.PathValue("id"), in.Fingerprint)) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// connectionError answers a failed connection call; ok is false when it did.
func (a *API) connectionError(w http.ResponseWriter, err error) bool {
	if err == nil {
		return true
	}
	var hk *conn.HostKeyError
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "connection not found")
	case errors.Is(err, store.ErrConnectionName):
		writeError(w, http.StatusConflict, "a connection with that name already exists")
	case errors.As(err, &hk):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "unknown ssh host key", "fingerprint": hk.Fingerprint})
	case conn.IsValidation(err):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, conn.ErrNoKey):
		a.internal(w, "connections: no MASTER_KEY", err)
	default:
		a.internal(w, "connection", err)
	}
	return false
}
