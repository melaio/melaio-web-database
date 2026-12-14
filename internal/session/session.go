// SPDX-License-Identifier: Apache-2.0

// Package session keeps melaio-web-db's open databases and query-tab sessions.
// Each belongs to one (user, connection, profile), an id used by another user
// is not found, and an unused session closes after the idle time
// (US-DBS1.4.1 AC3).
package session

import (
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/melaio/melaio-web-db/internal/dbc"
)

// ErrNotFound says the session id belongs to another user or is already
// closed (AC3).
var ErrNotFound = errors.New("db session not found")

// Info is what opening a handle reached, answered by API-DB-OPEN.
type Info struct {
	Driver    string   `json:"driver"`
	Version   string   `json:"version"`
	Database  string   `json:"database,omitempty"`
	Via       string   `json:"via,omitempty"`
	Databases []string `json:"databases"`
}

type tab struct {
	lastUsed time.Time
}

// Handle is one open database for a (user, connection, profile). A handle
// with Share set is the one a ref share link holds (US-P4.3.3): it is kept
// apart from its sharer's own, so stopping the link closes it and nothing else.
type Handle struct {
	UserID, Connection, Profile string
	Share                       string // the ref share link holding it; "" for a user's own
	DB                          *dbc.DB
	ReadOnly                    bool
	Info                        Info
	closeFn                     func() error
	lastUsed                    time.Time
	tabs                        map[string]*tab
	closed                      bool
}

// NewHandle builds a handle the registry can keep.
func NewHandle(userID, connection, profile string, db *dbc.DB, readOnly bool, closeFn func() error) *Handle {
	return &Handle{UserID: userID, Connection: connection, Profile: profile, DB: db, ReadOnly: readOnly, closeFn: closeFn, lastUsed: time.Now(), tabs: map[string]*tab{}}
}

func (h *Handle) close() error {
	if h.closed {
		return nil
	}
	h.closed = true
	if h.closeFn != nil {
		return h.closeFn()
	}
	if h.DB != nil {
		return h.DB.Close()
	}
	return nil
}

// Registry owns every open handle of the process.
type Registry struct {
	mu      sync.Mutex
	idle    time.Duration
	handles map[string]*Handle
	owners  map[string]string // query-tab id -> user id
	closed  bool
}

// New builds a registry; a session unused for idle is closed.
func New(idle time.Duration) *Registry {
	if idle <= 0 {
		idle = 15 * time.Minute
	}
	return &Registry{idle: idle, handles: map[string]*Handle{}, owners: map[string]string{}}
}

// Idle is how long an unused session lives.
func (r *Registry) Idle() time.Duration { return r.idle }

func key(userID, connection, profile string) string {
	return userID + "\x00" + connection + "\x00" + profile
}

func shareKey(shareID string) string { return "share\x00" + shareID }

// key is where the registry keeps h: its share's, or its user's.
func (h *Handle) key() string {
	if h.Share != "" {
		return shareKey(h.Share)
	}
	return key(h.UserID, h.Connection, h.Profile)
}

// Owner reports which user a query-tab id belongs to (AC3).
func (r *Registry) Owner(clientID string) (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.owners[clientID]
	return id, ok
}

// Get returns a live handle.
func (r *Registry) Get(userID, connection, profile string) (*Handle, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.handles[key(userID, connection, profile)]
	if h == nil || h.closed {
		return nil, false
	}
	return h, true
}

// Put keeps h; when a live handle already holds the same (user, connection,
// profile), it keeps that one and closes h, so two requests that opened at
// once share a connection.
func (r *Registry) Put(h *Handle) *Handle {
	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		_ = h.close()
		return h
	}
	k := h.key()
	if old := r.handles[k]; old != nil && !old.closed {
		r.mu.Unlock()
		_ = h.close()
		return old
	}
	r.handles[k] = h
	r.mu.Unlock()
	return h
}

// Share returns the live handle a ref share link holds and marks it used.
func (r *Registry) Share(shareID string) (*Handle, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	h := r.handles[shareKey(shareID)]
	if h == nil || h.closed {
		return nil, false
	}
	h.lastUsed = time.Now()
	return h, true
}

// CloseShare closes the handle a ref share link holds and drops it from the
// registry (US-P4.3.3); it reports whether there was one.
func (r *Registry) CloseShare(shareID string) bool {
	r.mu.Lock()
	k := shareKey(shareID)
	h := r.handles[k]
	delete(r.handles, k)
	r.mu.Unlock()
	if h == nil || h.closed {
		return false
	}
	_ = h.close()
	return true
}

// Touch marks a handle used.
func (r *Registry) Touch(userID, connection, profile string) {
	r.mu.Lock()
	if h := r.handles[key(userID, connection, profile)]; h != nil {
		h.lastUsed = time.Now()
	}
	r.mu.Unlock()
}

