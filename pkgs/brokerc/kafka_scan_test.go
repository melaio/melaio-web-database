package brokerc

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// publishN sends n messages: key kI, value {"amount": I*30}, header source
// web (even I) or app (odd I).
func publishN(t *testing.T, k *KafkaConn, topic string, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		src := "app"
		if i%2 == 0 {
			src = "web"
		}
		req := PublishReq{Topic: topic, Partition: -1, Key: fmt.Sprintf("k%d", i), Value: fmt.Sprintf(`{"amount":%d}`, i*30), Headers: []Header{{Key: "source", Value: src}}}
		if _, err := k.Publish(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
}

func startScan(t *testing.T, k *KafkaConn, topic, filter string, limit int) *Tail {
	t.Helper()
	tl, err := k.Scan(context.Background(), ScanReq{ReadReq: ReadReq{Topic: topic, Partition: -1, From: "start", Limit: limit}, Filter: filter})
	if err != nil {
		t.Fatalf("%q: %v", filter, err)
	}
	return tl
}

// waitScan waits for a scan to stop: its matches and counts.
func waitScan(t *testing.T, tl *Tail) ([]Message, ScanStats) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if p := tl.Progress(); p.Stop != "" {
			msgs, why, _ := tl.Since(0)
			if why != "" {
				t.Fatalf("the scan failed: %s", why)
			}
			return msgs, *p
		}
	}
	t.Fatal("the scan didn't stop in 30 s")
	return nil, ScanStats{}
}

// scanAll scans topic from the start and waits for it to stop.
func scanAll(t *testing.T, k *KafkaConn, topic, filter string, limit int) ([]Message, ScanStats) {
	t.Helper()
	tl := startScan(t, k, topic, filter, limit)
	defer tl.Close()
	return waitScan(t, tl)
}

func offsetsOf(ms []Message) []int64 {
	out := []int64{}
	for _, m := range ms {
		out = append(out, m.Offset)
	}
	return out
}

// US-P111.3.1/AC1: the filter sees key, value (JSON parsed), headers,
// partition, offset and timestamp; the scan keeps at most limit matches and
// counts what it scanned and matched.
func TestScanFilter(t *testing.T) {
	k := fakeKafka(t, "", "orders")
	publishN(t, k, "orders", 10)
	msgs, st := scanAll(t, k, "orders", `value.amount > 100 && headers.source == "web"`, 100)
	if got := offsetsOf(msgs); !slices.Equal(got, []int64{4, 6, 8}) || st.Scanned != 10 || st.Matched != 3 || st.Errors != 0 || st.Stop != StopEnd || st.Ms < 0 {
		t.Fatalf("%v %+v", got, st)
	}
	for _, f := range []string{
		`key == "k3" && partition == 0 && offset == 3 && timestamp > 1600000000000`,
		"let a = value.amount;\nconst b = 90;\na == b", // a let of its own on each message
	} {
		if msgs, st := scanAll(t, k, "orders", f, 100); !slices.Equal(offsetsOf(msgs), []int64{3}) || st.Errors != 0 || st.Matched != 1 {
			t.Fatalf("%q: %v %+v", f, offsetsOf(msgs), st)
		}
	}
	if msgs, st := scanAll(t, k, "orders", "true", 4); !slices.Equal(offsetsOf(msgs), []int64{0, 1, 2, 3}) || st.Stop != StopLimit || st.Scanned != 4 {
		t.Fatalf("limit: %v %+v", offsetsOf(msgs), st)
	}
}

