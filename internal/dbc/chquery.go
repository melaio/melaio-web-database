package dbc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

// chQueryCtx tags a statement with its own query_id and gathers its progress.
func chQueryCtx(ctx context.Context) (context.Context, *QueryStats) {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	s := &QueryStats{QueryID: "melaio-" + hex.EncodeToString(b)}
	return clickhouse.Context(ctx, clickhouse.WithQueryID(s.QueryID), clickhouse.WithProgress(s.add)), s
}

// chKillQuery stops a statement its tab gave up on (Stop): without it ClickHouse
// may run it to the end. Best effort, on a connection of its own.
func (d *DB) chKillQuery(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = d.maps(ctx, "KILL QUERY WHERE query_id = "+chLit(id, "")+" ASYNC")
}
