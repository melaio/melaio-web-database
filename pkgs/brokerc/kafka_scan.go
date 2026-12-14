package brokerc

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
)

// Filtered scans, export and deleting records (US-P111.3.1). A scan reads a
// topic on the server from where the user chose and runs a JavaScript filter
// (goja) on each message, so a big topic is searched without sending it to
// the browser. The filter sees each message as Read reads it: decoded and
// masked (codec.message), so it can't look behind a masking rule either.

// What bounds a scan (AC2) and one run of the filter (AC4). Variables so a
// test can lower them.
var (
	scanMaxMessages int64 = 100_000
	scanMaxTime           = 60 * time.Second
	filterTimeout         = 50 * time.Millisecond
	// filterStackDepth bounds JS call depth so runaway recursion is a JS
	// RangeError, not a Go stack overflow (fatal, recover can't catch it).
	filterStackDepth = 256
	// scanIdle: nothing more for this long after a message, the rest are
	// gaps (compaction, transactions) — like Read.
	scanIdle = 3 * time.Second
)

// Why a scan stopped (ScanStats.Stop).
const (
	StopLimit   = "limit"   // it found Limit matches
	StopEnd     = "end"     // it read every partition to its end
	StopMax     = "max"     // it read scanMaxMessages messages
	StopTime    = "time"    // it ran for scanMaxTime
	StopStopped = "stopped" // the user stopped it
	StopError   = "error"   // reading failed (the Tail's error says why)
)

// ScanReq is a filtered scan: where it starts (ReadReq's Partition, From,
// Offset, Time and Serde), at most Limit matches (100 by default, 1000 at
// most), and the filter ("": every message matches).
type ScanReq struct {
	ReadReq
	Filter string `json:"filter,omitempty"`
}

// ScanStats is how a scan goes (AC1–AC3): what it read, what matched, the
// messages the filter failed on (skipped), and why it stopped.
type ScanStats struct {
	Scanned int64  `json:"scanned"`
	Matched int64  `json:"matched"`
	Errors  int64  `json:"errors"`
	Error   string `json:"error,omitempty"` // the first failure, to fix the filter by
	Ms      int64  `json:"ms"`
	Stop    string `json:"stop,omitempty"` // "" while it scans
}

func (s *ScanStats) count(m Message, hit bool, err error) {
	s.Scanned++
	switch {
	case err != nil:
		s.Errors++
		if s.Error == "" {
			s.Error = fmt.Sprintf("partition %d, offset %d: %v", m.Partition, m.Offset, err)
		}
	case hit:
		s.Matched++
	}
}

// FilterSyntaxError is a filter that doesn't parse: where, and why (AC3).
type FilterSyntaxError struct {
	Line, Column int
	Message      string
}

func (e *FilterSyntaxError) Error() string {
	return fmt.Sprintf("the filter has a syntax error at line %d, column %d: %s", e.Line, e.Column, e.Message)
}

// filter is a compiled filter and the runtime it runs in, used by one
// scan's goroutine only.
type filter struct {
	vm   *goja.Runtime
	prog *goja.Program
}

// newFilter compiles a filter: JavaScript whose value (its last
// statement's) says whether a message matches, with key, value, headers,
// partition, offset and timestamp set. "" is no filter (nil). goja gives a
// script the language and nothing else: no require, fetch, XMLHttpRequest,
// process or file access (AC4).
func newFilter(src string) (*filter, error) {
	if strings.TrimSpace(src) == "" {
		return nil, nil
	}
	prg, err := parser.ParseFile(nil, "filter", src, 0)
	if err != nil {
		var list parser.ErrorList
		var one *parser.Error
		switch {
		case errors.As(err, &list) && len(list) > 0:
			line, col := parserPos(list[0])
			return nil, &FilterSyntaxError{Line: line, Column: col, Message: list[0].Message}
		case errors.As(err, &one):
			line, col := parserPos(one)
			return nil, &FilterSyntaxError{Line: line, Column: col, Message: one.Message}
		}
		return nil, fmt.Errorf("the filter: %w", err)
	}
	if _, err := goja.CompileAST(prg, false); err != nil {
		var se *goja.CompilerSyntaxError
		if errors.As(err, &se) && se.File != nil {
			p := se.File.Position(se.Offset)
			return nil, &FilterSyntaxError{Line: p.Line, Column: p.Column, Message: se.Message}
		}
		return nil, fmt.Errorf("the filter: %w", err)
	}
	// Run as a block: its let and const are each run's own, not globals the
	// next message would declare again.
	prog, err := goja.Compile("filter", "{\n"+src+"\n}", false)
	if err != nil {
		return nil, fmt.Errorf("the filter: %w", err)
	}
	return &filter{vm: newVM(), prog: prog}, nil
}

