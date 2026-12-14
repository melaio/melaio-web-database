// SPDX-License-Identifier: Apache-2.0

package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/dbc"
	"github.com/melaio/melaio-web-db/internal/store"
)

// Dashboards (spec P3, FR-P3.3): tiles of the owner's saved Scripts on a
// 12-column grid, filters they share as :name parameters, and the accounts or
// roles the owner shares them with. A tile runs for whoever looks at it.

const (
	boardTiles   = 24
	boardFilters = 10
	boardViewMax = 200
	boardRows    = 10000 // what a chart draws at most (CHART_ROW_LIMIT in web/src/lib/chart.ts)
	boardTTL     = 5 * time.Minute
	boardCached  = 256
)

var boardParam = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,62}$`)

type boardTile struct {
	Script string `json:"script"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	W      int    `json:"w"`
	H      int    `json:"h"`
}

// boardFilter fills the :name parameter of every Script that has it; kind:
// text or time; value: what it holds until the viewer changes it.
type boardFilter struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
}

type boardBody struct {
	Tiles   []boardTile   `json:"tiles"`
	Filters []boardFilter `json:"filters"`
}

type boardViewers struct {
	Users []string `json:"users"`
	Roles []string `json:"roles"`
}

// boardTileJSON is a tile with its Script's name, chart and parameters; gone:
// the Script was deleted.
type boardTileJSON struct {
	boardTile
	Name   string          `json:"name,omitempty"`
	Chart  json.RawMessage `json:"chart,omitempty"`
	Params []string        `json:"params,omitempty"`
	Gone   bool            `json:"gone,omitempty"`
}

// boardJSON is a dashboard as the screen gets it; viewers: its owner's only.
type boardJSON struct {
	ID      string          `json:"id"`
	Name    string          `json:"name"`
	Owner   string          `json:"owner"`
	Mine    bool            `json:"mine"`
	Tiles   []boardTileJSON `json:"tiles"`
	Filters []boardFilter   `json:"filters"`
	Viewers *boardViewers   `json:"viewers,omitempty"`
	Updated int64           `json:"updated"`
}

func (a *API) boardOf(r *http.Request, b store.Board, me string) (boardJSON, error) {
	var body boardBody
	if err := json.Unmarshal([]byte(b.Body), &body); err != nil {
		return boardJSON{}, err
	}
	scripts, err := a.st.ListScripts(r.Context(), b.OwnerID)
	if err != nil {
		return boardJSON{}, err
	}
	byID := make(map[string]store.Script, len(scripts))
	for _, sc := range scripts {
		byID[sc.ID] = sc
	}
	out := boardJSON{ID: b.ID, Name: b.Name, Owner: b.OwnerEmail, Mine: b.OwnerID == me, Filters: body.Filters, Updated: b.UpdatedAt,
		Tiles: make([]boardTileJSON, 0, len(body.Tiles))}
	if out.Filters == nil {
		out.Filters = []boardFilter{}
	}
	drivers := map[string]string{}
	for _, t := range body.Tiles {
		tj := boardTileJSON{boardTile: t}
		sc, ok := byID[t.Script]
		if !ok {
			tj.Gone = true
			out.Tiles = append(out.Tiles, tj)
			continue
		}
		tj.Name = sc.Name
		if sc.Chart != "" {
			tj.Chart = json.RawMessage(sc.Chart)
		}
		drv, seen := drivers[sc.Connection]
		if !seen {
			if row, err := a.st.ConnectionByID(r.Context(), sc.Connection); err == nil {
				drv = row.Driver
			}
			drivers[sc.Connection] = drv
		}
		tj.Params = dbc.Params(sc.SQL, drv)
		out.Tiles = append(out.Tiles, tj)
	}
	if out.Mine {
		vs, err := a.st.BoardViewers(r.Context(), b.ID)
		if err != nil {
			return boardJSON{}, err
		}
		v := boardViewers{Users: []string{}, Roles: []string{}}
		for _, x := range vs {
			if x.Kind == "role" {
				v.Roles = append(v.Roles, x.RefID)
			} else {
				v.Users = append(v.Users, x.RefID)
			}
		}
		out.Viewers = &v
	}
	return out, nil
}