// US-P111.3.1/AC3: a filter that doesn't parse is refused with its line and
// column before anything is read; a message the filter fails on is skipped
// and counted.
func TestScanFilterSyntax(t *testing.T) {
	k := fakeKafka(t, "", "orders")
	for _, tc := range []struct {
		src  string
		line int
	}{
		{"value.amount >", 1},
		{"value.amount > 100 &&\n  headers.source == )", 2},
		{"let a = 1;\nlet a = 2;\na", 2},
	} {
		tl, err := k.Scan(context.Background(), ScanReq{ReadReq: ReadReq{Topic: "orders", Partition: -1, From: "start"}, Filter: tc.src})
		var se *FilterSyntaxError
		if tl != nil || !errors.As(err, &se) || se.Line != tc.line || se.Column < 1 || !strings.Contains(err.Error(), fmt.Sprintf("line %d, column %d", se.Line, se.Column)) {
			t.Errorf("%q: %v", tc.src, err)
		}
	}
	for _, v := range []string{order, `{"id":8}`, order, `{"id":9}`} {
		if _, err := k.Publish(context.Background(), PublishReq{Topic: "orders", Partition: -1, Value: v}); err != nil {
			t.Fatal(err)
		}
	}
	msgs, st := scanAll(t, k, "orders", `value.customer.email.endsWith("@example.com")`, 100)
	if !slices.Equal(offsetsOf(msgs), []int64{0, 2}) || st.Scanned != 4 || st.Matched != 2 || st.Errors != 2 || !strings.Contains(st.Error, "TypeError") || st.Stop != StopEnd {
		t.Fatalf("%v %+v", offsetsOf(msgs), st)
	}
}

// US-P111.3.1/AC4: the filter reaches neither the network nor files, and a
// run over 50 ms is stopped and counted as an error. While it scans, the
// counts and the time so far are there (AC1).
func TestScanSandbox(t *testing.T) {
	k := fakeKafka(t, "", "orders")
	publishN(t, k, "orders", 3)
	none := `typeof require == "undefined" && typeof fetch == "undefined" && typeof XMLHttpRequest == "undefined" && typeof process == "undefined" && typeof Deno == "undefined"`
	if msgs, st := scanAll(t, k, "orders", none, 100); len(msgs) != 3 || st.Errors != 0 {
		t.Fatalf("%v %+v", offsetsOf(msgs), st)
	}
	for _, f := range []string{`require("fs").readFileSync("/etc/hosts")`, `fetch("http://example.com")`, `new XMLHttpRequest()`, `process.env.HOME`} {
		if msgs, st := scanAll(t, k, "orders", f, 100); len(msgs) != 0 || st.Errors != 3 || !strings.Contains(st.Error, "ReferenceError") {
			t.Fatalf("%q: %v %+v", f, offsetsOf(msgs), st)
		}
	}
	start := time.Now()
	tl := startScan(t, k, "orders", "while (true) {}", 100)
	defer tl.Close()
	time.Sleep(70 * time.Millisecond)
	if p := tl.Progress(); p.Stop != "" || p.Ms < 50 {
		t.Fatalf("while it scans: %+v", p)
	}
	msgs, st := waitScan(t, tl)
	if len(msgs) != 0 || st.Errors != 3 || !strings.Contains(st.Error, "ran over 50ms") || st.Stop != StopEnd {
		t.Fatalf("%+v", st)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("3 endless runs took %s", took)
	}
}

