// SPDX-License-Identifier: AGPL-3.0-only

// Package ws carries melaio-web-db's live events to the browser: one hub, and
// each user receives only the events of their own operations
// (US-DBS1.4.1 AC4).
package ws

import "sync"

// Event is one message on /ws.
type Event struct {
	Type       string         `json:"type"`
	APIID      string         `json:"apiId,omitempty"`
	Connection string         `json:"connection,omitempty"`
	Session    string         `json:"session,omitempty"`
	State      string         `json:"state,omitempty"`
	At         int64          `json:"at"`
	Data       map[string]any `json:"data,omitempty"`
}

// Client is one live connection's event queue.
type Client struct {
	send chan Event
	done chan struct{}
	once sync.Once
}

// Events is the queue the handler writes to the browser.
func (c *Client) Events() <-chan Event { return c.send }

// Done is closed when the client is removed or its connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close ends the client once.
func (c *Client) Close() { c.once.Do(func() { close(c.done) }) }

// Hub fans events out to the connections of each user.
type Hub struct {
	mu     sync.Mutex
	byUser map[string]map[*Client]struct{}
}

// NewHub builds an empty hub.
func NewHub() *Hub { return &Hub{byUser: map[string]map[*Client]struct{}{}} }

// Add registers one live connection of userID.
func (h *Hub) Add(userID string) *Client {
	c := &Client{send: make(chan Event, 32), done: make(chan struct{})}
	h.mu.Lock()
	if h.byUser == nil {
		h.byUser = map[string]map[*Client]struct{}{}
	}
	m := h.byUser[userID]
	if m == nil {
		m = map[*Client]struct{}{}
		h.byUser[userID] = m
	}
	m[c] = struct{}{}
	h.mu.Unlock()
	return c
}

// Remove forgets a connection that ended.
func (h *Hub) Remove(userID string, c *Client) {
	h.mu.Lock()
	if m := h.byUser[userID]; m != nil {
		delete(m, c)
		if len(m) == 0 {
			delete(h.byUser, userID)
		}
	}
	h.mu.Unlock()
	c.Close()
}

// Publish sends e to every connection of userID and reports how many took it.
// A full queue is skipped: a slow browser never holds an operation up.
func (h *Hub) Publish(userID string, e Event) int {
	h.mu.Lock()
	cs := make([]*Client, 0, len(h.byUser[userID]))
	for c := range h.byUser[userID] {
		cs = append(cs, c)
	}
	h.mu.Unlock()
	n := 0
	for _, c := range cs {
		select {
		case c.send <- e:
			n++
		default:
		}
	}
	return n
}
