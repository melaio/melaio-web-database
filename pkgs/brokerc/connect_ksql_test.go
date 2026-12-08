package brokerc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

const fileSource = "org.apache.kafka.connect.file.FileStreamSourceConnector"

// fakeServices is a Kafka Connect, a ksqlDB and a Redpanda Admin API on one
// server (their paths don't meet); delay holds every answer back.
type fakeServices struct {
	srv        *httptest.Server
	quit       chan struct{}
	pushEnded  chan struct{}
	mu         sync.Mutex
	calls      []string // "METHOD /path?query"
	ksql       []string // what /ksql was sent
	configs    map[string]map[string]string
	validated  map[string]string
	transforms map[string]bool
	bundle     string // the debug bundle's status; "": none yet
}

func newFakeServices(t *testing.T, delay time.Duration) *fakeServices {
	t.Helper()
	f := &fakeServices{
		quit: make(chan struct{}), pushEnded: make(chan struct{}),
		configs: map[string]map[string]string{"files": {
			"connector.class": fileSource, "name": "files", "file": "/tmp/in.txt", "topic": "lines", "tasks.max": "2",
			"db.password": "pw-1", "sasl.jaas.config": "jaas-secret",
		}},
		transforms: map[string]bool{"upper": true},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if delay > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-f.quit:
				return
			case <-time.After(delay):
			}
		}
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.RequestURI())
		f.mu.Unlock()
		f.serve(w, r, body)
	}))
	t.Cleanup(f.srv.Close)
	t.Cleanup(func() { close(f.quit) }) // first: a push query still open lets go
	return f
}

func (f *fakeServices) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeServices) lastKsql() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.ksql) == 0 {
		return ""
	}
	return f.ksql[len(f.ksql)-1]
}

func (f *fakeServices) config(name string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.configs[name])
}

func (f *fakeServices) lastValidated() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return maps.Clone(f.validated)
}

func connectorStatus(name string) map[string]any {
	return map[string]any{"name": name, "type": "source", "connector": map[string]any{"state": "RUNNING", "worker_id": "connect:8083"},
		"tasks": []any{
			map[string]any{"id": 1, "state": "FAILED", "worker_id": "connect:8083", "trace": "org.apache.kafka.connect.errors.ConnectException: boom\n\tat Task.poll"},
			map[string]any{"id": 0, "state": "RUNNING", "worker_id": "connect:8083"},
		}}
}