// newVM is a filter runtime with its call depth bounded (US-P5.1.1).
func newVM() *goja.Runtime {
	vm := goja.New()
	vm.SetMaxCallStackSize(filterStackDepth)
	return vm
}

// run runs the filter once. goja can panic on hostile input; that fails
// this message only, and the next one runs on a fresh runtime, since the
// old one's state is unknown (US-P5.1.1).
func (f *filter) run() (v goja.Value, err error) {
	defer func() {
		if p := recover(); p != nil {
			f.vm = newVM()
			v, err = nil, fmt.Errorf("the filter crashed the script engine: %v", p)
		}
	}()
	return f.vm.RunProgram(f.prog)
}

// parserPos is where a parse error is (goja keeps its file and offset).
func parserPos(e *parser.Error) (line, column int) {
	if e.File == nil {
		return 0, 0
	}
	p := e.File.Position(e.Offset)
	return p.Line, p.Column
}

// jsValue is a key or value as the filter sees it: a JSON object or array
// parsed, anything else the text.
func jsValue(s string, bin bool) any {
	if t := strings.TrimSpace(s); !bin && t != "" && (t[0] == '{' || t[0] == '[') {
		var v any
		if json.Unmarshal([]byte(t), &v) == nil {
			return v
		}
	}
	return s
}

// match runs the filter on m for at most filterTimeout (AC4). An error is a
// message the filter failed on: the scan skips and counts it (AC3).
func (f *filter) match(m Message) (bool, error) {
	if f == nil {
		return true, nil
	}
	headers := map[string]any{}
	for _, h := range m.Headers {
		headers[h.Key] = h.Value
	}
	vars := map[string]any{
		"key": jsValue(m.Key, m.KeyBin), "value": jsValue(m.Value, m.ValueBin), "headers": headers,
		"partition": m.Partition, "offset": m.Offset, "timestamp": m.At,
	}
	for name, v := range vars {
		if err := f.vm.Set(name, v); err != nil {
			return false, err
		}
	}
	// The timer interrupts this run only: once it's over, a late tick does nothing.
	// The timer holds this run's runtime: run may replace f.vm after a panic.
	vm := f.vm
	var mu sync.Mutex
	running := true
	timer := time.AfterFunc(filterTimeout, func() {
		mu.Lock()
		defer mu.Unlock()
		if running {
			vm.Interrupt("timeout")
		}
	})
	v, err := f.run()
	mu.Lock()
	running = false
	mu.Unlock()
	timer.Stop()
	f.vm.ClearInterrupt()
	if err != nil {
		var ie *goja.InterruptedError
		var so *goja.StackOverflowError
		var ex *goja.Exception
		switch {
		case errors.As(err, &ie):
			return false, fmt.Errorf("the filter ran over %s and was stopped", filterTimeout)
		case errors.As(err, &so):
			return false, fmt.Errorf("the filter went over %d nested calls (maximum call stack size)", filterStackDepth)
		case errors.As(err, &ex) && ex.Value() != nil:
			return false, errors.New(ex.Value().String())
		}
		return false, err
	}
	return v != nil && v.ToBoolean(), nil
}

