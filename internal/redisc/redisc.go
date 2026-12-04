// Package redisc is the Database tool's Redis client: RESP over TCP (TLS with
// tls=true), AUTH and SELECT, commands one at a time or pipelined on one
// shared connection, and Pub/Sub on connections of their own. One server:
// no cluster, no sentinel.
package redisc

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"
)

// Spec is how to reach a server.
type Spec struct {
	Host     string
	Port     int
	User     string // a Redis 6 ACL user ("" = default)
	Password string
	DB       int // the database the connection starts in
	// Params: name=value joined by & — tls=true, insecure=true (the
	// certificate isn't checked), servername=… (the name it's for),
	// dial_timeout=15s (how long reaching the server may take).
	Params string
	// Dial opens the connection (nil: a net.Dialer) — Settings › Network's pool (US-P44.3.4).
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

// Kinds of replies.
const (
	KStr    = "str"    // a bulk string
	KStatus = "status" // +OK (and RESP3 doubles and big numbers)
	KInt    = "int"
	KNil    = "nil"
	KErr    = "err"
	KArr    = "arr" // arrays, sets, and maps as key, value, key, value…
)

// Value is a reply. Error replies are values too (Kind "err"): a command the
// server refused isn't a broken connection.
type Value struct {
	Kind string  `json:"k"`
	Str  string  `json:"s,omitempty"`
	Int  int64   `json:"i,omitempty"`
	Arr  []Value `json:"a,omitempty"`
	// Bin: Str isn't UTF-8 and is shown escaped (see Escape).
	Bin bool `json:"bin,omitempty"`
}

// Shown is v fit for JSON: strings that aren't UTF-8 escaped.
func (v Value) Shown() Value {
	switch v.Kind {
	case KArr:
		a := make([]Value, len(v.Arr))
		for i := range v.Arr {
			a[i] = v.Arr[i].Shown()
		}
		v.Arr = a
	default:
		v.Str, v.Bin = Shown(v.Str)
	}
	return v
}

// Shown is s as text: itself when it's UTF-8, else escaped (and true).
func Shown(s string) (string, bool) {
	if utf8.ValidString(s) {
		return s, false
	}
	return Escape(s), true
}

// Escape writes the bytes of s that aren't UTF-8 as \xNN, and \ as \\, so a
// binary key or value can travel as text.
func Escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r == '\\':
			b.WriteString(`\\`)
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// Unescape turns what Escape wrote back into its bytes.
func Unescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			if s[i+1] == '\\' {
				b.WriteByte('\\')
				i++
				continue
			}
			if s[i+1] == 'x' && i+4 <= len(s) {
				if n, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
					b.WriteByte(byte(n))
					i += 3
					continue
				}
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// callTimeout bounds a call that has no deadline of its own (a blocking
// BLPOP 0 from the workbench gives up then).
const callTimeout = 60 * time.Second

type conn struct {
	nc net.Conn
	r  *bufio.Reader
	w  *bufio.Writer
	db int // the database it's in
}

func on(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on", "required":
		return true
	}
	return false
}

// dialTimeout: the dial_timeout parameter — a duration ("20s") or seconds ("20"); 15 s when it isn't set.
func dialTimeout(v string) (time.Duration, error) {
	if v = strings.TrimSpace(v); v == "" {
		return 15 * time.Second, nil
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second, nil
	}
	if d, err := time.ParseDuration(v); err == nil && d > 0 {
		return d, nil
	}
	return 0, fmt.Errorf("dial_timeout should be a duration (20s) or seconds, not %q", v)
}

