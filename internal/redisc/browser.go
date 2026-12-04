package redisc

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ScanReq asks for a page of a database's keys: Match is a glob (SCAN's
// MATCH), Type keeps one type only, Count is about how many.
type ScanReq struct {
	DB     int    `json:"db"`
	Cursor string `json:"cursor"` // "" or "0": from the start
	Match  string `json:"match"`
	Type   string `json:"type,omitempty"`
	Count  int    `json:"count,omitempty"`
}

// Key is a key in the browser's list.
type Key struct {
	Key  string `json:"key"`
	Bin  bool   `json:"bin,omitempty"` // Key is escaped
	Type string `json:"type"`
	TTL  int64  `json:"ttl"`  // ms; -1: none
	Size int64  `json:"size"` // bytes (MEMORY USAGE); -1: unknown
}

// ScanRes is a page of keys.
type ScanRes struct {
	Cursor  string `json:"cursor"` // "0": the whole database is scanned
	Keys    []Key  `json:"keys"`
	Total   int64  `json:"total"`   // keys in the database (DBSIZE)
	Scanned int64  `json:"scanned"` // about how many keys this page went through (SCAN's COUNT is a hint)
}

// ErrNoKey: the key is gone.
var ErrNoKey = errors.New("the key doesn't exist any more — deleted or expired")

// scanBudget is how long one page may scan for keys that match.
const scanBudget = 3 * time.Second