func (f *fakeServices) serve(w http.ResponseWriter, r *http.Request, body []byte) {
	send := func(code int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(v)
	}
	notFound := func(what string) {
		send(http.StatusNotFound, map[string]any{"error_code": 404, "message": what + " not found"})
	}
	p := r.URL.Path
	switch p {
	case "/query-stream": // a push query: two rows, then on until the client goes
		fmt.Fprintln(w, `{"queryId":"q1","columnNames":["ID","AMOUNT"],"columnTypes":["INTEGER","DOUBLE"]}`)
		fmt.Fprintln(w, `[1,9.5]`)
		fmt.Fprintln(w, `[2,3.25]`)
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
			close(f.pushEnded)
		case <-f.quit:
		}
		return
	case "/query": // PRINT: lines of text, then the end
		fmt.Fprint(w, "Key format: KAFKA_STRING\n\nrowtime: 2026/12/08 10:00:00.000 Z, key: a, value: {\"x\":1}, partition: 0\nrowtime: 2026/12/08 10:00:01.000 Z, key: b, value: {\"x\":2}, partition: 0\n")
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(strings.Trim(p, "/"), "/")
	switch {
	case p == "/connectors" && r.Method == http.MethodGet:
		out := map[string]any{}
		for n, c := range f.configs {
			out[n] = map[string]any{"info": map[string]any{"name": n, "type": "source", "config": c}, "status": connectorStatus(n)}
		}
		send(http.StatusOK, out)
	case p == "/connectors" && r.Method == http.MethodPost:
		var in struct {
			Name   string            `json:"name"`
			Config map[string]string `json:"config"`
		}
		_ = json.Unmarshal(body, &in)
		if f.configs[in.Name] != nil {
			send(http.StatusConflict, map[string]any{"error_code": 409, "message": "Connector " + in.Name + " already exists"})
			return
		}
		f.configs[in.Name] = in.Config
		send(http.StatusCreated, in)
	case parts[0] == "connectors" && len(parts) > 1:
		name, rest := parts[1], strings.Join(parts[2:], "/")
		cfg := f.configs[name]
		if cfg == nil {
			notFound("Connector " + name)
			return
		}
		switch {
		case rest == "" && r.Method == http.MethodGet:
			send(http.StatusOK, map[string]any{"name": name, "type": "source", "config": cfg, "tasks": []any{}})
		case rest == "" && r.Method == http.MethodDelete:
			delete(f.configs, name)
			w.WriteHeader(http.StatusNoContent)
		case rest == "status":
			send(http.StatusOK, connectorStatus(name))
		case rest == "config" && r.Method == http.MethodGet:
			send(http.StatusOK, cfg)
		case rest == "config" && r.Method == http.MethodPut:
			var c map[string]string
			_ = json.Unmarshal(body, &c)
			f.configs[name] = c
			send(http.StatusOK, map[string]any{"name": name, "config": c})
		case rest == "pause" || rest == "resume" || rest == "restart":
			w.WriteHeader(http.StatusAccepted)
		case regexp.MustCompile(`^tasks/\d+/restart$`).MatchString(rest):
			w.WriteHeader(http.StatusNoContent)
		default:
			notFound(rest)
		}
	case p == "/connector-plugins":
		send(http.StatusOK, []map[string]string{
			{"class": "org.apache.kafka.connect.mirror.MirrorHeartbeatConnector", "type": "source", "version": "3.9.1"},
			{"class": fileSource, "type": "source", "version": "3.9.1"},
		})
	case strings.HasPrefix(p, "/connector-plugins/") && strings.HasSuffix(p, "/config/validate"):
		var c map[string]string
		_ = json.Unmarshal(body, &c)
		f.validated = c
		var configs []any
		n := 0
		for _, k := range []string{"name", "topic", "file"} {
			var errs []string
			if c[k] == "" && k != "file" {
				errs = append(errs, fmt.Sprintf("Missing required configuration %q which has no default value.", k))
				n++
			}
			configs = append(configs, map[string]any{"definition": map[string]any{"name": k}, "value": map[string]any{"name": k, "value": c[k], "errors": errs}})
		}
		send(http.StatusOK, map[string]any{"name": fileSource, "error_count": n, "configs": configs})
	case p == "/ksql":
		var in struct {
			Ksql string `json:"ksql"`
		}
		_ = json.Unmarshal(body, &in)
		f.ksql = append(f.ksql, in.Ksql)
		up := strings.ToUpper(in.Ksql)
		streams := map[string]any{"@type": "streams", "statementText": "SHOW STREAMS;", "warnings": []any{}, "streams": []any{
			map[string]any{"type": "STREAM", "name": "ORDERS", "topic": "orders", "keyFormat": "KAFKA", "valueFormat": "JSON", "isWindowed": false}}}
		status := func(msg string) []any {
			return []any{map[string]any{"@type": "currentStatus", "statementText": in.Ksql, "commandId": "x", "commandStatus": map[string]any{"status": "SUCCESS", "message": msg}}}
		}
		switch {
		case strings.Contains(up, "SHOW QUERIES"):
			send(http.StatusOK, []any{streams,
				map[string]any{"@type": "tables", "statementText": "SHOW TABLES;", "tables": []any{
					map[string]any{"type": "TABLE", "name": "TOTALS", "topic": "TOTALS", "keyFormat": "KAFKA", "valueFormat": "JSON", "isWindowed": true}}},
				map[string]any{"@type": "queries", "statementText": "SHOW QUERIES;", "queries": []any{
					map[string]any{"queryString": "CREATE TABLE TOTALS AS SELECT ...", "sinks": []string{"TOTALS"}, "id": "CTAS_TOTALS_3", "queryType": "PERSISTENT", "state": "RUNNING"}}},
			})
		case strings.HasPrefix(up, "SHOW STREAMS"):
			send(http.StatusOK, []any{streams})
		case strings.HasPrefix(up, "CREATE"):
			send(http.StatusOK, status("Stream created"))
		case strings.HasPrefix(up, "TERMINATE"):
			send(http.StatusOK, status("Query terminated."))
		default:
			send(http.StatusBadRequest, map[string]any{"@type": "statement_error", "error_code": 40001, "message": "line 1:1: Syntax error", "statementText": in.Ksql})
		}
	case p == "/v1/transform":
		out := []any{}
		for n := range f.transforms {
			out = append(out, map[string]any{"name": n, "input_topic": "in", "output_topics": []string{"out"},
				"status": []any{
					map[string]any{"node_id": 1, "partition": 1, "status": "errored", "lag": 0},
					map[string]any{"node_id": 0, "partition": 0, "status": "running", "lag": 2},
				},
				"environment": []any{map[string]any{"key": "MODE", "value": "env-secret"}}})
		}
		send(http.StatusOK, out)
	case strings.HasPrefix(p, "/v1/transform/") && r.Method == http.MethodDelete:
		name := strings.TrimPrefix(p, "/v1/transform/")
		if !f.transforms[name] {
			notFound("transform " + name)
			return
		}
		delete(f.transforms, name)
		w.WriteHeader(http.StatusOK)
	case p == "/v1/cluster/partition_balancer/status":
		send(http.StatusOK, map[string]any{"status": "ready", "seconds_since_last_tick": 4, "current_reassignments_count": 1,
			"violations": map[string]any{"unavailable_nodes": []int{}, "over_disk_limit_nodes": []int{2}}})
	case p == "/v1/debug/bundle" && r.Method == http.MethodGet:
		if f.bundle == "" { // what Redpanda 24.3 answers before any bundle
			send(http.StatusConflict, map[string]any{"code": 7, "message": "debug bundle process was never started"})
			return
		}
		send(http.StatusOK, map[string]any{"job_id": "c0ffee00-0000-4000-8000-000000000000", "status": f.bundle, "filename": "bundle.zip", "file_size": 4})
	case p == "/v1/debug/bundle" && r.Method == http.MethodPost:
		var in struct {
			JobID string `json:"job_id"`
		}
		_ = json.Unmarshal(body, &in)
		if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(in.JobID) {
			send(http.StatusBadRequest, map[string]any{"message": "job_id isn't a UUID", "code": 400})
			return
		}
		f.bundle = "success"
		send(http.StatusOK, map[string]any{"job_id": in.JobID})
	case p == "/v1/debug/bundle/file/bundle.zip":
		_, _ = w.Write([]byte("PK\x03\x04"))
	default:
		notFound(p)
	}
}

