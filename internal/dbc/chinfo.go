package dbc

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

// A ClickHouse table's Info page: its engine and keys, what its active parts
// hold on disk, how well each column compresses, and its partitions — read
// from system.tables, system.parts and system.columns.

// chTTLRe takes the table's TTL out of engine_full (… TTL <expr> SETTINGS …).
var chTTLRe = regexp.MustCompile(`(?is)\bTTL\s+(.+?)(?:\s+SETTINGS\s.*)?$`)

// CHColumnStats is a column's size in the active parts and its codec.
type CHColumnStats struct {
	Name         string `json:"name"`
	Type         string `json:"type"`
	Codec        string `json:"codec,omitempty"`
	Compressed   int64  `json:"compressed"`
	Uncompressed int64  `json:"uncompressed"`
}

// CHPartition is one partition's active parts summed up.
type CHPartition struct {
	Partition string `json:"partition"`
	Rows      int64  `json:"rows"`
	Bytes     int64  `json:"bytes"`
	Parts     int64  `json:"parts"`
}

// CHTableStats is what the Info page shows. A table without parts (Memory,
// Log…) has the rows and bytes system.tables counts.
type CHTableStats struct {
	Engine       string          `json:"engine"`
	EngineFull   string          `json:"engineFull"`
	SortingKey   string          `json:"sortingKey"`
	PrimaryKey   string          `json:"primaryKey"`
	PartitionKey string          `json:"partitionKey"`
	SamplingKey  string          `json:"samplingKey"`
	TTL          string          `json:"ttl,omitempty"`
	Comment      string          `json:"comment,omitempty"`
	Rows         int64           `json:"rows"`
	Bytes        int64           `json:"bytes"`
	Compressed   int64           `json:"compressed"`
	Uncompressed int64           `json:"uncompressed"`
	Parts        int64           `json:"parts"`
	Partitions   int64           `json:"partitions"`
	MaxParts     int64           `json:"maxParts"`
	Newest       string          `json:"newest,omitempty"`
	Columns      []CHColumnStats `json:"columns"`
	Top          []CHPartition   `json:"top"` // the latest 200 partitions
}

// CHTableStats reads a ClickHouse table's Info page.
func (d *DB) CHTableStats(ctx context.Context, schema, table string) (CHTableStats, error) {
	t := CHTableStats{Columns: []CHColumnStats{}, Top: []CHPartition{}}
	if err := d.chOnly(); err != nil {
		return t, err
	}
	m, err := d.maps(ctx, `SELECT engine, engine_full, sorting_key, primary_key, partition_key, sampling_key, comment,
		ifNull(total_rows, 0) AS total_rows, ifNull(total_bytes, 0) AS total_bytes
		FROM system.tables WHERE database = ? AND name = ?`, schema, table)
	if err != nil {
		return t, err
	}
	if len(m) == 0 {
		return t, fmt.Errorf("%s isn't there anymore", d.qualified(schema, table))
	}
	r := m[0]
	t.Engine, t.EngineFull, t.Comment = str(r["engine"]), str(r["engine_full"]), str(r["comment"])
	t.SortingKey, t.PrimaryKey, t.PartitionKey, t.SamplingKey = str(r["sorting_key"]), str(r["primary_key"]), str(r["partition_key"]), str(r["sampling_key"])
	if x := chTTLRe.FindStringSubmatch(t.EngineFull); x != nil {
		t.TTL = strings.TrimSpace(x[1])
	}
	p, err := d.maps(ctx, `SELECT count() AS parts, uniqExact(partition_id) AS partitions, sum(rows) AS rows, sum(bytes_on_disk) AS bytes,
		sum(data_compressed_bytes) AS comp, sum(data_uncompressed_bytes) AS uncomp, toString(max(modification_time)) AS newest
		FROM system.parts WHERE database = ? AND table = ? AND active`, schema, table)
	if err != nil {
		return t, err
	}
	if len(p) > 0 && num(p[0]["parts"]) > 0 {
		x := p[0]
		t.Parts, t.Partitions, t.Rows, t.Bytes = num(x["parts"]), num(x["partitions"]), num(x["rows"]), num(x["bytes"])
		t.Compressed, t.Uncompressed, t.Newest = num(x["comp"]), num(x["uncomp"]), str(x["newest"])
		if mp, err := d.maps(ctx, `SELECT max(n) AS maxp FROM (SELECT count() AS n FROM system.parts
			WHERE database = ? AND table = ? AND active GROUP BY partition_id)`, schema, table); err == nil && len(mp) > 0 {
			t.MaxParts = num(mp[0]["maxp"])
		}
		top, err := d.maps(ctx, `SELECT partition, sum(rows) AS rows, sum(bytes_on_disk) AS bytes, count() AS parts
			FROM system.parts WHERE database = ? AND table = ? AND active
			GROUP BY partition ORDER BY partition DESC LIMIT 200`, schema, table)
		if err != nil {
			return t, err
		}
		for _, x := range top {
			t.Top = append(t.Top, CHPartition{Partition: str(x["partition"]), Rows: num(x["rows"]), Bytes: num(x["bytes"]), Parts: num(x["parts"])})
		}
	} else {
		t.Rows, t.Bytes = num(r["total_rows"]), num(r["total_bytes"])
	}
	cols, err := d.maps(ctx, `SELECT name, type, compression_codec AS codec, data_compressed_bytes AS comp, data_uncompressed_bytes AS uncomp
		FROM system.columns WHERE database = ? AND table = ? ORDER BY position`, schema, table)
	if err != nil {
		return t, err
	}
	for _, c := range cols {
		t.Columns = append(t.Columns, CHColumnStats{Name: str(c["name"]), Type: str(c["type"]), Codec: str(c["codec"]),
			Compressed: num(c["comp"]), Uncompressed: num(c["uncomp"])})
	}
	return t, nil
}