// Tab registers (or touches) clientID as a query tab of the handle. It is
// ErrNotFound when another user owns that id (AC3).
func (r *Registry) Tab(userID, connection, profile, clientID string) (*Handle, error) {
	if clientID == "" {
		return nil, errors.New("a query tab needs a session id")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, ErrNotFound
	}
	if owner, ok := r.owners[clientID]; ok && owner != userID {
		return nil, ErrNotFound
	}
	h := r.handles[key(userID, connection, profile)]
	if h == nil || h.closed {
		return nil, ErrNotFound
	}
	now := time.Now()
	if h.tabs == nil {
		h.tabs = map[string]*tab{}
	}
	t := h.tabs[clientID]
	if t == nil {
		t = &tab{}
		h.tabs[clientID] = t
	}
	t.lastUsed, h.lastUsed = now, now
	r.owners[clientID] = userID
	return h, nil
}

// EndSession closes a query tab on every profile of the connection. Another
// user's id is ErrNotFound; an unknown id does nothing (AC3).
func (r *Registry) EndSession(userID, connection, clientID string) error {
	r.mu.Lock()
	if owner, ok := r.owners[clientID]; ok && owner != userID {
		r.mu.Unlock()
		return ErrNotFound
	}
	var dbs []*dbc.DB
	for _, h := range r.handles {
		if h.UserID != userID || h.Connection != connection || h.closed {
			continue
		}
		if _, ok := h.tabs[clientID]; ok {
			delete(h.tabs, clientID)
			if h.DB != nil {
				dbs = append(dbs, h.DB)
			}
		}
	}
	r.forgetLocked(clientID)
	r.mu.Unlock()
	for _, db := range dbs {
		db.EndSession(clientID)
	}
	return nil
}

// CloseConnection closes the user's handles on a connection; the handles of
// their ref share links stay open.
func (r *Registry) CloseConnection(userID, connection string) int {
	r.mu.Lock()
	var closing []*Handle
	for k, h := range r.handles {
		if h.UserID == userID && h.Connection == connection && h.Share == "" && !h.closed {
			delete(r.handles, k)
			closing = append(closing, h)
		}
	}
	for _, h := range closing {
		for id := range h.tabs {
			r.forgetLocked(id)
		}
	}
	r.mu.Unlock()
	for _, h := range closing {
		_ = h.close()
	}
	return len(closing)
}

// OpenIDs lists the connections userID has open, sorted; their ref share
// links' handles are not theirs to see open.
func (r *Registry) OpenIDs(userID string) []string {
	r.mu.Lock()
	seen := map[string]bool{}
	for _, h := range r.handles {
		if h.UserID == userID && h.Share == "" && !h.closed {
			seen[h.Connection] = true
		}
	}
	r.mu.Unlock()
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// forgetLocked drops the owner of an id once no handle holds it.
func (r *Registry) forgetLocked(clientID string) {
	for _, h := range r.handles {
		if _, ok := h.tabs[clientID]; ok {
			return
		}
	}
	delete(r.owners, clientID)
}

// Sweep closes the query tabs and handles unused for longer than the idle
// time (AC3) and reports how many sessions it closed.
func (r *Registry) Sweep(now time.Time) int {
	r.mu.Lock()
	var closing []*Handle
	var ending []*dbc.DB
	var endIDs []string
	n := 0
	for k, h := range r.handles {
		if h.closed {
			delete(r.handles, k)
			continue
		}
		if now.Sub(h.lastUsed) >= r.idle {
			delete(r.handles, k)
			closing = append(closing, h)
			n += len(h.tabs)
			for id := range h.tabs {
				r.forgetLocked(id)
			}
			continue
		}
		for id, t := range h.tabs {
			if now.Sub(t.lastUsed) >= r.idle {
				delete(h.tabs, id)
				n++
				if h.DB != nil {
					ending = append(ending, h.DB)
					endIDs = append(endIDs, id)
				}
				r.forgetLocked(id)
			}
		}
	}
	r.mu.Unlock()
	for i, db := range ending {
		db.EndSession(endIDs[i])
	}
	for _, h := range closing {
		_ = h.close()
	}
	return n
}

// CloseAll closes every handle (the server stops).
func (r *Registry) CloseAll() {
	r.mu.Lock()
	r.closed = true
	hs := make([]*Handle, 0, len(r.handles))
	for _, h := range r.handles {
		hs = append(hs, h)
	}
	r.handles = map[string]*Handle{}
	r.owners = map[string]string{}
	r.mu.Unlock()
	for _, h := range hs {
		_ = h.close()
	}
}
