// SPDX-License-Identifier: AGPL-3.0-only

package authz

import "sync"

// Opened is one live database session tracked for AC7. Close it when the
// session ends; a role change closes it when its connection and profile are
// no longer granted.
type Opened struct {
	reg                *Sessions
	UserID, Connection string
	Profile            string
	closer             func() error
	closed             bool
}

// Sessions tracks the live database sessions of each user so a role change
// can close the ones it disallows (AC7).
type Sessions struct {
	mu     sync.Mutex
	byUser map[string]map[*Opened]bool
}

// NewSessions builds an empty registry.
func NewSessions() *Sessions {
	return &Sessions{byUser: map[string]map[*Opened]bool{}}
}

// Track records a live session and returns its handle.
func (s *Sessions) Track(userID, connection, profile string, closer func() error) *Opened {
	o := &Opened{reg: s, UserID: userID, Connection: connection, Profile: profile, closer: closer}
	s.mu.Lock()
	if s.byUser[userID] == nil {
		s.byUser[userID] = map[*Opened]bool{}
	}
	s.byUser[userID][o] = true
	s.mu.Unlock()
	return o
}

// Close ends the session if it is still open.
func (o *Opened) Close() error {
	o.reg.mu.Lock()
	if o.closed {
		o.reg.mu.Unlock()
		return nil
	}
	o.closed = true
	delete(o.reg.byUser[o.UserID], o)
	o.reg.mu.Unlock()
	if o.closer != nil {
		return o.closer()
	}
	return nil
}

// CloseDisallowed closes the user's sessions whose (connection, profile) is no
// longer allowed and reports how many it closed.
func (s *Sessions) CloseDisallowed(userID string, allowed func(connection, profile string) bool) int {
	s.mu.Lock()
	var closing []*Opened
	for o := range s.byUser[userID] {
		if !allowed(o.Connection, o.Profile) {
			o.closed = true
			delete(s.byUser[userID], o)
			closing = append(closing, o)
		}
	}
	s.mu.Unlock()
	for _, o := range closing {
		if o.closer != nil {
			_ = o.closer()
		}
	}
	return len(closing)
}