// US-P111.3.1/AC2: a scan stops at the end, at scanMaxMessages (100 000), at
// scanMaxTime (60 s), at limit (TestScanFilter) or when stopped, and says why.
func TestScanBounds(t *testing.T) {
	if scanMaxMessages != 100_000 || scanMaxTime != 60*time.Second || filterTimeout != 50*time.Millisecond {
		t.Fatalf("bounds: %d messages, %s, %s a message", scanMaxMessages, scanMaxTime, filterTimeout)
	}
	k := fakeKafka(t, "", "orders")
	publishN(t, k, "orders", 8)
	if _, st := scanAll(t, k, "orders", "false", 100); st.Stop != StopEnd || st.Scanned != 8 {
		t.Fatalf("end: %+v", st)
	}

	maxN, maxT := scanMaxMessages, scanMaxTime
	t.Cleanup(func() { scanMaxMessages, scanMaxTime = maxN, maxT })
	scanMaxMessages = 5
	if _, st := scanAll(t, k, "orders", "false", 100); st.Stop != StopMax || st.Scanned != 5 {
		t.Fatalf("max: %+v", st)
	}
	scanMaxMessages = maxN

	scanMaxTime = 120 * time.Millisecond
	if _, st := scanAll(t, k, "orders", "while (true) {}", 100); st.Stop != StopTime || st.Scanned >= 8 {
		t.Fatalf("time: %+v", st)
	}
	scanMaxTime = maxT

	tl := startScan(t, k, "orders", "while (true) {}", 100)
	time.Sleep(80 * time.Millisecond)
	tl.Close()
	for deadline := time.Now().Add(10 * time.Second); tl.Progress().Stop == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the stopped scan didn't end")
		}
	}
	if st := tl.Progress(); st.Stop != StopStopped || st.Scanned >= 8 {
		t.Fatalf("stopped: %+v", st)
	}
}

// US-P5.1.1: runaway recursion is a JS error, not a Go stack overflow, and
// a panic inside the engine fails that message only; the next one runs on a
// fresh runtime.
func TestScanFilterCrash(t *testing.T) {
	f, err := newFilter("function f(n) { return f(n + 1) }\nf(0)")
	if err != nil {
		t.Fatal(err)
	}
	// Each message is counted as the scan counts it: an error, and the scan
	// goes on to the next one.
	var s ScanStats
	m := Message{Value: "{}"}
	for range 2 {
		hit, err := f.match(m)
		s.count(m, hit, err)
		if hit || err == nil || !strings.Contains(err.Error(), "call stack") {
			t.Fatalf("recursion: %v %v", hit, err)
		}
	}
	if s.Scanned != 2 || s.Errors != 2 || !strings.Contains(s.Error, "call stack") {
		t.Fatalf("recursion stats: %+v", s)
	}

	f, err = newFilter("boom()")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.vm.Set("boom", func() { panic("engine bug") }); err != nil {
		t.Fatal(err)
	}
	old := f.vm
	s = ScanStats{}
	hit, err := f.match(m)
	s.count(m, hit, err)
	if hit || err == nil || !strings.Contains(err.Error(), "the filter crashed the script engine: engine bug") {
		t.Fatalf("panic: %v %v", hit, err)
	}
	if s.Errors != 1 || !strings.Contains(s.Error, "the filter crashed the script engine") {
		t.Fatalf("panic stats: %+v", s)
	}
	if f.vm == old {
		t.Fatal("the runtime wasn't replaced after a panic")
	}
	// The fresh runtime has no boom: a plain JS error now.
	if _, err := f.match(Message{Value: "{}"}); err == nil || !strings.Contains(err.Error(), "ReferenceError") {
		t.Fatalf("after the panic: %v", err)
	}

	f, err = newFilter(`value.amount > 1`)
	if err != nil {
		t.Fatal(err)
	}
	if hit, err := f.match(Message{Value: `{"amount":2}`}); !hit || err != nil {
		t.Fatalf("plain filter: %v %v", hit, err)
	}
}