// API-DB-BOARD-LIST: GET /api/db/boards — the dashboards the account owns or
// views (as itself, or through a role).
func (a *API) dbBoardList(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	list, err := a.st.Boards(r.Context(), s.user.ID)
	if err != nil {
		a.internal(w, "read dashboards", err)
		return
	}
	out := make([]boardJSON, 0, len(list))
	for _, b := range list {
		bj, err := a.boardOf(r, b, s.user.ID)
		if err != nil {
			a.internal(w, "read dashboard", err)
			return
		}
		out = append(out, bj)
	}
	writeJSON(w, http.StatusOK, out)
}

// API-DB-BOARD-SAVE: POST /api/db/boards — a new dashboard, or a change to one
// of the account's own: its tiles (the account's own Scripts), the filters they
// share and who else sees it.
func (a *API) dbBoardSave(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		ID      string        `json:"id"`
		Name    string        `json:"name"`
		Tiles   []boardTile   `json:"tiles"`
		Filters []boardFilter `json:"filters"`
		Viewers boardViewers  `json:"viewers"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	bad := func(format string, args ...any) { writeError(w, http.StatusBadRequest, fmt.Sprintf(format, args...)) }
	in.ID, in.Name = strings.TrimSpace(in.ID), strings.TrimSpace(in.Name)
	switch {
	case in.Name == "":
		bad("the dashboard needs a name")
		return
	case len(in.Name) > 200:
		bad("the dashboard's name is too long")
		return
	case len(in.Tiles) > boardTiles:
		bad("a dashboard holds %d tiles at most", boardTiles)
		return
	case len(in.Filters) > boardFilters:
		bad("a dashboard has %d filters at most", boardFilters)
		return
	case len(in.Viewers.Users) > boardViewMax || len(in.Viewers.Roles) > boardViewMax:
		bad("a dashboard is shared with %d accounts and %d roles at most", boardViewMax, boardViewMax)
		return
	}
	// Its tiles are the owner's Scripts; one deleted since stays (its tile says so).
	scripts, err := a.st.ListScripts(ctx, s.user.ID)
	if err != nil {
		a.internal(w, "read scripts", err)
		return
	}
	usable := map[string]bool{}
	for _, sc := range scripts {
		usable[sc.ID] = true
	}
	if in.ID != "" {
		if prev, err := a.st.BoardFor(ctx, s.user.ID, in.ID); err == nil && prev.OwnerID == s.user.ID {
			var body boardBody
			if json.Unmarshal([]byte(prev.Body), &body) == nil {
				for _, t := range body.Tiles {
					usable[t.Script] = true
				}
			}
		}
	}
	for i, t := range in.Tiles {
		if !usable[t.Script] {
			bad("tile %d: no Script of yours has that id", i+1)
			return
		}
		if t.X < 0 || t.Y < 0 || t.X+t.W > 12 || t.W < 1 || t.H < 1 || t.H > 12 || t.Y > 200 {
			bad("tile %d: its place or size is off the 12-column grid", i+1)
			return
		}
	}
	names := map[string]bool{}
	for i, f := range in.Filters {
		switch {
		case !boardParam.MatchString(f.Name):
			bad("filter %d: its name is what the Scripts write after ':' — letters, digits and _", i+1)
			return
		case names[f.Name]:
			bad("two filters are named %s", f.Name)
			return
		case f.Kind != "text" && f.Kind != "time":
			bad("filter %s: its kind is text or time", f.Name)
			return
		case len(f.Label) > 100 || len(f.Value) > 1000:
			bad("filter %s: its label or value is too long", f.Name)
			return
		}
		names[f.Name] = true
	}
	var viewers []store.BoardViewer
	seen := map[string]bool{}
	for _, id := range in.Viewers.Users {
		if id == s.user.ID || seen["u"+id] {
			continue
		}
		if _, err := a.st.UserByID(ctx, id); err != nil {
			bad("no account has the id %s", id)
			return
		}
		seen["u"+id] = true
		viewers = append(viewers, store.BoardViewer{Kind: "user", RefID: id})
	}
	for _, id := range in.Viewers.Roles {
		if seen["r"+id] {
			continue
		}
		if _, err := a.st.RoleByID(ctx, id); err != nil {
			bad("no role has the id %s", id)
			return
		}
		seen["r"+id] = true
		viewers = append(viewers, store.BoardViewer{Kind: "role", RefID: id})
	}
	body := boardBody{Tiles: in.Tiles, Filters: in.Filters}
	if body.Tiles == nil {
		body.Tiles = []boardTile{}
	}
	if body.Filters == nil {
		body.Filters = []boardFilter{}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		a.internal(w, "write dashboard", err)
		return
	}
	saved, err := a.st.SaveBoard(ctx, s.user.ID, store.Board{ID: in.ID, Name: in.Name, Body: string(raw)}, viewers)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no dashboard of yours has that id")
		return
	}
	if err != nil {
		a.internal(w, "save dashboard", err)
		return
	}
	saved.OwnerEmail = s.user.Email
	bj, err := a.boardOf(r, saved, s.user.ID)
	if err != nil {
		a.internal(w, "read dashboard", err)
		return
	}
	writeJSON(w, http.StatusOK, bj)
}

// API-DB-BOARD-DELETE: DELETE /api/db/boards/{id} — one of the account's own.
func (a *API) dbBoardDelete(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	if err := a.st.DeleteBoard(r.Context(), s.user.ID, r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "no dashboard of yours has that id")
			return
		}
		a.internal(w, "delete dashboard", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// API-DB-BOARD-PEOPLE: GET /api/db/boards/people — who a dashboard can be
// shared with: the other active accounts (their email only) and the roles
// (their name only). API-USER-LIST and API-ROLE-LIST are the admin's.
func (a *API) dbBoardPeople(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	users, err := a.st.Users(r.Context())
	if err != nil {
		a.internal(w, "read accounts", err)
		return
	}
	roles, err := a.st.Roles(r.Context())
	if err != nil {
		a.internal(w, "read roles", err)
		return
	}
	type person struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	}
	type role struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	ps := make([]person, 0, len(users))
	for _, u := range users {
		if !u.Disabled && u.ID != s.user.ID {
			ps = append(ps, person{ID: u.ID, Email: u.Email})
		}
	}
	rs := make([]role, 0, len(roles))
	for _, x := range roles {
		rs = append(rs, role{ID: x.ID, Name: x.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": ps, "roles": rs})
}

// API-DB-BOARD-RUN: POST /api/db/boards/{id}/run — one tile's Script, run for
// the viewer (US-P3.3.3): with their own Query permission on its connection,
// one statement that only reads (ClickHouse: readonly=1), the filters bound by
// the engine (US-P3.3.2), at most boardRows rows, and the same answer for
// boardTTL unless fresh.
func (a *API) dbBoardRun(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Tile   int               `json:"tile"`
		Params map[string]string `json:"params"`
		Fresh  bool              `json:"fresh"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	ctx := r.Context()
	b, err := a.st.BoardFor(ctx, s.user.ID, r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "dashboard not found")
		return
	}
	if err != nil {
		a.internal(w, "read dashboard", err)
		return
	}
	var body boardBody
	if err := json.Unmarshal([]byte(b.Body), &body); err != nil {
		a.internal(w, "read dashboard", err)
		return
	}
	if in.Tile < 0 || in.Tile >= len(body.Tiles) {
		writeError(w, http.StatusBadRequest, "the dashboard has no such tile")
		return
	}
	sc, err := a.st.ScriptByID(ctx, b.OwnerID, body.Tiles[in.Tile].Script)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "script_gone", "message": "the Script of this tile was deleted"})
		return
	}
	if err != nil {
		a.internal(w, "read script", err)
		return
	}
	if sc.Connection == "" {
		writeError(w, http.StatusBadRequest, "the Script of this tile has no connection")
		return
	}
	row, ok := a.connectionRow(w, r, sc.Connection)
	if !ok {
		return
	}
	if row.Driver == dbc.MongoDB {
		writeError(w, http.StatusBadRequest, "dashboards run SQL: a MongoDB Script can't be a tile")
		return
	}
	dbName := authDatabase(row.Driver, sc.Database, "", row.Database)
	rec, recOK := audit.From(ctx)
	if recOK {
		rec.SetDB(sc.Connection, dbName, string(authz.Query), "", sc.SQL)
	}
	// One statement that only reads, whatever the viewer may do elsewhere.
	sts := dbc.Classify(sc.SQL, row.Driver)
	if len(sts) != 1 || sts[0].Risk != dbc.RiskRead {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "read_only", "message": "a dashboard tile runs one statement that only reads"})
		return
	}
	perms, err := authz.Permissions(ctx, a.st, s.user.ID)
	if err != nil {
		a.internal(w, "read permissions", err)
		return
	}
	decision, err := authz.Check(perms, authz.Request{
		Connection: sc.Connection, Database: dbName, Function: authz.Query, SQL: readStatements(sts), Driver: row.Driver,
	}, profileInfos(row), authz.Options{})
	if err != nil {
		var denied *authz.Denied
		if errors.As(err, &denied) {
			writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "function": string(denied.Function)})
			return
		}
		a.internal(w, "authorize", err)
		return
	}
	if recOK {
		rec.SetProfile(decision.Profile)
	}
	// The dashboard's filters, as the viewer set them; only the ones it declares.
	values := map[string]string{}
	for _, f := range body.Filters {
		values[f.Name] = f.Value
		if v, ok := in.Params[f.Name]; ok {
			values[f.Name] = v
		}
	}
	bound, err := dbc.Bind(sc.SQL, row.Driver, values)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := a.rowLimit(boardRows, boardRows)
	// Looked up only now: the viewer was allowed, and the profile is in the key.
	key := boardKey(sc.Connection, decision.Profile, dbName, bound, limit)
	if !in.Fresh {
		if hit, ok := boardCache.get(key); ok {
			if recOK {
				rec.SetRows(int64(len(hit.res.Rows)))
			}
			writeJSON(w, http.StatusOK, map[string]any{"result": resultOf(hit.res), "at": hit.at.UnixMilli(), "cached": true})
			return
		}
	}
	h, ok := a.openDB(w, r, s, sc.Connection, decision.Profile, decision.ReadOnly)
	if !ok {
		return
	}
	db, err := h.DB.At(ctx, sc.Database)
	if err != nil {
		a.dbError(w, err)
		return
	}
	schema := ""
	if row.Driver == dbc.MySQL || row.Driver == dbc.ClickHouse {
		schema = sc.Database
	}
	res, err := db.RunBound(ctx, schema, bound, limit)
	if err != nil {
		a.dbError(w, err)
		return
	}
	at := time.Now()
	if res.Error == "" {
		boardCache.put(key, res, at)
	}
	if recOK {
		rec.SetRows(int64(len(res.Rows)))
	}
	writeJSON(w, http.StatusOK, map[string]any{"result": resultOf(res), "at": at.UnixMilli(), "cached": false})
}