// dial connects, signs in and selects s.DB.
func dial(ctx context.Context, s Spec) (*conn, error) {
	q, err := url.ParseQuery(s.Params)
	if err != nil {
		return nil, fmt.Errorf("the connection parameters: %w", err)
	}
	host, port := s.Host, s.Port
	if host == "" {
		host = "localhost"
	}
	if port == 0 {
		port = 6379
	}
	timeout, err := dialTimeout(q.Get("dial_timeout"))
	if err != nil {
		return nil, err
	}
	dialFn := s.Dial
	if dialFn == nil {
		dialFn = (&net.Dialer{KeepAlive: 30 * time.Second}).DialContext
	}
	dctx, cancel := context.WithTimeout(ctx, timeout)
	nc, err := dialFn(dctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	cancel()
	if err != nil {
		return nil, err
	}
	if on(q.Get("tls")) || on(q.Get("ssl")) {
		name := q.Get("servername")
		if name == "" {
			name = host
		}
		tc := tls.Client(nc, &tls.Config{ServerName: name, InsecureSkipVerify: on(q.Get("insecure"))}) //nolint:gosec // only with insecure=true
		hctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := tc.HandshakeContext(hctx)
		cancel()
		if err != nil {
			nc.Close()
			return nil, fmt.Errorf("TLS: %w", err)
		}
		nc = tc
	}
	c := &conn{nc: nc, r: bufio.NewReaderSize(nc, 64<<10), w: bufio.NewWriterSize(nc, 32<<10)}
	var hello [][]string
	if s.Password != "" {
		if s.User != "" {
			hello = append(hello, []string{"AUTH", s.User, s.Password})
		} else {
			hello = append(hello, []string{"AUTH", s.Password})
		}
	}
	hello = append(hello, []string{"PING"}, []string{"CLIENT", "SETNAME", "melaio"})
	if s.DB != 0 {
		hello = append(hello, []string{"SELECT", strconv.Itoa(s.DB)})
	}
	vs, err := c.pipe(ctx, hello)
	if err != nil {
		nc.Close()
		return nil, err
	}
	for i, v := range vs {
		if v.Kind != KErr || hello[i][0] == "CLIENT" { // a name refused (a renamed command, an ACL): no matter
			continue
		}
		nc.Close()
		switch hello[i][0] {
		case "AUTH":
			return nil, fmt.Errorf("signing in: %s", v.Str)
		case "SELECT":
			return nil, fmt.Errorf("SELECT %d: %s", s.DB, v.Str)
		}
		return nil, errors.New(v.Str) // PING: NOAUTH — the server wants a password
	}
	c.db = s.DB
	return c, nil
}

// pipe sends cmds at once and reads their replies, within ctx (and callTimeout).
func (c *conn) pipe(ctx context.Context, cmds [][]string) ([]Value, error) {
	dl := time.Now().Add(callTimeout)
	if d, ok := ctx.Deadline(); ok && d.Before(dl) {
		dl = d
	}
	_ = c.nc.SetDeadline(dl)
	stop := context.AfterFunc(ctx, func() { _ = c.nc.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	for _, a := range cmds {
		writeCmd(c.w, a)
	}
	if err := c.w.Flush(); err != nil {
		return nil, err
	}
	out := make([]Value, len(cmds))
	for i := range cmds {
		v, err := readValue(c.r)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func writeCmd(w *bufio.Writer, args []string) {
	fmt.Fprintf(w, "*%d\r\n", len(args))
	for _, a := range args {
		fmt.Fprintf(w, "$%d\r\n", len(a))
		w.WriteString(a)
		w.WriteString("\r\n")
	}
}

// readValue reads a reply: RESP2, and the RESP3 types a server may send anyway.
func readValue(r *bufio.Reader) (Value, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return Value{}, err
	}
	line = strings.TrimRight(line, "\r\n")
	if line == "" {
		return Value{}, errors.New("redis: an empty reply line")
	}
	body := line[1:]
	switch line[0] {
	case '+', ',', '(':
		return Value{Kind: KStatus, Str: body}, nil
	case '-':
		return Value{Kind: KErr, Str: body}, nil
	case ':':
		n, err := strconv.ParseInt(body, 10, 64)
		return Value{Kind: KInt, Int: n}, err
	case '#':
		if body == "t" {
			return Value{Kind: KInt, Int: 1}, nil
		}
		return Value{Kind: KInt}, nil
	case '_':
		return Value{Kind: KNil}, nil
	case '$', '!', '=':
		n, err := strconv.Atoi(body)
		if err != nil {
			return Value{}, fmt.Errorf("redis: a bad reply %q", line)
		}
		if n < 0 {
			return Value{Kind: KNil}, nil
		}
		buf := make([]byte, n+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return Value{}, err
		}
		s := string(buf[:n])
		switch line[0] {
		case '!':
			return Value{Kind: KErr, Str: s}, nil
		case '=': // verbatim: "txt:" first
			if len(s) >= 4 {
				s = s[4:]
			}
		}
		return Value{Kind: KStr, Str: s}, nil
	case '*', '~', '>', '%', '|':
		n, err := strconv.Atoi(body)
		if err != nil {
			return Value{}, fmt.Errorf("redis: a bad reply %q", line)
		}
		if n < 0 {
			return Value{Kind: KNil}, nil
		}
		if line[0] == '%' || line[0] == '|' {
			n *= 2
		}
		a := make([]Value, 0, min(n, 4096))
		for range n {
			v, err := readValue(r)
			if err != nil {
				return Value{}, err
			}
			a = append(a, v)
		}
		if line[0] == '|' { // attributes: the reply follows them
			return readValue(r)
		}
		return Value{Kind: KArr, Arr: a}, nil
	}
	return Value{}, fmt.Errorf("redis: an unexpected reply %q", line)
}

// Client is one server's connection, shared by the browser and the
// workbench: a call at a time, in the database it names. It connects again
// when the connection went away (the server's idle timeout, a restart).
type Client struct {
	spec   Spec
	mu     sync.Mutex // one call at a time
	c      *conn      // under mu; nil: connect on the next call
	live   atomic.Pointer[conn]
	closed atomic.Bool
}

// Open connects to the server s describes.
func Open(ctx context.Context, s Spec) (*Client, error) {
	c, err := dial(ctx, s)
	if err != nil {
		return nil, err
	}
	cl := &Client{spec: s, c: c}
	cl.live.Store(c)
	return cl, nil
}

// Close closes the connection, and a call running on it.
func (cl *Client) Close() error {
	cl.closed.Store(true)
	if c := cl.live.Load(); c != nil {
		return c.nc.Close()
	}
	return nil
}

// Do runs a command in database db (-1: the one the connection is in).
func (cl *Client) Do(ctx context.Context, db int, args ...string) (Value, error) {
	vs, err := cl.Pipe(ctx, db, [][]string{args})
	if err != nil {
		return Value{}, err
	}
	return vs[0], nil
}

// Pipe runs commands in database db at once and gives their replies.
func (cl *Client) Pipe(ctx context.Context, db int, cmds [][]string) ([]Value, error) {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	return cl.pipe(ctx, db, cmds)
}

// pipe is Pipe with cl.mu held.
func (cl *Client) pipe(ctx context.Context, db int, cmds [][]string) ([]Value, error) {
	for try := 0; ; try++ {
		if cl.closed.Load() {
			return nil, errors.New("the connection is closed")
		}
		reused := cl.c != nil
		if !reused {
			c, err := dial(ctx, cl.spec)
			if err != nil {
				return nil, err
			}
			cl.c = c
			cl.live.Store(c)
		}
		var err error
		if db >= 0 && db != cl.c.db {
			var vs []Value
			if vs, err = cl.c.pipe(ctx, [][]string{{"SELECT", strconv.Itoa(db)}}); err == nil {
				if vs[0].Kind == KErr {
					return nil, fmt.Errorf("SELECT %d: %s", db, vs[0].Str)
				}
				cl.c.db = db
			}
		}
		if err == nil {
			var out []Value
			if out, err = cl.c.pipe(ctx, cmds); err == nil {
				for i, a := range cmds { // SELECT moves the connection
					if len(a) == 2 && strings.EqualFold(a[0], "SELECT") && out[i].Kind == KStatus && out[i].Str == "OK" {
						if n, e := strconv.Atoi(a[1]); e == nil {
							cl.c.db = n
						}
					}
				}
				return out, nil
			}
		}
		// The stream is out of step (or gone): a new connection next time.
		_ = cl.c.nc.Close()
		cl.c = nil
		cl.live.Store(nil)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if try == 0 && reused && stale(err) {
			continue
		}
		return nil, err
	}
}

// stale: the connection was closed under us (the server's idle timeout) —
// the commands can go again on a new one.
func stale(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE)
}

// Tx runs one command, or several as MULTI … EXEC; the first error reply is the error.
func (cl *Client) Tx(ctx context.Context, db int, cmds [][]string) ([]Value, error) {
	if len(cmds) == 1 {
		vs, err := cl.Pipe(ctx, db, cmds)
		if err == nil && vs[0].Kind == KErr {
			err = errors.New(vs[0].Str)
		}
		return vs, err
	}
	all := append(append([][]string{{"MULTI"}}, cmds...), []string{"EXEC"})
	vs, err := cl.Pipe(ctx, db, all)
	if err != nil {
		return nil, err
	}
	for _, v := range vs[1 : len(vs)-1] { // QUEUED, or why it wasn't
		if v.Kind == KErr {
			return nil, errors.New(v.Str)
		}
	}
	ex := vs[len(vs)-1]
	switch ex.Kind {
	case KErr:
		return nil, errors.New(ex.Str)
	case KNil:
		return nil, errors.New("the transaction was aborted")
	}
	for _, v := range ex.Arr {
		if v.Kind == KErr {
			return ex.Arr, errors.New(v.Str)
		}
	}
	return ex.Arr, nil
}

// checked turns an error reply into an error.
func checked(v Value, err error) (Value, error) {
	if err == nil && v.Kind == KErr {
		err = errors.New(v.Str)
	}
	return v, err
}

// Version is the server's version ("" when INFO is refused).
func (cl *Client) Version(ctx context.Context) string {
	v, err := checked(cl.Do(ctx, -1, "INFO", "server"))
	if err != nil {
		return ""
	}
	for _, s := range ParseInfo(v.Str) {
		for _, f := range s.Fields {
			if f.Name == "redis_version" {
				return f.Value
			}
		}
	}
	return ""
}

// Databases is how many databases the server has (16 when CONFIG is refused).
func (cl *Client) Databases(ctx context.Context) int {
	v, err := checked(cl.Do(ctx, -1, "CONFIG", "GET", "databases"))
	if err == nil && len(v.Arr) == 2 {
		if n, err := strconv.Atoi(v.Arr[1].Str); err == nil && n > 0 {
			return n
		}
	}
	return 16
}