// scanStart checks the filter and finds where each partition is read from
// and up to, before anything is read (AC3).
func (k *KafkaConn) scanStart(ctx context.Context, q *ScanReq) (*filter, map[int32]kgo.Offset, map[int32]int64, error) {
	if q.Limit <= 0 {
		q.Limit = 100
	}
	if q.Limit > 1000 {
		q.Limit = 1000
	}
	f, err := newFilter(q.Filter)
	if err != nil {
		return nil, nil, nil, err
	}
	from, stop, err := k.ranges(ctx, q.ReadReq, false)
	return f, from, stop, err
}

// Scan starts a filtered scan on a client of its own and answers at once. A
// filter that doesn't parse, or a topic that isn't there, is the error,
// before anything is read (AC3). The matches come like a tail's (Since),
// the counts with Progress; Close stops it (AC2).
func (k *KafkaConn) Scan(ctx context.Context, q ScanReq) (*Tail, error) {
	f, from, stop, err := k.scanStart(ctx, &q)
	if err != nil {
		return nil, err
	}
	c, err := newCodec(k.spec, q.Serde)
	if err != nil {
		return nil, err
	}
	sctx, cancel := context.WithCancel(context.Background())
	t := &Tail{scan: &ScanStats{}, began: time.Now(), stop: cancel}
	go func() {
		defer c.close()
		why, err := k.scan(sctx, q.Topic, from, stop, f, c, func(m Message, hit bool, ferr error) bool {
			return t.scanned(m, hit, ferr, q.Limit)
		})
		t.scanEnd(why, err)
	}()
	return t, nil
}

// scan reads the ranges on a client of its own, runs f on each message and
// tells seen, which answers false once it has enough. It stops for one of
// the Stop reasons (AC2); ctx ending is the user stopping it.
func (k *KafkaConn) scan(ctx context.Context, topic string, from map[int32]kgo.Offset, stop map[int32]int64, f *filter, c *codec, seen func(Message, bool, error) bool) (string, error) {
	if len(from) == 0 {
		return StopEnd, nil
	}
	opts := append(append([]kgo.Opt(nil), k.opts...),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{topic: from}),
		kgo.FetchMaxWait(500*time.Millisecond))
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return "", err
	}
	defer cl.Close()
	deadline := time.Now().Add(scanMaxTime)
	var scanned int64
	for len(stop) > 0 {
		wait, idle := time.Until(deadline), false
		if scanned > 0 && wait > scanIdle {
			wait, idle = scanIdle, true
		}
		if wait <= 0 {
			return StopTime, nil
		}
		pctx, cancel := context.WithTimeout(ctx, wait)
		fs := cl.PollFetches(pctx)
		timedOut := pctx.Err() != nil
		cancel()
		why := ""
		fs.EachRecord(func(r *kgo.Record) {
			end, ok := stop[r.Partition]
			if why != "" || !ok || r.Offset >= end {
				return
			}
			if ctx.Err() != nil {
				why = StopStopped
				return
			}
			if time.Now().After(deadline) {
				why = StopTime
				return
			}
			m := c.message(ctx, r)
			hit, ferr := f.match(m)
			scanned++
			if r.Offset+1 >= end {
				delete(stop, r.Partition)
			}
			more := seen(m, hit, ferr)
			switch {
			case len(stop) == 0: // every partition read: the end, whatever else
			case !more:
				why = StopLimit
			case scanned >= scanMaxMessages:
				why = StopMax
			}
		})
		if why != "" {
			return why, nil
		}
		if ctx.Err() != nil {
			return StopStopped, nil
		}
		if timedOut {
			if idle {
				return StopEnd, nil
			}
			return StopTime, nil
		}
		var ferr error
		fs.EachError(func(_ string, _ int32, err error) {
			if ferr == nil {
				ferr = err
			}
		})
		if ferr != nil {
			return "", ferr
		}
	}
	return StopEnd, nil
}

// scanned counts a message of the scan and keeps it when it matched; false
// once it holds limit matches.
func (t *Tail) scanned(m Message, hit bool, err error, limit int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.scan.count(m, hit, err)
	if hit && err == nil {
		t.seq++
		m.Seq = t.seq
		t.msgs = append(t.msgs, m)
	}
	return t.scan.Matched < int64(limit)
}

