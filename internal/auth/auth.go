// SPDX-License-Identifier: AGPL-3.0-only

// Package auth holds melaio-web-db's account primitives: argon2id password
// hashing, random tokens, the login rate limiter and the live-WebSocket
// registry.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

// Params are argon2id's cost parameters.
type Params struct {
	Memory      uint32
	Time        uint32
	Parallelism uint8
	SaltLength  uint32
	KeyLength   uint32
}

// DefaultParams follow OWASP's argon2id recommendation: 64 MiB, one pass.
var DefaultParams = Params{Memory: 64 * 1024, Time: 1, Parallelism: 2, SaltLength: 16, KeyLength: 32}

// ErrMismatch means the password does not match the hash.
var ErrMismatch = errors.New("auth: password does not match")

// HashPassword returns a PHC argon2id string holding salt and parameters.
func HashPassword(password string) (string, error) { return hashWith(DefaultParams, password) }

func hashWith(p Params, password string) (string, error) {
	salt := make([]byte, p.SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Parallelism, p.KeyLength)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", p.Memory, p.Time, p.Parallelism,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// VerifyPassword returns ErrMismatch when password does not match hash.
func VerifyPassword(password, hash string) error {
	p, salt, key, err := parseHash(hash)
	if err != nil {
		return err
	}
	got := argon2.IDKey([]byte(password), salt, p.Time, p.Memory, p.Parallelism, uint32(len(key)))
	if subtle.ConstantTimeCompare(got, key) != 1 {
		return ErrMismatch
	}
	return nil
}

func parseHash(hash string) (Params, []byte, []byte, error) {
	parts := strings.Split(hash, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != "v=19" {
		return Params{}, nil, nil, errors.New("auth: not an argon2id hash")
	}
	var p Params
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return Params{}, nil, nil, errors.New("auth: bad argon2 parameters")
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return Params{}, nil, nil, errors.New("auth: bad argon2 parameters")
		}
		switch k {
		case "m":
			p.Memory = uint32(n)
		case "t":
			p.Time = uint32(n)
		case "p":
			p.Parallelism = uint8(n)
		}
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return Params{}, nil, nil, errors.New("auth: bad argon2 salt")
	}
	key, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return Params{}, nil, nil, errors.New("auth: bad argon2 key")
	}
	return p, salt, key, nil
}

var (
	dummyOnce sync.Once
	dummy     string
)

// DummyHash is a real hash for a throwaway password. Verifying against it
// makes an unknown email cost as much as a wrong password.
func DummyHash() string {
	dummyOnce.Do(func() { dummy, _ = HashPassword("dummy-password-for-timing") })
	return dummy
}

// NewToken returns a random URL-safe token and its SHA-256 hex digest, which
// is what the store keeps.
func NewToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

// HashToken is the one-way digest a session or invite row stores.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// LoginLimiter counts failed logins per key inside a sliding window.
type LoginLimiter struct {
	Max    int
	Window time.Duration

	mu    sync.Mutex
	fails map[string][]time.Time
}

// NewLoginLimiter allows Max failures per key in Window.
func NewLoginLimiter(max int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{Max: max, Window: window, fails: map[string][]time.Time{}}
}

// Allowed reports whether key may try now; when not, it returns how long
// until the oldest failure leaves the window.
func (l *LoginLimiter) Allowed(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	recent := l.prune(key, now)
	if len(recent) < l.Max {
		return true, 0
	}
	return false, recent[0].Add(l.Window).Sub(now)
}

// Fail records one failed login.
func (l *LoginLimiter) Fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[key] = append(l.prune(key, now), now)
	if len(l.fails) > 10000 {
		for k := range l.fails {
			l.prune(k, now)
		}
	}
}

// Reset forgets key, after a successful login.
func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	delete(l.fails, key)
	l.mu.Unlock()
}

func (l *LoginLimiter) prune(key string, now time.Time) []time.Time {
	cut := now.Add(-l.Window)
	f := l.fails[key]
	i := 0
	for i < len(f) && !f[i].After(cut) {
		i++
	}
	f = f[i:]
	if len(f) == 0 {
		delete(l.fails, key)
	} else {
		l.fails[key] = f
	}
	return f
}

// Conn is one live WebSocket of a user.
type Conn struct {
	userID string
	once   sync.Once
	closer func() error
}

// Close ends the WebSocket once; later calls do nothing.
func (c *Conn) Close() error {
	var err error
	c.once.Do(func() {
		if c.closer != nil {
			err = c.closer()
		}
	})
	return err
}

// Conns tracks the live WebSockets of each user so disabling a user closes
// them at once (US-DBS1.2.1 AC5). The WebSocket handler of US-DBS1.4.1
// tracks connections here and Leaves them when they end.
type Conns struct {
	mu     sync.Mutex
	byUser map[string]map[*Conn]struct{}
}

// NewConns returns an empty registry.
func NewConns() *Conns { return &Conns{byUser: map[string]map[*Conn]struct{}{}} }

// Track registers one live connection of userID.
func (c *Conns) Track(userID string, closer func() error) *Conn {
	conn := &Conn{userID: userID, closer: closer}
	c.mu.Lock()
	if c.byUser == nil {
		c.byUser = map[string]map[*Conn]struct{}{}
	}
	m := c.byUser[userID]
	if m == nil {
		m = map[*Conn]struct{}{}
		c.byUser[userID] = m
	}
	m[conn] = struct{}{}
	c.mu.Unlock()
	return conn
}

// Leave forgets a connection that ended by itself.
func (c *Conns) Leave(conn *Conn) {
	if conn == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.byUser[conn.userID]; m != nil {
		delete(m, conn)
		if len(m) == 0 {
			delete(c.byUser, conn.userID)
		}
	}
}

// CloseUser closes every live connection of userID and reports how many.
func (c *Conns) CloseUser(userID string) int {
	c.mu.Lock()
	m := c.byUser[userID]
	delete(c.byUser, userID)
	c.mu.Unlock()
	for conn := range m {
		_ = conn.Close()
	}
	return len(m)
}
