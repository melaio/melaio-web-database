// SPDX-License-Identifier: AGPL-3.0-only

// Package audit records one row per request worth keeping: who called which
// endpoint, on which connection, database and profile, with which function,
// the statement (cut at 8 KB), the result, the row count and how long it took
// (US-DBS1.3.3). A route declared quiet (web.Route.Quiet) writes a row only
// when the call was denied or failed. A row never holds a secret, a cookie or
// a bind value.
package audit

import (
	"context"
	"sync"
	"time"
	"unicode/utf8"
)

// MaxStatement is the longest statement an audit row keeps, in bytes (AC1).
const MaxStatement = 8 << 10

// Result is how an audited request ended.
type Result string

const (
	OK     Result = "ok"
	Denied Result = "denied"
	Error  Result = "error"
)

// Entry is one audit row.
type Entry struct {
	TS         time.Time
	UserID     string
	UserEmail  string
	IP         string
	APIID      string
	Connection string
	Database   string
	Function   string
	Profile    string
	Statement  string
	Result     Result
	Rows       int64
	Duration   time.Duration
}

// Filter narrows API-AUDIT-LIST and API-AUDIT-EXPORT (AC3).
type Filter struct {
	APIID      string // an API-… id
	User       string // a user id or email
	Connection string
	Function   string
	Result     Result
	From, To   time.Time
	Limit      int
}

// Sink appends one row; the store is the only implementation.
type Sink func(context.Context, Entry) error

// Recorder collects what a request did. The router makes one per audited
// request and the handlers fill it in.
type Recorder struct {
	mu        sync.Mutex
	started   time.Time
	e         Entry
	rows      int64
	result    Result
	hasResult bool
	quiet     bool
}

// NewRecorder starts a recorder now.
func NewRecorder() *Recorder {
	return &Recorder{started: time.Now()}
}

// SetRoute names the declared endpoint and its function.
func (r *Recorder) SetRoute(apiID, function string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.e.APIID = apiID
	if function != "" {
		r.e.Function = function
	}
}

// SetQuiet marks the request's route as one whose successful calls are not
// worth a row (web.Route.Quiet).
func (r *Recorder) SetQuiet(q bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.quiet = q
}

// SetUser records who made the request.
func (r *Recorder) SetUser(id, email string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.e.UserID, r.e.UserEmail = id, email
}

// SetDB records what the request asked of the database. The statement is cut
// at MaxStatement, and bind values never reach this method (AC2).
func (r *Recorder) SetDB(connection, database, function, profile, statement string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.e.Connection, r.e.Database = connection, database
	if function != "" {
		r.e.Function = function
	}
	r.e.Profile = profile
	r.e.Statement = Truncate(statement)
}

// SetProfile records the database-user profile the request ran as.
func (r *Recorder) SetProfile(profile string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.e.Profile = profile
}

// SetRows records how many rows the request returned or changed.
func (r *Recorder) SetRows(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = n
}

// SetResult overrides the result derived from the HTTP status.
func (r *Recorder) SetResult(res Result) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.result, r.hasResult = res, true
}

// Finish returns the completed row, deriving the result from status when no
// handler set one.
func (r *Recorder) Finish(status int, ip string) Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	e := r.e
	e.TS = r.started.UTC()
	e.IP = ip
	e.Rows = r.rows
	e.Duration = time.Since(r.started)
	e.Statement = Truncate(e.Statement)
	if r.hasResult {
		e.Result = r.result
	} else {
		e.Result = resultFor(status)
	}
	return e
}

// Keep reports whether the finished row is worth writing: a quiet route
// writes only the calls that were denied or failed.
func (r *Recorder) Keep(e Entry) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.quiet || e.Result != OK
}

func resultFor(status int) Result {
	switch {
	case status == 401 || status == 403:
		return Denied
	case status >= 400:
		return Error
	default:
		return OK
	}
}

// Truncate cuts s to MaxStatement bytes without splitting a UTF-8 rune.
func Truncate(s string) string {
	if len(s) <= MaxStatement {
		return s
	}
	cut := MaxStatement
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

type ctxKey struct{}

// WithRecorder puts the request's recorder in its context.
func WithRecorder(ctx context.Context, r *Recorder) context.Context {
	return context.WithValue(ctx, ctxKey{}, r)
}

// From returns the request's recorder; ok is false when the request is not
// audited.
func From(ctx context.Context) (*Recorder, bool) {
	r, ok := ctx.Value(ctxKey{}).(*Recorder)
	return r, ok
}