// scanEnd: the scan stopped, for why (err: reading failed).
func (t *Tail) scanEnd(why string, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		why = StopError
		if t.err == "" {
			t.err = err.Error()
		}
	}
	if t.scan.Stop == "" {
		t.scan.Stop, t.scan.Ms = why, time.Since(t.began).Milliseconds()
	}
	t.done = true
}

// Progress is a scan's counts so far, and how long it has run (nil: a live
// tail, not a scan).
func (t *Tail) Progress() *ScanStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.scan == nil {
		return nil
	}
	s := *t.scan
	if s.Stop == "" {
		s.Ms = time.Since(t.began).Milliseconds()
	}
	return &s
}

// ---------- export (AC5) ----------

// Export formats.
const (
	ExportJSON = "json"
	ExportCSV  = "csv"
)

// ExportReq exports messages: the ones given (the results on screen), or
// every match of Scan — its Limit then only says how many of each
// partition's newest it starts from; its other bounds hold.
type ExportReq struct {
	Format   string    `json:"format"` // json | csv
	Messages []Message `json:"messages,omitempty"`
	Scan     *ScanReq  `json:"scan,omitempty"`
}

// ExportRes is how many messages went into the file, and how the scan went.
type ExportRes struct {
	Messages int64      `json:"messages"`
	Scan     *ScanStats `json:"scan,omitempty"`
}

// Export writes the messages to w as JSON or CSV: partition, offset,
// timestamp (unix ms), key, value and headers. A scan's are read like Read
// reads them, decoded and masked: a value a masking rule hides never
// reaches the file.
func (k *KafkaConn) Export(ctx context.Context, q ExportReq, w io.Writer) (ExportRes, error) {
	out, err := newExportWriter(q.Format, w)
	if err != nil {
		return ExportRes{}, err
	}
	var res ExportRes
	if q.Scan == nil {
		for _, m := range q.Messages {
			if err := out.add(m); err != nil {
				return res, err
			}
			res.Messages++
		}
		return res, out.end()
	}
	sq := *q.Scan
	f, from, stop, err := k.scanStart(ctx, &sq)
	if err != nil {
		return res, err
	}
	c, err := newCodec(k.spec, sq.Serde)
	if err != nil {
		return res, err
	}
	defer c.close()
	st, began := &ScanStats{}, time.Now()
	var werr error
	why, err := k.scan(ctx, sq.Topic, from, stop, f, c, func(m Message, hit bool, ferr error) bool {
		st.count(m, hit, ferr)
		if hit && ferr == nil {
			if werr = out.add(m); werr != nil {
				return false
			}
			res.Messages++
		}
		return true
	})
	if werr != nil {
		return res, werr
	}
	if err != nil {
		return res, err
	}
	st.Stop, st.Ms = why, time.Since(began).Milliseconds()
	res.Scan = st
	return res, out.end()
}

// exportRow is one message in an export.
type exportRow struct {
	Partition int32    `json:"partition"`
	Offset    int64    `json:"offset"`
	Timestamp int64    `json:"timestamp"` // unix ms
	Key       string   `json:"key"`
	Value     string   `json:"value"`
	Headers   []Header `json:"headers"`
}

var exportColumns = []string{"partition", "offset", "timestamp", "key", "value", "headers"}

// exportWriter writes the rows as they come: a JSON array, or CSV with a
// header row (headers as JSON).
type exportWriter struct {
	w   io.Writer
	csv *csv.Writer
	n   int
}

func newExportWriter(format string, w io.Writer) (*exportWriter, error) {
	switch format {
	case ExportJSON:
		return &exportWriter{w: w}, nil
	case ExportCSV:
		return &exportWriter{w: w, csv: csv.NewWriter(w)}, nil
	}
	return nil, fmt.Errorf("export as %q? json or csv", format)
}