// Scan finds a page of keys, with their types, TTLs and sizes.
func (cl *Client) Scan(ctx context.Context, q ScanReq) (ScanRes, error) {
	count := q.Count
	if count <= 0 || count > 10000 {
		count = 500
	}
	match := q.Match
	if match == "" {
		match = "*"
	}
	res := ScanRes{Cursor: "0", Keys: []Key{}}
	var names []string
	if !strings.ContainsAny(match, `*?[\`) { // a key's name: no need to scan for it
		v, err := checked(cl.Do(ctx, q.DB, "EXISTS", match))
		if err != nil {
			return res, err
		}
		if v.Int > 0 {
			names = []string{match}
		}
	} else {
		cur, until := q.Cursor, time.Now().Add(scanBudget)
		if cur == "" {
			cur = "0"
		}
		// A filter that matches few keys needs most of the keyspace read: bigger
		// steps, fewer round trips (each still blocks the server only a few ms).
		step := max(count, 1000)
		if match != "*" || q.Type != "" {
			step = 10000
		}
		for {
			res.Scanned += int64(step)
			args := []string{"SCAN", cur, "MATCH", match, "COUNT", strconv.Itoa(step)}
			if q.Type != "" {
				args = append(args, "TYPE", q.Type)
			}
			v, err := checked(cl.Do(ctx, q.DB, args...))
			if err != nil {
				return res, err
			}
			if len(v.Arr) != 2 {
				return res, errors.New("SCAN: an unexpected reply")
			}
			cur = v.Arr[0].Str
			for _, k := range v.Arr[1].Arr {
				names = append(names, k.Str)
			}
			if cur == "0" || len(names) >= count || time.Now().After(until) {
				break
			}
		}
		res.Cursor = cur
	}
	keys, err := cl.describe(ctx, q.DB, names)
	if err != nil {
		return res, err
	}
	for _, k := range keys {
		if q.Type == "" || k.Type == q.Type {
			res.Keys = append(res.Keys, k)
		}
	}
	if v, err := cl.Do(ctx, q.DB, "DBSIZE"); err == nil {
		res.Total = v.Int
		res.Scanned = min(res.Scanned, res.Total)
	}
	return res, nil
}

// describe reads keys' types, TTLs and sizes, pipelined (keys gone since the scan are left out).
func (cl *Client) describe(ctx context.Context, db int, names []string) ([]Key, error) {
	out := make([]Key, 0, len(names))
	for start := 0; start < len(names); start += 300 {
		part := names[start:min(start+300, len(names))]
		cmds := make([][]string, 0, 3*len(part))
		for _, k := range part {
			cmds = append(cmds, []string{"TYPE", k}, []string{"PTTL", k}, []string{"MEMORY", "USAGE", k})
		}
		vs, err := cl.Pipe(ctx, db, cmds)
		if err != nil {
			return nil, err
		}
		for i, name := range part {
			t, ttl, mem := vs[3*i], vs[3*i+1], vs[3*i+2]
			if t.Kind == KErr || t.Str == "none" {
				continue
			}
			k := Key{Type: t.Str, TTL: ttl.Int, Size: -1}
			if mem.Kind == KInt {
				k.Size = mem.Int
			}
			k.Key, k.Bin = Shown(name)
			out = append(out, k)
		}
	}
	return out, nil
}

// KeyReq asks for a key's value — a page of it for hashes, lists, sets,
// sorted sets and streams.
type KeyReq struct {
	DB     int    `json:"db"`
	Key    string `json:"key"`
	Bin    bool   `json:"bin,omitempty"`    // Key is escaped
	Cursor string `json:"cursor,omitempty"` // the next page, as the last one said
	Match  string `json:"match,omitempty"`  // hash fields, set and sorted set members like this (a glob)
	Count  int    `json:"count,omitempty"`
}

// Item is a hash's field, a list's element, a member, or a stream's entry.
type Item struct {
	Field    string `json:"field,omitempty"` // a hash's field; a stream entry's id
	FieldBin bool   `json:"fieldBin,omitempty"`
	Value    string `json:"value"`
	Bin      bool   `json:"bin,omitempty"`
	Score    string `json:"score,omitempty"` // a sorted set member's
	Index    int64  `json:"index"`           // a list element's (a sorted set member's rank)
	Entry    []Item `json:"entry,omitempty"` // a stream entry's fields
}

// KeyValue is a key and (a page of) its value.
type KeyValue struct {
	Key      string `json:"key"`
	Bin      bool   `json:"bin,omitempty"`
	Type     string `json:"type"`
	TTL      int64  `json:"ttl"`
	Size     int64  `json:"size"`
	Encoding string `json:"encoding,omitempty"`
	Length   int64  `json:"length"`          // a string's bytes; the others' elements
	Value    string `json:"value,omitempty"` // a string's, or a JSON document
	ValueBin bool   `json:"valueBin,omitempty"`
	Cut      bool   `json:"cut,omitempty"` // a string longer than maxString: its start
	Items    []Item `json:"items,omitempty"`
	Cursor   string `json:"cursor"` // the next page; "0": no more
}

// maxString is the most of a string shown.
const maxString = 1 << 20

// Key reads a key and (a page of) its value.
func (cl *Client) Key(ctx context.Context, q KeyReq) (KeyValue, error) {
	key := q.Key
	if q.Bin {
		key = Unescape(key)
	}
	count := q.Count
	if count <= 0 || count > 5000 {
		count = 200
	}
	vs, err := cl.Pipe(ctx, q.DB, [][]string{{"TYPE", key}, {"PTTL", key}, {"MEMORY", "USAGE", key}, {"OBJECT", "ENCODING", key}})
	if err != nil {
		return KeyValue{}, err
	}
	kv := KeyValue{Key: q.Key, Bin: q.Bin, Type: vs[0].Str, TTL: vs[1].Int, Size: -1, Cursor: "0"}
	switch {
	case vs[0].Kind == KErr:
		return kv, errors.New(vs[0].Str)
	case kv.Type == "none":
		return kv, ErrNoKey
	}
	if vs[2].Kind == KInt {
		kv.Size = vs[2].Int
	}
	if vs[3].Kind != KErr {
		kv.Encoding = vs[3].Str
	}
	do := func(args ...string) (Value, error) { return checked(cl.Do(ctx, q.DB, args...)) }
	size := func(cmd string) error {
		v, err := do(cmd, key)
		kv.Length = v.Int
		return err
	}
	from, _ := strconv.Atoi(q.Cursor)
	page := func(n int) { // a list or sorted set read by index: where the next page starts
		if next := from + count; n == count && int64(next) < kv.Length {
			kv.Cursor = strconv.Itoa(next)
		}
	}
	switch kv.Type {
	case "string":
		if err := size("STRLEN"); err != nil {
			return kv, err
		}
		args := []string{"GET", key}
		if kv.Length > maxString {
			args, kv.Cut = []string{"GETRANGE", key, "0", strconv.Itoa(maxString - 1)}, true
		}
		v, err := do(args...)
		if err != nil {
			return kv, err
		}
		kv.Value, kv.ValueBin = Shown(v.Str)
	case "ReJSON-RL":
		v, err := do("JSON.GET", key)
		if err != nil {
			return kv, err
		}
		kv.Value = v.Str
	case "hash", "set":
		cmd, per, n := "HSCAN", 2, "HLEN"
		if kv.Type == "set" {
			cmd, per, n = "SSCAN", 1, "SCARD"
		}
		if err := size(n); err != nil {
			return kv, err
		}
		got, cur, err := cl.scanIn(ctx, q.DB, cmd, key, q.Cursor, q.Match, count, per)
		if err != nil {
			return kv, err
		}
		kv.Cursor = cur
		for i := 0; i+per <= len(got); i += per {
			var it Item
			if per == 2 {
				it.Field, it.FieldBin = Shown(got[i].Str)
			}
			it.Value, it.Bin = Shown(got[i+per-1].Str)
			kv.Items = append(kv.Items, it)
		}
	case "zset":
		if err := size("ZCARD"); err != nil {
			return kv, err
		}
		var got []Value
		if q.Match != "" && q.Match != "*" {
			got, kv.Cursor, err = cl.scanIn(ctx, q.DB, "ZSCAN", key, q.Cursor, q.Match, count, 2)
		} else {
			var v Value
			v, err = do("ZRANGE", key, strconv.Itoa(from), strconv.Itoa(from+count-1), "WITHSCORES")
			got = v.Arr
			page(len(got) / 2)
		}
		if err != nil {
			return kv, err
		}
		for i := 0; i+1 < len(got); i += 2 {
			it := Item{Score: got[i+1].Str, Index: int64(from + i/2)}
			it.Value, it.Bin = Shown(got[i].Str)
			kv.Items = append(kv.Items, it)
		}
	case "list":
		if err := size("LLEN"); err != nil {
			return kv, err
		}
		v, err := do("LRANGE", key, strconv.Itoa(from), strconv.Itoa(from+count-1))
		if err != nil {
			return kv, err
		}
		for i, e := range v.Arr {
			it := Item{Index: int64(from + i)}
			it.Value, it.Bin = Shown(e.Str)
			kv.Items = append(kv.Items, it)
		}
		page(len(v.Arr))
	case "stream":
		if err := size("XLEN"); err != nil {
			return kv, err
		}
		start := "+"
		if q.Cursor != "" && q.Cursor != "0" {
			start = "(" + q.Cursor
		}
		v, err := do("XREVRANGE", key, start, "-", "COUNT", strconv.Itoa(count))
		if err != nil {
			return kv, err
		}
		for _, e := range v.Arr {
			if len(e.Arr) < 2 {
				continue
			}
			it := Item{Field: e.Arr[0].Str}
			f := e.Arr[1].Arr
			for i := 0; i+1 < len(f); i += 2 {
				var x Item
				x.Field, x.FieldBin = Shown(f[i].Str)
				x.Value, x.Bin = Shown(f[i+1].Str)
				it.Entry = append(it.Entry, x)
			}
			kv.Items = append(kv.Items, it)
		}
		if len(v.Arr) == count && len(kv.Items) > 0 {
			kv.Cursor = kv.Items[len(kv.Items)-1].Field
		}
	}
	return kv, nil
}

// scanIn pages through a hash, set or sorted set (HSCAN, SSCAN, ZSCAN) from
// cursor until it has about count items (per: the values an item takes).
func (cl *Client) scanIn(ctx context.Context, db int, cmd, key, cursor, match string, count, per int) ([]Value, string, error) {
	if cursor == "" {
		cursor = "0"
	}
	var got []Value
	until := time.Now().Add(scanBudget)
	for {
		args := []string{cmd, key, cursor, "COUNT", strconv.Itoa(max(count, 100))}
		if match != "" && match != "*" {
			args = append(args, "MATCH", match)
		}
		v, err := checked(cl.Do(ctx, db, args...))
		if err != nil {
			return nil, "", err
		}
		if len(v.Arr) != 2 {
			return nil, "", fmt.Errorf("%s: an unexpected reply", cmd)
		}
		cursor = v.Arr[0].Str
		got = append(got, v.Arr[1].Arr...)
		if cursor == "0" || len(got) >= count*per || time.Now().After(until) {
			return got, cursor, nil
		}
	}
}

// ExecRes is a workbench line's reply.
type ExecRes struct {
	Command string `json:"command"`
	Value   *Value `json:"value,omitempty"`
	Error   string `json:"error,omitempty"` // it didn't run (or the connection broke)
	MS      int64  `json:"ms"`
	DB      int    `json:"db"` // the database after it (SELECT moves it)
}

var refused = map[string]string{
	"SUBSCRIBE":  "listen in Pub/Sub — this connection is shared with the browser",
	"PSUBSCRIBE": "listen in Pub/Sub — this connection is shared with the browser",
	"SSUBSCRIBE": "listen in Pub/Sub — this connection is shared with the browser",
	"MONITOR":    "it would take the shared connection over — run it with redis-cli",
	"SYNC":       "it would take the shared connection over",
	"PSYNC":      "it would take the shared connection over",
	"QUIT":       "the connection is shared with the browser",
	"RESET":      "the connection is shared with the browser",
	"HELLO":      "Melaio speaks RESP2 on the shared connection",
}

// Refused says why a command can't run on the shared connection ("" = it can).
func Refused(args []string) string {
	if len(args) == 0 {
		return ""
	}
	name := strings.ToUpper(args[0])
	if why := refused[name]; why != "" {
		return name + ": " + why
	}
	if name == "CLIENT" && len(args) > 1 && strings.EqualFold(args[1], "REPLY") {
		return "CLIENT REPLY: the connection is shared with the browser and needs its replies"
	}
	return ""
}

// Exec runs the workbench's commands, a line each, in order — holding the
// connection the whole time, so MULTI … EXEC in one run stays together. A
// transaction the run leaves open is discarded (the browser shares the
// connection). It stops at a line that can't run.
func (cl *Client) Exec(ctx context.Context, db int, text string) []ExecRes {
	cl.mu.Lock()
	defer cl.mu.Unlock()
	var out []ExecRes
	multi := false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		r := ExecRes{Command: line, DB: db}
		args, err := SplitArgs(line)
		if err == nil && len(args) == 0 {
			continue
		}
		if err == nil {
			if why := Refused(args); why != "" {
				err = errors.New(why)
			}
		}
		if err != nil {
			r.Error = err.Error()
			out = append(out, r)
			break
		}
		t := time.Now()
		vs, err := cl.pipe(ctx, db, [][]string{args})
		r.MS = time.Since(t).Milliseconds()
		if err != nil {
			r.Error, multi = err.Error(), false // the connection is gone, and its transaction with it
			out = append(out, r)
			break
		}
		v := vs[0]
		switch name := strings.ToUpper(args[0]); {
		case name == "SELECT" && !multi && v.Kind == KStatus && len(args) == 2:
			db, _ = strconv.Atoi(args[1])
			r.DB = db
		case name == "MULTI" && v.Kind == KStatus:
			multi = true
		case name == "EXEC" || name == "DISCARD":
			multi = false
		}
		shown := v.Shown()
		r.Value = &shown
		out = append(out, r)
	}
	if multi {
		if _, err := cl.pipe(context.WithoutCancel(ctx), -1, [][]string{{"DISCARD"}}); err == nil {
			out = append(out, ExecRes{Command: "DISCARD", DB: db, Error: "MULTI wasn't closed with EXEC in this run, so Melaio discarded the transaction — the connection is shared with the browser"})
		}
	}
	return out
}

// SplitArgs splits a command line as redis-cli does: words, "double quoted"
// with \n \r \t \" \\ \xNN, and 'single quoted' with \' only.
func SplitArgs(line string) ([]string, error) {
	var out []string
	i, n := 0, len(line)
	for {
		for i < n && (line[i] == ' ' || line[i] == '\t') {
			i++
		}
		if i >= n {
			return out, nil
		}
		var b strings.Builder
		switch q := line[i]; q {
		case '"', '\'':
			i++
			for {
				if i >= n {
					return nil, errors.New("a quote isn't closed")
				}
				c := line[i]
				if c == q {
					i++
					break
				}
				if c == '\\' && i+1 < n {
					next := line[i+1]
					switch {
					case q == '\'':
						if next == '\'' {
							b.WriteByte('\'')
							i += 2
							continue
						}
					case next == 'x' && i+3 < n && isHex(line[i+2]) && isHex(line[i+3]):
						v, _ := strconv.ParseUint(line[i+2:i+4], 16, 8)
						b.WriteByte(byte(v))
						i += 4
						continue
					default:
						b.WriteByte(unescapeChar(next))
						i += 2
						continue
					}
				}
				b.WriteByte(c)
				i++
			}
			if i < n && line[i] != ' ' && line[i] != '\t' {
				return nil, errors.New("a closing quote must be followed by a space")
			}
		default:
			for i < n && line[i] != ' ' && line[i] != '\t' {
				b.WriteByte(line[i])
				i++
			}
		}
		out = append(out, b.String())
	}
}

func unescapeChar(c byte) byte {
	switch c {
	case 'n':
		return '\n'
	case 'r':
		return '\r'
	case 't':
		return '\t'
	case 'b':
		return '\b'
	case 'a':
		return '\a'
	}
	return c
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

// InfoField is a line of INFO.
type InfoField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// InfoSection is a section of INFO (# Server, # Memory…).
type InfoSection struct {
	Name   string      `json:"name"`
	Fields []InfoField `json:"fields"`
}

// InfoRes is INFO's sections, and how many databases the server has.
type InfoRes struct {
	Sections  []InfoSection `json:"sections"`
	Databases int           `json:"databases"`
}

// Info reads INFO (everything it has: command stats, modules…).
func (cl *Client) Info(ctx context.Context) (InfoRes, error) {
	v, err := checked(cl.Do(ctx, -1, "INFO", "everything"))
	if err != nil && ctx.Err() == nil {
		v, err = checked(cl.Do(ctx, -1, "INFO"))
	}
	if err != nil {
		return InfoRes{}, err
	}
	return InfoRes{Sections: ParseInfo(v.Str), Databases: cl.Databases(ctx)}, nil
}

// ParseInfo splits INFO's text into its sections and fields.
func ParseInfo(text string) []InfoSection {
	var out []InfoSection
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		switch {
		case l == "":
		case strings.HasPrefix(l, "#"):
			out = append(out, InfoSection{Name: strings.TrimSpace(strings.TrimPrefix(l, "#"))})
		default:
			k, v, ok := strings.Cut(l, ":")
			if !ok {
				continue
			}
			if len(out) == 0 {
				out = append(out, InfoSection{Name: "Info"})
			}
			s := &out[len(out)-1]
			s.Fields = append(s.Fields, InfoField{Name: k, Value: v})
		}
	}
	return out
}
