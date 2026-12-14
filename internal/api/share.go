// SPDX-License-Identifier: Apache-2.0

package api

// Sharing rows of a query result through a link (spec P4). An admin never
// approves a link: one server-wide switch turns the feature on, and the share
// and share_public functions of a role say on which connections a user may
// share (FR-P4.1, US-P4.1.1). The endpoints that create or open a share call
// the guards below before anything else.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/melaio/melaio-web-db/internal/auth"
	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/dbc"
	dbsession "github.com/melaio/melaio-web-db/internal/session"
	"github.com/melaio/melaio-web-db/internal/store"
	"github.com/melaio/melaio-web-db/internal/web"
)

// shareAllowed reports whether userID may share rows of connectionID right
// now: the switch is on and the user's current roles grant share there, or
// share_public for a public link. Creating a share and opening one both ask
// it, so turning the switch off or taking a grant away ends that user's links
// at their next open (AC4).
func (a *API) shareAllowed(ctx context.Context, userID, connectionID string, public bool) (bool, error) {
	on, err := a.st.ShareEnabled(ctx)
	if err != nil || !on {
		return false, err
	}
	perms, err := authz.Permissions(ctx, a.st, userID)
	if err != nil {
		return false, err
	}
	return authz.CanShare(perms, connectionID, public), nil
}

// authorizeShareCreate guards every endpoint that creates a share (AC1, AC2):
// it writes the 403 itself and ok is false when it did.
func (a *API) authorizeShareCreate(w http.ResponseWriter, r *http.Request, s sessionCtx, connectionID string, public bool) bool {
	ok, err := a.shareAllowed(r.Context(), s.user.ID, connectionID, public)
	if err != nil {
		a.internal(w, "check share", err)
		return false
	}
	if !ok {
		fn := authz.Share
		if public {
			fn = authz.SharePublic
		}
		writeJSON(w, http.StatusForbidden, map[string]any{"error": "forbidden", "function": string(fn)})
	}
	return ok
}

// authorizeShareOpen guards every open of a share link: its sharer ownerID
// must still be allowed to share it (AC4). It writes a 404, the answer an
// unknown token gets, so a stopped link does not tell it existed, and ok is
// false when it did.
func (a *API) authorizeShareOpen(w http.ResponseWriter, r *http.Request, ownerID, connectionID string, public bool) bool {
	ok, err := a.shareAllowed(r.Context(), ownerID, connectionID, public)
	if err != nil {
		a.internal(w, "check share", err)
		return false
	}
	if !ok {
		writeError(w, http.StatusNotFound, "share not found")
	}
	return ok
}