// waitTail is what tl heard once it has n messages or stopped (5 s at most).
func waitTail(tl *Tail, n int) ([]Message, string, bool) {
	deadline := time.Now().Add(5 * time.Second)
	for {
		msgs, why, done := tl.Since(0)
		if len(msgs) >= n || done || time.Now().After(deadline) {
			return msgs, why, done
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// US-P111.7.1/AC1: the connectors of each Connect cluster with their type,
// plugin, state and tasks; a connector's config with its sensitive values
// hidden and its tasks with their traces; pause, resume, restart, restart a
// task and delete reach Connect.
func TestKafkaConnect(t *testing.T) {
	ctx := context.Background()
	f := newFakeServices(t, 0)
	spec := Spec{Driver: Kafka, Params: url.Values{"connect.1.name": {"main"}, "connect.1.url": {f.srv.URL}}.Encode()}

	cls, err := ConnectClusters(ctx, spec)
	if err != nil || len(cls) != 1 || cls[0].Name != "main" || cls[0].Error != "" || len(cls[0].Connectors) != 1 {
		t.Fatalf("%+v %v", cls, err)
	}
	c := cls[0].Connectors[0]
	if c.Name != "files" || c.Type != "source" || c.Plugin != fileSource || c.State != "RUNNING" || len(c.Tasks) != 2 ||
		c.Tasks[0].ID != 0 || c.Tasks[1].State != "FAILED" || c.Tasks[1].Trace != "" {
		t.Fatalf("listed %+v", c)
	}
	info, err := ConnectorOf(ctx, spec, "main", "files")
	if err != nil {
		t.Fatal(err)
	}
	if info.Cluster != "main" || info.Config["db.password"] != ConnectHidden || info.Config["sasl.jaas.config"] != ConnectHidden ||
		info.Config["file"] != "/tmp/in.txt" || info.Config["topic"] != "lines" {
		t.Fatalf("config %v", info.Config)
	}
	if b, _ := json.Marshal(info); bytes.Contains(b, []byte("pw-1")) || bytes.Contains(b, []byte("jaas-secret")) {
		t.Fatalf("a secret in %s", b)
	}
	if !strings.Contains(info.Tasks[1].Trace, "ConnectException: boom") {
		t.Fatalf("tasks %+v", info.Tasks)
	}
	want404 := "Kafka Connect main at " + f.srv.URL + " answered 404 Not Found: Connector nope not found"
	if _, err := ConnectorOf(ctx, spec, "main", "nope"); err == nil || err.Error() != want404 {
		t.Fatalf("missing: %v", err)
	}
	for _, a := range []ConnectActionReq{{Action: "pause"}, {Action: "resume"}, {Action: "restart"}, {Action: "restart-task", Task: 1}, {Action: "delete"}} {
		a.Cluster, a.Name = "main", "files"
		if err := ConnectorAction(ctx, spec, a); err != nil {
			t.Fatalf("%s: %v", a.Action, err)
		}
	}
	for _, want := range []string{"PUT /connectors/files/pause", "PUT /connectors/files/resume", "POST /connectors/files/restart?includeTasks=true",
		"POST /connectors/files/tasks/1/restart", "DELETE /connectors/files"} {
		if !slices.Contains(f.callList(), want) {
			t.Errorf("Connect wasn't asked %s: %v", want, f.callList())
		}
	}
	if cls, err := ConnectClusters(ctx, spec); err != nil || len(cls[0].Connectors) != 0 {
		t.Fatalf("after delete: %+v %v", cls, err)
	}
	if err := ConnectorAction(ctx, spec, ConnectActionReq{Cluster: "main", Name: "files", Action: "stop-it"}); err == nil {
		t.Fatal("an unknown action ran")
	}
	if cls, err := ConnectClusters(ctx, Spec{Driver: Kafka}); err != nil || len(cls) != 0 {
		t.Fatalf("none named: %+v %v", cls, err)
	}
	if _, err := ConnectorOf(ctx, Spec{Driver: Kafka}, "", "x"); !errors.Is(err, ErrNoConnect) {
		t.Fatalf("none named: %v", err)
	}
}

// US-P111.7.1/AC2: a connector created or edited from its config JSON, checked
// by the plugin's validate first: its errors by field, and nothing saved
// while there are some. Values shown hidden keep what the connector has.
func TestKafkaConnectSave(t *testing.T) {
	ctx := context.Background()
	f := newFakeServices(t, 0)
	spec := Spec{Driver: Kafka, Params: url.Values{"connect.1.name": {"main"}, "connect.1.url": {f.srv.URL}}.Encode()}
	save := func(name string, create bool, cfg map[string]string) (ConnectValidation, error) {
		return SaveConnector(ctx, spec, ConnectorSaveReq{Cluster: "main", Name: name, Create: create, Config: cfg})
	}

	v, err := save("more", true, map[string]string{"connector.class": fileSource, "file": "/tmp/more.txt"})
	if err != nil || v.Saved || v.ErrorCount != 1 || len(v.Errors) != 1 || len(v.Errors["topic"]) != 1 ||
		!strings.Contains(v.Errors["topic"][0], `Missing required configuration "topic"`) {
		t.Fatalf("%+v %v", v, err)
	}
	if slices.Contains(f.callList(), "POST /connectors") {
		t.Fatal("saved a config with errors")
	}
	v, err = save("more", true, map[string]string{"connector.class": fileSource, "file": "/tmp/more.txt", "topic": "more"})
	if err != nil || !v.Saved || v.ErrorCount != 0 || f.config("more")["name"] != "more" || f.config("more")["topic"] != "more" {
		t.Fatalf("%+v %v %v", v, err, f.config("more"))
	}

	info, err := ConnectorOf(ctx, spec, "main", "files")
	if err != nil {
		t.Fatal(err)
	}
	cfg := maps.Clone(info.Config)
	cfg["topic"] = "lines-2"
	if v, err := ValidateConnector(ctx, spec, ConnectorSaveReq{Cluster: "main", Name: "files", Config: cfg}); err != nil || v.ErrorCount != 0 || f.lastValidated()["db.password"] != "pw-1" {
		t.Fatalf("validate %+v %v %v", v, err, f.lastValidated())
	}
	if v, err := save("files", false, cfg); err != nil || !v.Saved {
		t.Fatalf("edit %+v %v", v, err)
	}
	if got := f.config("files"); got["db.password"] != "pw-1" || got["sasl.jaas.config"] != "jaas-secret" || got["topic"] != "lines-2" {
		t.Fatalf("saved %v", got)
	}

	if _, err := save("x", true, map[string]string{"connector.class": fileSource, "topic": "t", "db.password": ConnectHidden}); err == nil || !strings.Contains(err.Error(), "type the value of db.password") {
		t.Fatalf("new with a hidden value: %v", err)
	}
	if _, err := save("more", true, map[string]string{"connector.class": fileSource, "topic": "more"}); err == nil || !strings.Contains(err.Error(), "answered 409 Conflict: Connector more already exists") {
		t.Fatalf("created twice: %v", err)
	}
	if _, err := save("y", true, map[string]string{"topic": "t"}); err == nil || !strings.Contains(err.Error(), "connector.class") {
		t.Fatalf("no plugin: %v", err)
	}
	plugins, err := ConnectPlugins(ctx, spec, "main")
	if err != nil || len(plugins) != 2 || plugins[0].Class != fileSource || plugins[0].Type != "source" {
		t.Fatalf("plugins %+v %v", plugins, err)
	}
}

// US-P111.7.1/AC3: ksqlDB's streams, tables and queries; statements run; a
// push query's rows as they come, and Stop ends it on ksqlDB too; PRINT; a
// query terminated.
func TestKsql(t *testing.T) {
	ctx := context.Background()
	f := newFakeServices(t, 0)
	spec := Spec{Driver: Kafka, Params: url.Values{"ksql.url": {f.srv.URL}}.Encode()}

	l, err := KsqlInfo(ctx, spec)
	if err != nil || !l.Configured || len(l.Streams) != 1 || l.Streams[0].Name != "ORDERS" || l.Streams[0].Topic != "orders" ||
		len(l.Tables) != 1 || !l.Tables[0].Windowed || len(l.Queries) != 1 || l.Queries[0].ID != "CTAS_TOTALS_3" || l.Queries[0].State != "RUNNING" {
		t.Fatalf("%+v %v", l, err)
	}
	create := "CREATE STREAM s (id INT) WITH (kafka_topic='s', value_format='JSON', partitions=1)"
	res, err := KsqlRun(ctx, spec, KsqlReq{SQL: create})
	if err != nil || len(res) != 1 || res[0].Type != "currentStatus" || res[0].Message != "Stream created" || f.lastKsql() != create+";" {
		t.Fatalf("%+v %v %q", res, err, f.lastKsql())
	}
	res, err = KsqlRun(ctx, spec, KsqlReq{SQL: "show streams; -- the streams"})
	if err != nil || len(res) != 1 || res[0].List != "streams" || len(res[0].Rows) != 1 || !strings.Contains(res[0].JSON, `"ORDERS"`) {
		t.Fatalf("%+v %v", res, err)
	}
	if i := slices.Index(res[0].Columns, "name"); i != 0 || res[0].Rows[0][i] != "ORDERS" {
		t.Fatalf("columns %v rows %v", res[0].Columns, res[0].Rows)
	}
	if _, err := KsqlRun(ctx, spec, KsqlReq{SQL: "SELEC x;"}); err == nil || err.Error() != "ksqlDB at "+f.srv.URL+" answered 400 Bad Request: line 1:1: Syntax error" {
		t.Fatalf("bad statement: %v", err)
	}

	tl, head, err := KsqlStream(ctx, spec, KsqlReq{SQL: "SELECT * FROM orders EMIT CHANGES;", Properties: map[string]string{"auto.offset.reset": "earliest"}})
	if err != nil || head.QueryID != "q1" || !slices.Equal(head.Columns, []string{"ID", "AMOUNT"}) || head.Print {
		t.Fatalf("%+v %v", head, err)
	}
	msgs, why, done := waitTail(tl, 2)
	if len(msgs) != 2 || msgs[0].Value != "[1,9.5]" || msgs[1].Value != "[2,3.25]" || why != "" || done {
		t.Fatalf("%+v %q %v", msgs, why, done)
	}
	tl.Close()
	select {
	case <-f.pushEnded:
	case <-time.After(5 * time.Second):
		t.Fatal("ksqlDB never saw the push query stop")
	}

	tl, head, err = KsqlStream(ctx, spec, KsqlReq{SQL: "PRINT 'orders' FROM BEGINNING LIMIT 2;"})
	if err != nil || !head.Print {
		t.Fatalf("%+v %v", head, err)
	}
	msgs, why, done = waitTail(tl, 3)
	if len(msgs) != 3 || !strings.HasPrefix(msgs[1].Value, "rowtime:") || why != "" || !done {
		t.Fatalf("print %+v %q %v", msgs, why, done)
	}
	tl.Close()

	if err := KsqlTerminate(ctx, spec, "CTAS_TOTALS_3"); err != nil || f.lastKsql() != "TERMINATE CTAS_TOTALS_3;" {
		t.Fatalf("terminate: %v %q", err, f.lastKsql())
	}
	if err := KsqlTerminate(ctx, spec, "X; DROP STREAM ORDERS"); err == nil {
		t.Fatal("terminated a statement")
	}
	for _, sql := range []string{"SHOW STREAMS;", "SELECT * FROM a EMIT CHANGES; DROP STREAM a;", ""} {
		if _, _, err := KsqlStream(ctx, spec, KsqlReq{SQL: sql}); err == nil {
			t.Errorf("%q streamed", sql)
		}
	}
	if l, err := KsqlInfo(ctx, Spec{Driver: Kafka}); err != nil || l.Configured || l.Streams == nil {
		t.Fatalf("none named: %+v %v", l, err)
	}
	if _, err := KsqlRun(ctx, Spec{Driver: Kafka}, KsqlReq{SQL: "SHOW STREAMS;"}); !errors.Is(err, ErrNoKsql) {
		t.Fatalf("none named: %v", err)
	}
}

// US-P111.7.1/AC6: which statements only read (Query on the web); any other
// needs DDL, and so does what a quote or a comment could hide.
func TestKsqlReadOnly(t *testing.T) {
	for sql, want := range map[string]bool{
		"SELECT * FROM x EMIT CHANGES;":                           true,
		"show streams; LIST TOPICS; describe orders extended;":    true,
		"PRINT 'orders' FROM BEGINNING;":                          true,
		"-- just looking\nSHOW QUERIES;":                          true,
		"SELECT 'it''s' FROM x;":                                  true,
		"CREATE STREAM s AS SELECT * FROM x;":                     false,
		"SHOW STREAMS; DROP STREAM x;":                            false,
		"TERMINATE CSAS_X_1;":                                     false,
		"INSERT INTO x VALUES (1);":                               false,
		"EXPLAIN CSAS_X_1;":                                       false,
		"SELECT * FROM x WHERE a = '; DROP STREAM x';":            false,
		"SHOW STREAMS /* ; DROP STREAM x */;":                     false,
		"SHOW STREAMS \"; DROP STREAM x; \";":                    false,
		"":                                                        false,
		" ; ":                                                     false,
	} {
		if got := KsqlReadOnly(sql); got != want {
			t.Errorf("KsqlReadOnly(%q) = %v", sql, got)
		}
	}
}

// US-P111.7.1/AC4: data transforms with their status by partition (their
// environment's values left out), deleted; the partition balancer; a debug
// bundle started and downloaded.
func TestRedpandaAdmin(t *testing.T) {
	ctx := context.Background()
	f := newFakeServices(t, 0)
	spec := Spec{Driver: Kafka, Params: url.Values{"rpadmin.url": {f.srv.URL}}.Encode()}

	rp, err := RedpandaOf(ctx, spec)
	if err != nil || !rp.Configured || rp.TransformsError != "" || rp.BalancerError != "" || rp.BundleError != "" || rp.Bundle != nil || len(rp.Transforms) != 1 {
		t.Fatalf("%+v %v", rp, err)
	}
	tf := rp.Transforms[0]
	if tf.Name != "upper" || tf.Input != "in" || !slices.Equal(tf.Outputs, []string{"out"}) || !slices.Equal(tf.Env, []string{"MODE"}) || len(tf.Partitions) != 2 ||
		tf.Partitions[0] != (TransformPartition{Node: 0, Partition: 0, Status: "running", Lag: 2}) || tf.Partitions[1].Status != "errored" {
		t.Fatalf("transform %+v", tf)
	}
	if b, _ := json.Marshal(rp); bytes.Contains(b, []byte("env-secret")) {
		t.Fatalf("an environment value in %s", b)
	}
	if b := rp.Balancer; b == nil || b.Status != "ready" || b.Reassignments != 1 || b.SecondsSinceLastTick != 4 || !slices.Equal(b.OverDiskLimitNodes, []int{2}) || b.UnavailableNodes == nil {
		t.Fatalf("balancer %+v", b)
	}
	if err := DeleteTransform(ctx, spec, "upper"); err != nil {
		t.Fatal(err)
	}
	if rp, _ := RedpandaOf(ctx, spec); len(rp.Transforms) != 0 {
		t.Fatalf("after delete: %+v", rp.Transforms)
	}
	if err := DeleteTransform(ctx, spec, "upper"); err == nil || err.Error() != "Redpanda Admin API at "+f.srv.URL+" answered 404 Not Found: transform upper not found" {
		t.Fatalf("deleted twice: %v", err)
	}
	b, err := StartDebugBundle(ctx, spec)
	if err != nil || b.Status != "running" || len(b.JobID) != 36 {
		t.Fatalf("%+v %v", b, err)
	}
	if rp, _ = RedpandaOf(ctx, spec); rp.Bundle == nil || rp.Bundle.Status != "success" || rp.Bundle.Filename != "bundle.zip" {
		t.Fatalf("bundle %+v %s", rp.Bundle, rp.BundleError)
	}
	var buf bytes.Buffer
	if n, err := DownloadDebugBundle(ctx, spec, "bundle.zip", &buf); err != nil || n != 4 || buf.String() != "PK\x03\x04" {
		t.Fatalf("download: %d %q %v", n, buf.String(), err)
	}
	for _, bad := range []string{"", "../etc/passwd", "a/b.zip"} {
		if _, err := DownloadDebugBundle(ctx, spec, bad, &buf); err == nil {
			t.Errorf("downloaded %q", bad)
		}
	}
	if rp, err := RedpandaOf(ctx, Spec{Driver: Kafka}); err != nil || rp.Configured || rp.Transforms == nil {
		t.Fatalf("none named: %+v %v", rp, err)
	}
	if err := DeleteTransform(ctx, Spec{Driver: Kafka}, "x"); !errors.Is(err, ErrNoRedpandaAdmin) {
		t.Fatalf("none named: %v", err)
	}
}

// US-P111.7.1/AC5, NFR-P111.3: a service that doesn't answer is named, in
// time, and the others still answer.
func TestKafkaServicesTimeOut(t *testing.T) {
	old := serviceTimeout
	serviceTimeout = 300 * time.Millisecond
	t.Cleanup(func() { serviceTimeout = old })
	ctx := context.Background()
	good := newFakeServices(t, 0)
	slow := newFakeServices(t, 5*time.Second)
	spec := Spec{Driver: Kafka, Params: url.Values{
		"connect.1.name": {"main"}, "connect.1.url": {good.srv.URL},
		"connect.2.name": {"slow"}, "connect.2.url": {slow.srv.URL},
		"ksql.url": {slow.srv.URL}, "rpadmin.url": {slow.srv.URL},
	}.Encode()}
	silent := func(what string) string { return what + " at " + slow.srv.URL + " didn't answer in 300ms" }
	start := time.Now()

	cls, err := ConnectClusters(ctx, spec)
	if err != nil || len(cls) != 2 || cls[0].Error != "" || len(cls[0].Connectors) != 1 || cls[1].Error != silent("Kafka Connect slow") {
		t.Fatalf("%+v %v", cls, err)
	}
	if _, err := ConnectorOf(ctx, spec, "slow", "files"); err == nil || err.Error() != silent("Kafka Connect slow") {
		t.Fatalf("slow connector: %v", err)
	}
	if _, err := ConnectorOf(ctx, spec, "main", "files"); err != nil {
		t.Fatalf("the other cluster: %v", err)
	}
	if _, err := KsqlInfo(ctx, spec); err == nil || err.Error() != silent("ksqlDB") {
		t.Fatalf("ksqlDB: %v", err)
	}
	if _, _, err := KsqlStream(ctx, spec, KsqlReq{SQL: "SELECT * FROM orders EMIT CHANGES;"}); err == nil || err.Error() != silent("ksqlDB") {
		t.Fatalf("push query: %v", err)
	}
	rp, err := RedpandaOf(ctx, spec)
	if err != nil || rp.TransformsError != silent("Redpanda Admin API") || rp.BalancerError != silent("Redpanda Admin API") || rp.BundleError != silent("Redpanda Admin API") {
		t.Fatalf("%+v %v", rp, err)
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Fatalf("took %s", took)
	}
}