func (e *exportWriter) add(m Message) error {
	row := exportRow{Partition: m.Partition, Offset: m.Offset, Timestamp: m.At, Key: m.Key, Value: m.Value, Headers: m.Headers}
	if row.Headers == nil {
		row.Headers = []Header{}
	}
	first := e.n == 0
	e.n++
	if e.csv != nil {
		if first {
			if err := e.csv.Write(exportColumns); err != nil {
				return err
			}
		}
		h, err := json.Marshal(row.Headers)
		if err != nil {
			return err
		}
		return e.csv.Write([]string{strconv.Itoa(int(row.Partition)), strconv.FormatInt(row.Offset, 10), strconv.FormatInt(row.Timestamp, 10), row.Key, row.Value, string(h)})
	}
	b, err := json.Marshal(row)
	if err != nil {
		return err
	}
	sep := ",\n  "
	if first {
		sep = "[\n  "
	}
	_, err = io.WriteString(e.w, sep+string(b))
	return err
}

func (e *exportWriter) end() error {
	if e.csv != nil {
		if e.n == 0 {
			if err := e.csv.Write(exportColumns); err != nil {
				return err
			}
		}
		e.csv.Flush()
		return e.csv.Error()
	}
	end := "\n]\n"
	if e.n == 0 {
		end = "[]\n"
	}
	_, err := io.WriteString(e.w, end)
	return err
}

// ---------- delete records (AC6) ----------

// DeleteRecordsReq deletes one partition's messages before Offset, or
// before the first message at or after Time (none: every message it holds).
type DeleteRecordsReq struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	To        string `json:"to"` // offset | time
	Offset    int64  `json:"offset,omitempty"`
	Time      int64  `json:"time,omitempty"` // unix ms
}

// DeleteRecords deletes them (Kafka's DeleteRecords) and answers the
// partition's start offset now: the offset chosen.
func (k *KafkaConn) DeleteRecords(ctx context.Context, q DeleteRecordsReq) (int64, error) {
	t, err := k.topic(ctx, q.Topic)
	if err != nil {
		return 0, err
	}
	if _, ok := t.Partitions[q.Partition]; !ok {
		return 0, fmt.Errorf("%s has partitions 0–%d", q.Topic, len(t.Partitions)-1)
	}
	starts, err := k.adm.ListStartOffsets(ctx, q.Topic)
	if err != nil {
		return 0, err
	}
	ends, err := k.adm.ListEndOffsets(ctx, q.Topic)
	if err != nil {
		return 0, err
	}
	s, ok1 := starts.Lookup(q.Topic, q.Partition)
	e, ok2 := ends.Lookup(q.Topic, q.Partition)
	if !ok1 || !ok2 || s.Err != nil || e.Err != nil {
		return 0, fmt.Errorf("the offsets of %s/%d can't be listed: %v", q.Topic, q.Partition, errors.Join(s.Err, e.Err))
	}
	at := q.Offset
	switch q.To {
	case "offset":
	case "time":
		after, err := k.adm.ListOffsetsAfterMilli(ctx, q.Time, q.Topic)
		if err != nil {
			return 0, err
		}
		at = e.Offset // no message at or after that time: every one goes
		if a, ok := after.Lookup(q.Topic, q.Partition); ok && a.Err == nil && a.Offset >= 0 {
			at = a.Offset
		}
	default:
		return 0, fmt.Errorf("delete up to %q? offset or time", q.To)
	}
	if at < s.Offset || at > e.Offset {
		return 0, fmt.Errorf("%s/%d holds offsets %d–%d: choose an offset between them", q.Topic, q.Partition, s.Offset, e.Offset)
	}
	offs := make(kadm.Offsets)
	offs.AddOffset(q.Topic, q.Partition, at, -1)
	rs, err := k.adm.DeleteRecords(ctx, offs)
	if err != nil {
		return 0, err
	}
	r, ok := rs.Lookup(q.Topic, q.Partition)
	if !ok {
		return 0, fmt.Errorf("the broker didn't answer for %s/%d", q.Topic, q.Partition)
	}
	if r.Err != nil {
		return 0, r.Err
	}
	return r.LowWatermark, nil
}
