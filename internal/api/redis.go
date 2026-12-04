// SPDX-License-Identifier: AGPL-3.0-only

// Redis endpoints (driver redis): the key browser, the workbench, INFO and
// Pub/Sub, over the redisc client and a saved connection.

package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/melaio/melaio-web-db/internal/authz"
	"github.com/melaio/melaio-web-db/internal/conn"
	"github.com/melaio/melaio-web-db/internal/redisc"
)

// redisSub is one Pub/Sub listener: its client and tunnel stay open until the
// listener stops.
type redisSub struct {
	user       string
	connection string
	client     *redisc.Client
	tunnel     *conn.Tunnel
	sub        *redisc.Sub
	at         time.Time
}

// API-DB-REDIS-SCAN: POST /api/db/redis/scan
func (a *API) redisScan(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		redisc.ScanReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Browse, "")
	if !ok {
		return
	}
	a.withRedis(w, r, in.Connection, d.Profile, func(ctx context.Context, cl *redisc.Client) error {
		res, err := cl.Scan(ctx, in.ScanReq)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})
}

// API-DB-REDIS-KEY: POST /api/db/redis/key
func (a *API) redisKey(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		redisc.KeyReq
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Browse, "")
	if !ok {
		return
	}
	a.withRedis(w, r, in.Connection, d.Profile, func(ctx context.Context, cl *redisc.Client) error {
		res, err := cl.Key(ctx, in.KeyReq)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})
}

// API-DB-REDIS-INFO: POST /api/db/redis/info
func (a *API) redisInfo(w http.ResponseWriter, r *http.Request, s sessionCtx) {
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
	a.withRedis(w, r, in.Connection, d.Profile, func(ctx context.Context, cl *redisc.Client) error {
		res, err := cl.Info(ctx)
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, res)
		return nil
	})
}

// API-DB-REDIS-CMD: POST /api/db/redis/cmd
func (a *API) redisCmd(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string     `json:"connection"`
		DB         int        `json:"db"`
		Cmds       [][]string `json:"cmds"`
		Bin        [][2]int   `json:"bin"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Write, "")
	if !ok {
		return
	}
	cmds := make([][]string, len(in.Cmds))
	for i, args := range in.Cmds {
		if len(args) == 0 {
			writeError(w, http.StatusBadRequest, "an empty command")
			return
		}
		if why := redisc.Refused(args); why != "" {
			writeError(w, http.StatusBadRequest, why)
			return
		}
		cmds[i] = append([]string(nil), args...)
	}
	for _, b := range in.Bin {
		if b[0] >= 0 && b[0] < len(cmds) && b[1] >= 0 && b[1] < len(cmds[b[0]]) {
			cmds[b[0]][b[1]] = redisc.Unescape(cmds[b[0]][b[1]])
		}
	}
	if len(cmds) == 0 {
		writeJSON(w, http.StatusOK, []redisc.Value{})
		return
	}
	a.withRedis(w, r, in.Connection, d.Profile, func(ctx context.Context, cl *redisc.Client) error {
		vs, err := cl.Tx(ctx, in.DB, cmds)
		if err != nil {
			return err
		}
		out := make([]redisc.Value, len(vs))
		for i, v := range vs {
			out[i] = v.Shown()
		}
		writeJSON(w, http.StatusOK, out)
		return nil
	})
}

// API-DB-REDIS-EXEC: POST /api/db/redis/exec
func (a *API) redisExec(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		DB         int    `json:"db"`
		Text       string `json:"text"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Write, "")
	if !ok {
		return
	}
	a.withRedis(w, r, in.Connection, d.Profile, func(ctx context.Context, cl *redisc.Client) error {
		writeJSON(w, http.StatusOK, cl.Exec(ctx, in.DB, in.Text))
		return nil
	})
}

