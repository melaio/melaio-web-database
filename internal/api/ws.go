// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

// API-WS-EVENTS: GET /ws
//
// Only a connection whose Origin matches PUBLIC_URL and whose session cookie
// is valid is accepted (AC4). Each user receives only the events of their own
// operations: the hub is keyed by user id.
func (a *API) wsEvents(w http.ResponseWriter, r *http.Request, s sessionCtx) {
	origin := r.Header.Get("Origin")
	if a.cfg.PublicOrigin() == "" || origin != a.cfg.PublicOrigin() {
		writeError(w, http.StatusForbidden, "origin not allowed")
		return
	}
	// Register before the handshake completes: once the client's Dial returns
	// it may already trigger an operation, and an event published in that
	// window must not be lost.
	client := a.events.Add(s.user.ID)
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		a.events.Remove(s.user.ID, client)
		return
	}
	defer c.CloseNow()
	defer a.events.Remove(s.user.ID, client)
	tracked := a.conns.Track(s.user.ID, func() error {
		return c.Close(websocket.StatusNormalClosure, "closed")
	})
	defer a.conns.Leave(tracked)
	ctx := r.Context()
	go func() {
		for {
			if _, _, err := c.Read(ctx); err != nil {
				client.Close()
				c.CloseNow()
				return
			}
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case <-client.Done():
			return
		case e := <-client.Events():
			msg, err := json.Marshal(e)
			if err != nil {
				continue
			}
			wctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err = c.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