// boardKey is what makes two tile runs the same answer: where (connection,
// profile, database), what (the bound statement and its values) and how many rows.
func boardKey(connection, profile, database string, b dbc.Bound, limit int) string {
	h := sha256.New()
	fmt.Fprintf(h, "%q %q %q %d %q", connection, profile, database, limit, b.SQL)
	for _, v := range b.Args {
		fmt.Fprintf(h, " %q", fmt.Sprint(v))
	}
	names := make([]string, 0, len(b.Named))
	for k := range b.Named {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		fmt.Fprintf(h, " %q=%q", k, b.Named[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

type boardHit struct {
	res dbc.Result
	at  time.Time
}

// boardResults keeps tile answers for boardTTL, at most boardCached of them
// (the oldest goes first).
type boardResults struct {
	mu sync.Mutex
	m  map[string]boardHit
}

var boardCache = &boardResults{m: map[string]boardHit{}}

func (c *boardResults) get(key string) (boardHit, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.m[key]
	if ok && time.Since(h.at) > boardTTL {
		delete(c.m, key)
		return boardHit{}, false
	}
	return h, ok
}

func (c *boardResults) put(key string, res dbc.Result, at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.m[key]; !ok && len(c.m) >= boardCached {
		oldest, when := "", at
		for k, h := range c.m {
			if h.at.Before(when) {
				oldest, when = k, h.at
			}
		}
		delete(c.m, oldest)
	}
	c.m[key] = boardHit{res: res, at: at}
}