// API-DB-REDIS-SUBSCRIBE: POST /api/db/redis/subscribe
func (a *API) redisSubscribe(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string   `json:"connection"`
		Channels   []string `json:"channels"`
		Patterns   []string `json:"patterns"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	d, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Browse, "")
	if !ok {
		return
	}
	cl, tunnel, err := a.connections.OpenRedisProfile(r.Context(), in.Connection, d.Profile)
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		a.dbError(w, err)
		return
	}
	sub, err := cl.Subscribe(r.Context(), in.Channels, in.Patterns)
	if err != nil {
		_ = cl.Close()
		if tunnel != nil {
			_ = tunnel.Close()
		}
		a.dbError(w, err)
		return
	}
	id := newRedisSubID()
	a.redisMu.Lock()
	a.redisSubs[id] = &redisSub{user: s.user.ID, connection: in.Connection, client: cl, tunnel: tunnel, sub: sub, at: time.Now()}
	a.redisMu.Unlock()
	writeJSON(w, http.StatusOK, map[string]string{"sub": id})
}

// API-DB-REDIS-MESSAGES: POST /api/db/redis/messages
func (a *API) redisMessages(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Sub        string `json:"sub"`
		After      int64  `json:"after"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if _, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Browse, ""); !ok {
		return
	}
	a.redisMu.Lock()
	e := a.redisSubs[in.Sub]
	if e != nil && (e.user != s.user.ID || e.connection != in.Connection) {
		e = nil
	}
	if e != nil {
		e.at = time.Now()
	}
	a.redisMu.Unlock()
	if e == nil {
		writeJSON(w, http.StatusOK, map[string]any{"messages": []redisc.Message{}, "closed": true, "error": "the listener is gone"})
		return
	}
	msgs, why, done := e.sub.Since(in.After)
	if done {
		a.dropRedisSub(in.Sub, s.user.ID)
	}
	if msgs == nil {
		msgs = []redisc.Message{}
	}
	out := map[string]any{"messages": msgs}
	if why != "" {
		out["error"] = why
	}
	if done {
		out["closed"] = true
	}
	writeJSON(w, http.StatusOK, out)
}

// API-DB-REDIS-UNSUBSCRIBE: POST /api/db/redis/unsubscribe
func (a *API) redisUnsubscribe(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	var in struct {
		Connection string `json:"connection"`
		Sub        string `json:"sub"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Connection != "" {
		if _, ok := a.authorizeConnection(w, r, s, in.Connection, "", authz.Browse, ""); !ok {
			return
		}
	}
	a.dropRedisSub(in.Sub, s.user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// withRedis opens the connection's profile, runs fn and closes both. fn writes
// the response; an error is answered as a database error.
func (a *API) withRedis(w http.ResponseWriter, r *http.Request, connectionID, profile string, fn func(context.Context, *redisc.Client) error) {
	cl, tunnel, err := a.connections.OpenRedisProfile(r.Context(), connectionID, profile)
	if err != nil {
		if tunnel != nil {
			_ = tunnel.Close()
		}
		a.dbError(w, err)
		return
	}
	defer func() {
		_ = cl.Close()
		if tunnel != nil {
			_ = tunnel.Close()
		}
	}()
	if err := fn(r.Context(), cl); err != nil {
		a.dbError(w, err)
	}
}

// newRedisSubID names a listener. Two subscriptions made in the same instant
// must still get different ids: a collision would overwrite the first entry and
// leak its client and tunnel until shutdown.
func newRedisSubID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("sub%d", time.Now().UnixNano())
	}
	return "sub" + hex.EncodeToString(b[:])
}

// dropRedisSub stops a listener this user owns ("" skips the check).
func (a *API) dropRedisSub(id, user string) {
	a.redisMu.Lock()
	e := a.redisSubs[id]
	if e != nil && (user == "" || e.user == user) {
		delete(a.redisSubs, id)
	} else {
		e = nil
	}
	a.redisMu.Unlock()
	if e == nil {
		return
	}
	e.sub.Close()
	_ = e.client.Close()
	if e.tunnel != nil {
		_ = e.tunnel.Close()
	}
}

// sweepRedis stops listeners nobody has read from for fifteen minutes.
func (a *API) sweepRedis(now time.Time) {
	cutoff := now.Add(-15 * time.Minute)
	a.redisMu.Lock()
	var dead []*redisSub
	for id, e := range a.redisSubs {
		if e.at.Before(cutoff) {
			dead = append(dead, e)
			delete(a.redisSubs, id)
		}
	}
	a.redisMu.Unlock()
	for _, e := range dead {
		e.sub.Close()
		_ = e.client.Close()
		if e.tunnel != nil {
			_ = e.tunnel.Close()
		}
	}
}

// closeRedisSubs stops every listener when the server goes down.
func (a *API) closeRedisSubs() {
	a.redisMu.Lock()
	subs := a.redisSubs
	a.redisSubs = map[string]*redisSub{}
	a.redisMu.Unlock()
	for _, e := range subs {
		e.sub.Close()
		_ = e.client.Close()
		if e.tunnel != nil {
			_ = e.tunnel.Close()
		}
	}
}