// US-P111.3.1/AC5: the results shown, or every match of a filtered scan, go
// out as JSON or CSV with partition, offset, timestamp, key, value and
// headers, decoded and masked: the file holds no original value.
func TestExport(t *testing.T) {
	k := fakeKafka(t, maskParams().Encode(), "orders")
	ctx := context.Background()
	for _, v := range []string{order, order, order, `{"id":8}`} {
		if _, err := k.Publish(ctx, PublishReq{Topic: "orders", Partition: -1, Key: "user-42", Value: v, Headers: []Header{{Key: "trace", Value: "t1"}}}); err != nil {
			t.Fatal(err)
		}
	}
	scan := &ScanReq{ReadReq: ReadReq{Topic: "orders", Partition: -1, From: "start"}, Filter: "value.id == 7"}
	var buf bytes.Buffer
	res, err := k.Export(ctx, ExportReq{Format: ExportJSON, Scan: scan}, &buf)
	if err != nil || res.Messages != 3 || res.Scan == nil || res.Scan.Scanned != 4 || res.Scan.Matched != 3 || res.Scan.Stop != StopEnd {
		t.Fatalf("%+v %v", res, err)
	}
	noSecrets(t, buf.String())
	var rows []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rows); err != nil || len(rows) != 3 {
		t.Fatalf("%v: %s", err, buf.String())
	}
	for i, row := range rows {
		keys := []string{}
		for key := range row {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		val, _ := row["value"].(string)
		h, _ := json.Marshal(row["headers"])
		if !slices.Equal(keys, []string{"headers", "key", "offset", "partition", "timestamp", "value"}) || row["offset"] != float64(i) || row["key"] != "***" ||
			!strings.Contains(val, `"***"`) || string(h) != `[{"key":"trace","value":"t1"}]` {
			t.Fatalf("row %d: %v", i, row)
		}
	}

	shown, err := k.Read(ctx, ReadReq{Topic: "orders", Partition: -1, From: "start", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	if res, err := k.Export(ctx, ExportReq{Format: ExportCSV, Messages: shown.Messages}, &buf); err != nil || res.Messages != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	noSecrets(t, buf.String())
	recs, err := csv.NewReader(bytes.NewReader(buf.Bytes())).ReadAll()
	if err != nil || len(recs) != 3 || !slices.Equal(recs[0], exportColumns) || recs[1][1] != "0" || recs[2][1] != "1" || recs[1][3] != "***" || !strings.Contains(recs[1][4], "4***1") {
		t.Fatalf("%v %q", err, recs)
	}
	if _, err := k.Export(ctx, ExportReq{Format: "xml"}, &buf); err == nil {
		t.Fatal("xml was exported")
	}
}

// US-P111.3.1/AC6: deleting records up to an offset, or a time, leaves the
// partition starting exactly there; an offset outside it is refused.
func TestDeleteRecords(t *testing.T) {
	k := fakeKafka(t, "", "orders")
	ctx := context.Background()
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	for i := 0; i < 10; i++ {
		r := &kgo.Record{Topic: "orders", Value: []byte(fmt.Sprint(i)), Timestamp: base.Add(time.Duration(i) * time.Second)}
		if err := k.cl.ProduceSync(ctx, r).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
	start := func() int64 {
		t.Helper()
		s, err := k.adm.ListStartOffsets(ctx, "orders")
		if err != nil {
			t.Fatal(err)
		}
		o, _ := s.Lookup("orders", 0)
		return o.Offset
	}
	if got, err := k.DeleteRecords(ctx, DeleteRecordsReq{Topic: "orders", Partition: 0, To: "offset", Offset: 4}); err != nil || got != 4 || start() != 4 {
		t.Fatalf("offset 4: %d %v, start %d", got, err, start())
	}
	if got, err := k.DeleteRecords(ctx, DeleteRecordsReq{Topic: "orders", Partition: 0, To: "time", Time: base.Add(7 * time.Second).UnixMilli()}); err != nil || got != 7 || start() != 7 {
		t.Fatalf("time of offset 7: %d %v, start %d", got, err, start())
	}
	for _, bad := range []DeleteRecordsReq{
		{Topic: "orders", Partition: 0, To: "offset", Offset: 11},
		{Topic: "orders", Partition: 0, To: "offset", Offset: 2},
		{Topic: "orders", Partition: 3, To: "offset", Offset: 8},
		{Topic: "orders", Partition: 0, To: "end"},
		{Topic: "nope", Partition: 0, To: "offset", Offset: 1},
	} {
		if _, err := k.DeleteRecords(ctx, bad); err == nil {
			t.Errorf("%+v was done", bad)
		}
	}
	if start() != 7 {
		t.Fatalf("start after refused deletes: %d", start())
	}
}
