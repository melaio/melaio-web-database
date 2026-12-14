package dbc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
)

// A query tab's statement on ClickHouse runs under its own query_id, and the
// progress the server sends while it runs is summed up into QueryStats — what
// the Cloud console shows under a result. Stop kills it on the server by that id.

// QueryStats is what ClickHouse read and wrote for one statement.
type QueryStats struct {
	QueryID      string `json:"queryId"`
	ReadRows     uint64 `json:"readRows"`
	ReadBytes    uint64 `json:"readBytes"`
	TotalRows    uint64 `json:"totalRows,omitempty"` // what it expected to read
	WrittenRows  uint64 `json:"writtenRows,omitempty"`
	WrittenBytes uint64 `json:"writtenBytes,omitempty"`
	mu           sync.Mutex
}

// add sums one progress packet (each carries what changed since the last).
func (s *QueryStats) add(p *clickhouse.Progress) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ReadRows += p.Rows
	s.ReadBytes += p.Bytes
	s.TotalRows += p.TotalRows
	s.WrittenRows += p.WroteRows
	s.WrittenBytes += p.WroteBytes
}

// chQueryCtx tags a statement with its own query_id and gathers its progress;
// settings go with it.
func chQueryCtx(ctx context.Context, settings clickhouse.Settings) (context.Context, *QueryStats) {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	s := &QueryStats{QueryID: "melaio-" + hex.EncodeToString(b)}
	return clickhouse.Context(ctx, clickhouse.WithQueryID(s.QueryID), clickhouse.WithProgress(s.add), clickhouse.WithSettings(settings)), s
}

type logCommentKey struct{}

// LogComment is what a statement run for a Melaio account says in
// system.query_log's log_comment, so History can show one account's own
// (US-P2.3.3).
func LogComment(userID string) string { return "melaio:" + userID }

// WithLogComment: the ClickHouse statements Exec runs under ctx go to
// system.query_log with comment as their log_comment.
func WithLogComment(ctx context.Context, comment string) context.Context {
	return context.WithValue(ctx, logCommentKey{}, comment)
}

// SetReadOnly holds a ClickHouse connection read only on the server: every
// statement of a query tab (Exec) goes with readonly=1, so ClickHouse itself
// refuses writes and DDL whatever the statement check made of them
// (US-P2.1.1). Set once, before the handle is shared. Other engines: no effect.
func (d *DB) SetReadOnly(on bool) { d.chRO = on }

// chSettings is what goes with a query tab's statement on ClickHouse.
func (d *DB) chSettings(ctx context.Context) clickhouse.Settings {
	s := clickhouse.Settings{}
	if d.chRO {
		s["readonly"] = 1
	}
	if c, _ := ctx.Value(logCommentKey{}).(string); c != "" {
		s["log_comment"] = c
	}
	return s
}

// chSettingsRefused: ClickHouse refused the settings sent with a statement
// because its user is read only on the server already (readonly there allows
// no setting change). That user can't write anyway: the statement runs again
// without them. A constraint violation (another code) is not retried.
func chSettingsRefused(err error) bool {
	var ex *clickhouse.Exception
	return errors.As(err, &ex) && ex.Code == 164 && strings.Contains(ex.Message, "Cannot modify")
}

// chKillQuery stops a statement its tab gave up on (Stop): without it ClickHouse
// may run it to the end. Best effort, on a connection of its own.
func (d *DB) chKillQuery(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = d.maps(ctx, "KILL QUERY WHERE query_id = "+chLit(id, "")+" ASYNC")
}