// API-SHARE-SETTINGS: GET and PUT /api/share/settings, the server-wide share
// switch. Turning it on or off writes the change into the audit row (AC5).
func (a *API) shareSettings(w http.ResponseWriter, r *http.Request, _ sessionCtx) {
	on, err := a.st.ShareEnabled(r.Context())
	if err != nil {
		a.internal(w, "read share switch", err)
		return
	}
	if r.Method == http.MethodPut {
		var in struct {
			Enabled *bool `json:"enabled"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Enabled == nil {
			writeError(w, http.StatusBadRequest, "enabled is true or false")
			return
		}
		if err := a.st.SetShareEnabled(r.Context(), *in.Enabled); err != nil {
			a.internal(w, "save share switch", err)
			return
		}
		if rec, ok := audit.From(r.Context()); ok {
			rec.SetDB("", "", "", "", fmt.Sprintf("-- share switch: %s -> %s", onOff(on), onOff(*in.Enabled)))
		}
		on = *in.Enabled
	}
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": on})
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// auditShareChange writes into the audit row of a role save or delete how it
// changed the role's share grants (AC5); a change that leaves them alone adds
// nothing.
func auditShareChange(r *http.Request, role string, before, after []store.RoleGrantRow) {
	change := shareChange(before, after)
	if change == "" {
		return
	}
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB("", "", "", "", fmt.Sprintf("-- role %q: share grants %s", role, change))
	}
}

// shareChange lists, per connection, the share and share_public grants after
// has and before had not (+) and the other way round (-), sorted.
func shareChange(before, after []store.RoleGrantRow) string {
	was, now := shareGrants(before), shareGrants(after)
	var parts []string
	for k := range now {
		if !was[k] {
			parts = append(parts, "+"+k)
		}
	}
	for k := range was {
		if !now[k] {
			parts = append(parts, "-"+k)
		}
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func shareGrants(grants []store.RoleGrantRow) map[string]bool {
	out := map[string]bool{}
	for _, g := range grants {
		for _, f := range g.Functions {
			if fn := authz.Function(f); fn == authz.Share || fn == authz.SharePublic {
				out[f+" on "+g.ConnectionID] = true
			}
		}
	}
	return out
}

// Snapshot limits (US-P4.2.1): the rows one snapshot holds and the size of
// the request that carries them (SNAPSHOT_ROWS in web/src/lib/share.ts).
// shareMaskedValue stands for every value of a column blurred in the grid
// (MASKED there).
const (
	shareSnapshotRows  = 1000
	shareSnapshotBytes = 8 << 20
	shareMaskedValue   = "••••••"
)

type shareColumn struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// shareSnapshot is what a snapshot keeps (db_share.body) and what its link
// opens: the columns in the grid's order, the rows in the order picked on
// screen (each value as the browser sent it), and the blurred columns, whose
// values are shareMaskedValue.
type shareSnapshot struct {
	Columns []shareColumn       `json:"columns"`
	Rows    [][]json.RawMessage `json:"rows"`
	Masked  []string            `json:"masked"`
}

// shareableDriver: rows of a SQL query result can be shared; the other
// engines are out of the spec's scope.
func shareableDriver(driver string) bool {
	switch driver {
	case dbc.Postgres, dbc.MySQL, dbc.SQLite, dbc.ClickHouse:
		return true
	}
	return false
}

func visibility(public bool) string {
	if public {
		return "public"
	}
	return "private"
}

// API-SHARE-CREATE: POST /api/shares — a snapshot link of rows the user
// picked in a query result (US-P4.2.1). The guard of US-P4.1.1 comes first; a
// blurred column's values are replaced here too, so the server never keeps
// them (AC3), and a snapshot holds shareSnapshotRows rows at most (AC4).
// kind "ref" makes a live ref link of a query instead (US-P4.3.1,
// shareCreateRef).
func (a *API) shareCreate(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Kind       string `json:"kind"`
		Public     bool   `json:"public"`
		SQL        string   `json:"sql"`       // a ref link: the query it runs,
		Database   string   `json:"database"`  // the database it runs in,
		Confirmed  bool     `json:"confirmed"` // and the sharer's yes to refWarning
		Keep       []string `json:"keep"`      // the columns it shows (none: all of them)
		shareSnapshot
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, shareSnapshotBytes)).Decode(&in); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]any{
				"error": fmt.Sprintf("a snapshot holds %d rows and %d MB at most", shareSnapshotRows, shareSnapshotBytes>>20), "max": shareSnapshotRows})
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if in.Kind == "ref" {
		a.shareCreateRef(w, r, s, in.Connection, in.Database, in.SQL, in.Masked, in.Keep, in.Public, in.Confirmed)
		return
	}
	ctx := r.Context()
	if rec, ok := audit.From(ctx); ok {
		rec.SetDB(in.Connection, "", string(authz.Share), "", fmt.Sprintf("-- share snapshot: %d rows, %s link", len(in.Rows), visibility(in.Public)))
	}
	if in.Kind != "snapshot" {
		writeError(w, http.StatusBadRequest, `kind is "snapshot" or "ref"`)
		return
	}
	if !a.authorizeShareCreate(w, r, s, in.Connection, in.Public) {
		return
	}
	row, ok := a.connectionRow(w, r, in.Connection)
	if !ok {
		return
	}
	if !shareableDriver(row.Driver) {
		writeError(w, http.StatusBadRequest, "only rows of a SQL query result can be shared")
		return
	}
	switch {
	case len(in.Rows) == 0:
		writeError(w, http.StatusBadRequest, "pick at least one row to share")
		return
	case len(in.Rows) > shareSnapshotRows:
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": fmt.Sprintf("a snapshot holds %d rows at most; %d were picked", shareSnapshotRows, len(in.Rows)), "max": shareSnapshotRows})
		return
	case len(in.Columns) == 0:
		writeError(w, http.StatusBadRequest, "the snapshot has no columns")
		return
	}
	if err := maskSnapshot(&in.shareSnapshot); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	body, err := json.Marshal(in.shareSnapshot)
	if err != nil {
		a.internal(w, "write snapshot", err)
		return
	}
	token, hash, err := auth.NewToken()
	if err != nil {
		a.internal(w, "share token", err)
		return
	}
	sh, err := a.st.CreateShare(ctx, hash, store.Share{
		OwnerID: s.user.ID, ConnectionID: in.Connection, Kind: "snapshot", Public: in.Public, Body: string(body), Rows: len(in.Rows),
	})
	if err != nil {
		a.internal(w, "save share", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": sh.ID, "token": token, "path": "/share/" + token, "kind": sh.Kind, "public": sh.Public, "rows": sh.Rows, "max": shareSnapshotRows,
	})
}

// maskSnapshot checks that every row is as wide as the columns and puts
// shareMaskedValue in each cell of a masked column, whatever the browser sent
// there, so a blurred value is never kept (AC3).
func maskSnapshot(s *shareSnapshot) error {
	hide := make(map[string]bool, len(s.Masked))
	for _, name := range s.Masked {
		hide[name] = true
	}
	known := make(map[string]bool, len(s.Columns))
	cols := make([]bool, len(s.Columns))
	for j, c := range s.Columns {
		cols[j] = hide[c.Name]
		known[c.Name] = true
	}
	for name := range hide {
		if !known[name] {
			return fmt.Errorf("masked column %q is not one of the snapshot's columns", name)
		}
	}
	dots, err := json.Marshal(shareMaskedValue)
	if err != nil {
		return err
	}
	for i, row := range s.Rows {
		if len(row) != len(s.Columns) {
			return fmt.Errorf("row %d has %d values for %d columns", i+1, len(row), len(s.Columns))
		}
		for j := range row {
			if cols[j] {
				row[j] = dots
			}
		}
	}
	if s.Masked == nil {
		s.Masked = []string{}
	}
	return nil
}

// Ref links (US-P4.3.1): no rows are kept. A ref link holds one statement that
// only reads, locked with its hash; each open runs it again on the sharer's
// connection, on a read-only profile their grants give them.

// refWarning is what the sharer confirms before a ref link is made (AC1);
// REF_WARNING in web/src/lib/share.ts says the same.
const refWarning = "Anyone with this link runs this query with your permissions, on your read-only profile, each time they open it."

// noReadOnlyProfile says why no ref link can be made where the sharer's grants
// give no read-only profile (AC2).
const noReadOnlyProfile = "a ref link runs only on a read-only profile, and your grants on this connection give none: ask an admin for one"

// shareRef is what a ref link keeps (db_share.body): the locked SQL and its
// hash, the database it runs in, the columns blurred when it was shared, and
// the columns the sharer picked to show (none: all of them).
type shareRef struct {
	SQL      string   `json:"sql"`
	Hash     string   `json:"hash"`
	Database string   `json:"database,omitempty"`
	Masked   []string `json:"masked"`
	Keep     []string `json:"keep,omitempty"`
}

func sqlHash(sql string) string {
	sum := sha256.Sum256([]byte(sql))
	return hex.EncodeToString(sum[:])
}

// refSQLProblem says why sql can't be a ref link (AC3): it is one statement
// that only reads, with no :name parameters (the ref page has no box for
// them). reason is "read_only" for a statement that writes or changes the
// schema, "sql" otherwise; both are empty when it can be one.
func refSQLProblem(sql, driver string) (reason, msg string) {
	sts := dbc.Classify(sql, driver)
	for _, st := range sts {
		if st.Risk == dbc.RiskWrite || st.Risk == dbc.RiskDDL {
			return "read_only", fmt.Sprintf("a ref link runs a query that only reads: this one has a %s statement", st.Risk)
		}
	}
	switch {
	case len(sts) == 0:
		return "sql", "a ref link needs the query it runs"
	case len(sts) > 1:
		return "sql", "a ref link runs one statement"
	case sts[0].Risk != dbc.RiskRead:
		return "read_only", "a ref link runs a statement that only reads"
	case len(dbc.Params(sql, driver)) > 0:
		return "sql", "a ref link has no parameters: write their values in the query"
	}
	return "", ""
}

// refProfile is the read-only profile userID's grants give for a query on the
// connection's database; ok is false when they give none (AC2).
func (a *API) refProfile(ctx context.Context, userID string, row store.ConnectionRow, dbName string) (authz.Decision, bool, error) {
	perms, err := authz.Permissions(ctx, a.st, userID)
	if err != nil {
		return authz.Decision{}, false, err
	}
	d, ok := authz.Choose(perms, row.ID, dbName, authz.Query, profileInfos(row))
	return d, ok && d.ReadOnly, nil
}

// shareCreateRef is API-SHARE-CREATE for a live ref link (US-P4.3.1): the
// sharer confirmed refWarning (AC1), the SQL only reads (AC3) and their grants
// give a read-only profile (AC2). The SQL is kept with its hash; no row is.
func (a *API) shareCreateRef(w http.ResponseWriter, r *http.Request, s sessionCtx, connection, database, sql string, masked, keep []string, public, confirmed bool) {
	ctx := r.Context()
	rec, recOK := audit.From(ctx)
	if recOK {
		rec.SetDB(connection, database, string(authz.Share), "", fmt.Sprintf("-- share ref: %s link\n%s", visibility(public), sql))
	}
	if !confirmed {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "confirm the warning first: " + refWarning, "reason": "confirm", "warning": refWarning})
		return
	}
	if !a.authorizeShareCreate(w, r, s, connection, public) {
		return
	}
	row, ok := a.connectionRow(w, r, connection)
	if !ok {
		return
	}
	if !shareableDriver(row.Driver) {
		writeError(w, http.StatusBadRequest, "only a SQL query can be shared")
		return
	}
	if reason, msg := refSQLProblem(sql, row.Driver); reason != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": msg, "reason": reason})
		return
	}
	d, ok, err := a.refProfile(ctx, s.user.ID, row, authDatabase(row.Driver, database, "", row.Database))
	if err != nil {
		a.internal(w, "read permissions", err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": noReadOnlyProfile, "reason": "no_read_only_profile"})
		return
	}
	if recOK {
		rec.SetProfile(d.Profile)
	}
	if masked == nil {
		masked = []string{}
	}
	hash := sqlHash(sql)
	body, err := json.Marshal(shareRef{SQL: sql, Hash: hash, Database: database, Masked: masked, Keep: keep})
	if err != nil {
		a.internal(w, "write ref share", err)
		return
	}
	token, tokenHash, err := auth.NewToken()
	if err != nil {
		a.internal(w, "share token", err)
		return
	}
	sh, err := a.st.CreateShare(ctx, tokenHash, store.Share{
		OwnerID: s.user.ID, ConnectionID: connection, Kind: "ref", Public: public, Body: string(body),
	})
	if err != nil {
		a.internal(w, "save share", err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"id": sh.ID, "token": token, "path": "/share/" + token, "kind": sh.Kind, "public": sh.Public, "rows": 0, "hash": hash,
	})
}

// Ref link limits (US-P4.3.2). A ref link's result is kept refCacheTTL, so a
// link opened again and again reaches the database once in that time (AC2).
// One IP opens ref links refOpensPerIP times in refOpenWindow, then gets 429
// until the window lets it in again (AC4); that is above the 100 opens a
// minute AC2 lets one viewer make. A result holds shareSnapshotRows rows at
// most (AC3).
const (
	refCacheTTL   = time.Minute
	refOpensPerIP = 120
	refOpenWindow = time.Minute
)

// refRuns is what the opens of ref links share: the clock (a test moves it),
// the per-IP open limiter and the cached results.
type refRuns struct {
	now     func() time.Time
	limiter *auth.LoginLimiter // counts opens, not failed logins: the same sliding window
	ran     atomic.Int64       // queries sent to a database, which the tests read
	mu      sync.Mutex
	cache   map[string]*refResult
}

// refResult is one cached ref result. Its mutex is held while the query runs,
// so opens that come meanwhile wait for that run instead of running it again.
type refResult struct {
	mu   sync.Mutex
	at   time.Time
	snap shareSnapshot
	more bool
}

func newRefRuns() *refRuns {
	return &refRuns{now: time.Now, limiter: auth.NewLoginLimiter(refOpensPerIP, refOpenWindow), cache: map[string]*refResult{}}
}

// allow counts one open from ip at now. An ip over its limit is not counted,
// and wait says how long until the window lets it in.
func (c *refRuns) allow(ip string, now time.Time) (bool, time.Duration) {
	if ok, wait := c.limiter.Allowed(ip, now); !ok {
		return false, wait
	}
	c.limiter.Fail(ip, now)
	return true, 0
}

// result is key's cached result, made empty when missing. Results older than
// refCacheTTL that no open is filling are dropped on the way.
func (c *refRuns) result(key string, now time.Time) *refResult {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, e := range c.cache {
		if k != key && e.mu.TryLock() {
			if now.Sub(e.at) >= refCacheTTL {
				delete(c.cache, k)
			}
			e.mu.Unlock()
		}
	}
	e := c.cache[key]
	if e == nil {
		e = &refResult{}
		c.cache[key] = e
	}
	return e
}

// forget drops the cached results of a stopped share (US-P4.3.3).
func (c *refRuns) forget(shareID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.cache {
		if strings.HasPrefix(k, shareID+"\x00") {
			delete(c.cache, k)
		}
	}
}

// sharerLabel names a sharer in an audit row: their email and id.
func (a *API) sharerLabel(ctx context.Context, id string) string {
	u, err := a.st.UserByID(ctx, id)
	if err != nil || u.Email == "" {
		return id
	}
	return u.Email + " (" + id + ")"
}

// shareRunRef answers API-SHARE-OPEN for a ref link: it runs the SQL the link
// keeps, once it matches its hash, on the sharer's read-only profile. Nothing
// the request carries (query string, body) reaches the query (US-P4.3.1 AC4).
// Each open first counts against the viewer's IP (US-P4.3.2 AC4), then checks
// the sharer's grants again before any cached result is used (AC1). A result
// younger than refCacheTTL is answered again with the time it was fetched
// (AC2); it holds the row cap at most and says when it was cut (AC3). The
// audit row of a run names the sharer and the share; the router adds the
// viewer's IP (AC5).
func (a *API) shareRunRef(w http.ResponseWriter, r *http.Request, sh store.Share) {
	ctx := r.Context()
	if ok, wait := a.refs.allow(web.ClientIP(r).String(), a.refs.now()); !ok {
		if wait < time.Second {
			wait = time.Second
		}
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds()+0.5)))
		writeError(w, http.StatusTooManyRequests, "share links were opened too often from your address: try again later")
		return
	}
	var ref shareRef
	if err := json.Unmarshal([]byte(sh.Body), &ref); err != nil {
		a.internal(w, "read ref share", err)
		return
	}
	if ref.SQL == "" || sqlHash(ref.SQL) != ref.Hash {
		a.internal(w, "read ref share", errors.New("the kept SQL does not match its hash"))
		return
	}
	row, ok := a.connectionRow(w, r, sh.ConnectionID)
	if !ok {
		return
	}
	dbName := authDatabase(row.Driver, ref.Database, "", row.Database)
	head := fmt.Sprintf("-- share ref %s by %s", sh.ID, a.sharerLabel(ctx, sh.OwnerID))
	rec, recOK := audit.From(ctx)
	if recOK {
		rec.SetDB(sh.ConnectionID, dbName, string(authz.Query), "", head+"\n"+ref.SQL)
	}
	if reason, msg := refSQLProblem(ref.SQL, row.Driver); reason != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	// The sharer's grants now, before the cache: a grant taken away ends the
	// link at once, and no query runs (AC1).
	d, ok, err := a.refProfile(ctx, sh.OwnerID, row, dbName)
	if err != nil {
		a.internal(w, "read permissions", err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "share not found")
		return
	}
	if recOK {
		rec.SetProfile(d.Profile)
	}
	limit := a.rowLimit(shareSnapshotRows, shareSnapshotRows)
	res := a.refs.result(strings.Join([]string{sh.ID, ref.Hash, d.Profile, ref.Database}, "\x00"), a.refs.now())
	res.mu.Lock()
	defer res.mu.Unlock()
	now := a.refs.now()
	cached := !res.at.IsZero() && now.Sub(res.at) < refCacheTTL
	if cached {
		if recOK {
			rec.SetDB(sh.ConnectionID, dbName, string(authz.Query), d.Profile,
				fmt.Sprintf("%s: the result fetched at %s, no query run", head, res.at.UTC().Format(time.RFC3339)))
		}
	} else {
		snap, more, ok := a.runRef(w, r, sh, row, ref, d.Profile, limit)
		if !ok {
			return
		}
		res.at, res.snap, res.more = now, snap, more
	}
	if recOK {
		rec.SetRows(int64(len(res.snap.Rows)))
	}
	if err := a.st.TouchShare(ctx, sh.ID, time.Now().UnixMilli()); err != nil {
		slog.Warn("share: record the open", "err", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"kind": sh.Kind, "public": sh.Public, "createdAt": sh.CreatedAt, "at": res.at.UnixMilli(), "cached": cached,
		"truncated": res.more, "max": limit,
		"columns": res.snap.Columns, "rows": res.snap.Rows, "masked": res.snap.Masked,
	})
}

// runRef sends a ref link's SQL to the database on the sharer's profile, for
// limit rows at most; more is true when the query gave more (AC3). It writes
// the error itself, and ok is false when it did.
func (a *API) runRef(w http.ResponseWriter, r *http.Request, sh store.Share, row store.ConnectionRow, ref shareRef, profile string, limit int) (snap shareSnapshot, more, ok bool) {
	ctx := r.Context()
	bound, err := dbc.Bind(ref.SQL, row.Driver, nil)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return snap, false, false
	}
	h, ok := a.openRefDB(w, r, sh, profile)
	if !ok {
		return snap, false, false
	}
	db, err := h.DB.At(ctx, ref.Database)
	if err != nil {
		a.dbError(w, err)
		return snap, false, false
	}
	schema := ""
	if row.Driver == dbc.MySQL || row.Driver == dbc.ClickHouse {
		schema = ref.Database
	}
	a.refs.ran.Add(1)
	res, err := db.RunBound(ctx, schema, bound, limit)
	if err != nil {
		a.dbError(w, err)
		return snap, false, false
	}
	if res.Error != "" {
		writeError(w, http.StatusBadGateway, "the query failed: "+res.Error)
		return snap, false, false
	}
	snap, err = refSnapshot(res, ref.Masked, ref.Keep)
	if err != nil {
		a.internal(w, "read ref result", err)
		return snap, false, false
	}
	return snap, res.More, true
}

// openRefDB is the database handle a ref link holds (US-P4.3.3): its own,
// kept under the share's id apart from the sharer's Database tabs, so Stop
// share closes it and nothing of theirs (AC2). A profile the sharer's grants
// no longer pick is closed and the one they pick now opened. It writes the
// error itself, and ok is false when it did.
func (a *API) openRefDB(w http.ResponseWriter, r *http.Request, sh store.Share, profile string) (*dbsession.Handle, bool) {
	if h, ok := a.db.Share(sh.ID); ok {
		if h.Profile == profile {
			return h, true
		}
		a.db.CloseShare(sh.ID)
	}
	h, ok := a.newHandle(w, r, sh.OwnerID, sh.ConnectionID, profile, true)
	if !ok {
		return nil, false
	}
	h.Share = sh.ID
	h = a.db.Put(h)
	// A Stop share that came while this one opened: the link is gone, so is
	// the handle it would hold (AC1, AC2).
	if _, err := a.st.ShareByToken(r.Context(), auth.HashToken(r.PathValue("token"))); errors.Is(err, store.ErrNotFound) {
		a.db.CloseShare(sh.ID)
		writeError(w, http.StatusNotFound, "share not found")
		return nil, false
	}
	return h, true
}

// refSnapshot is a ref link's result as the share page reads it: only the
// columns the sharer picked (keep; none: all of them, and a picked column the
// query no longer gives is left out, never replaced by the others), a column
// blurred when it was shared still masked (a blurred column the query no
// longer gives is left out).
func refSnapshot(res dbc.Result, masked, keep []string) (shareSnapshot, error) {
	cols := make([]int, 0, len(res.Columns))
	if len(keep) == 0 {
		for j := range res.Columns {
			cols = append(cols, j)
		}
	} else {
		want := make(map[string]bool, len(keep))
		for _, name := range keep {
			want[name] = true
		}
		for j, c := range res.Columns {
			if want[c.Name] {
				cols = append(cols, j)
			}
		}
	}
	s := shareSnapshot{Columns: make([]shareColumn, len(cols)), Rows: make([][]json.RawMessage, len(res.Rows)), Masked: []string{}}
	known := make(map[string]bool, len(cols))
	for k, j := range cols {
		c := res.Columns[j]
		s.Columns[k] = shareColumn{Name: c.Name, Type: c.Type}
		known[c.Name] = true
	}
	for _, name := range masked {
		if known[name] {
			s.Masked = append(s.Masked, name)
		}
	}
	for i, row := range res.Rows {
		s.Rows[i] = make([]json.RawMessage, len(cols))
		for k, j := range cols {
			var v any
			if j < len(row) {
				v = row[j]
			}
			b, err := json.Marshal(v)
			if err != nil {
				return s, err
			}
			s.Rows[i][k] = b
		}
	}
	return s, maskSnapshot(&s)
}

// sharePageStatus answers the share page, SCR-DBW-SHARE (/share/<token>), as
// web.Server.SetShareCheck asks (US-P4.2.2): a token no share has and one
// whose sharer may no longer share it are both not found, signed in or not
// (AC4); a private link without a session needs sign-in (AC1).
func (a *API) sharePageStatus(r *http.Request, token string) int {
	ctx := r.Context()
	sh, err := a.st.ShareByToken(ctx, auth.HashToken(token))
	if errors.Is(err, store.ErrNotFound) {
		return http.StatusNotFound
	}
	if err != nil {
		slog.Error("share page: read share", "err", err)
		return http.StatusInternalServerError
	}
	ok, err := a.shareAllowed(ctx, sh.OwnerID, sh.ConnectionID, sh.Public)
	if err != nil {
		slog.Error("share page: check share", "err", err)
		return http.StatusInternalServerError
	}
	if !ok {
		return http.StatusNotFound
	}
	if _, signed := a.authenticate(r); !signed && !sh.Public {
		return http.StatusUnauthorized
	}
	return http.StatusOK
}

// API-SHARE-OPEN: GET /api/shares/{token} — the rows a share link opens. A
// token that opens nothing and one whose sharer may no longer share it get the
// same 404, signed in or not (US-P4.1.1 AC4, US-P4.2.2 AC4); a private link
// then needs a signed-in account, and the share page sends a signed-out
// visitor to the login page (US-P4.2.2 AC1). The snapshot is read from the
// store, so it outlives a restart (US-P4.2.1 AC5). A ref link runs its locked
// SQL again instead (shareRunRef, US-P4.3.1).
func (a *API) shareOpen(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sh, err := a.st.ShareByToken(ctx, auth.HashToken(r.PathValue("token")))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "share not found")
		return
	}
	if err != nil {
		a.internal(w, "read share", err)
		return
	}
	if !a.authorizeShareOpen(w, r, sh.OwnerID, sh.ConnectionID, sh.Public) {
		return
	}
	if s, ok := a.authenticate(r); ok {
		auditUser(r, s.user)
	} else if !sh.Public {
		writeError(w, http.StatusUnauthorized, "sign in to open this link")
		return
	}
	if sh.Kind == "ref" {
		a.shareRunRef(w, r, sh)
		return
	}
	var snap shareSnapshot
	if err := json.Unmarshal([]byte(sh.Body), &snap); err != nil {
		a.internal(w, "read share", err)
		return
	}
	if err := a.st.TouchShare(ctx, sh.ID, time.Now().UnixMilli()); err != nil {
		slog.Warn("share: record the open", "err", err)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{
		"kind": sh.Kind, "public": sh.Public, "createdAt": sh.CreatedAt,
		"columns": snap.Columns, "rows": snap.Rows, "masked": snap.Masked,
	})
}

// myShare is one line of API-SHARE-LIST. It has no link: only the hash of a
// share's token is kept.
type myShare struct {
	ID             string `json:"id"`
	Kind           string `json:"kind"`
	Public         bool   `json:"public"`
	Visibility     string `json:"visibility"`
	Connection     string `json:"connection"`
	ConnectionName string `json:"connectionName"`
	Rows           int    `json:"rows"`
	CreatedAt      int64  `json:"createdAt"`
	OpenedAt       int64  `json:"openedAt"` // 0: never opened
}

// API-SHARE-LIST: GET /api/shares — the signed-in account's own share links,
// newest first, each with its kind, visibility, connection and when it was
// last opened (US-P4.2.3 AC1). Nobody else's shares are in it.
func (a *API) shareList(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	list, err := a.st.SharesByOwner(r.Context(), s.user.ID)
	if err != nil {
		a.internal(w, "list shares", err)
		return
	}
	out := make([]myShare, 0, len(list))
	for _, sh := range list {
		out = append(out, myShare{
			ID: sh.ID, Kind: sh.Kind, Public: sh.Public, Visibility: visibility(sh.Public),
			Connection: sh.ConnectionID, ConnectionName: sh.ConnectionName,
			Rows: sh.Rows, CreatedAt: sh.CreatedAt, OpenedAt: sh.OpenedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

// API-SHARE-DELETE: DELETE /api/shares/{id} — the sharer removes one of their
// own links (US-P4.2.3). A snapshot's rows leave the server with it, so its
// link answers the 404 of an unknown token from then on (AC2); sharing the
// same rows again makes a new token (AC3). No share grant is needed: a sharer
// can always end their link. Another account's share is not found. Stop on a
// ref link also closes the database handle the link holds and drops its
// cached result, so its connection leaves the session registry and the next
// open is the 404 of an unknown token (US-P4.3.3).
func (a *API) shareDelete(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	id := r.PathValue("id")
	if rec, ok := audit.From(r.Context()); ok {
		rec.SetDB("", "", string(authz.Share), "", "-- remove share "+id)
	}
	if err := a.st.DeleteShare(r.Context(), s.user.ID, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "no share of yours has that id")
			return
		}
		a.internal(w, "remove share", err)
		return
	}
	a.db.CloseShare(id)
	a.refs.forget(id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
