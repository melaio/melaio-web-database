// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/twmb/franz-go/pkg/kfake"
)

// US-P111.7.1/AC6: on the web, seeing Connect, ksqlDB and Redpanda needs
// Browse; a ksqlDB SELECT, SHOW, DESCRIBE, LIST or PRINT needs Query; a
// connector change, any other ksqlDB statement and every Redpanda action
// need DDL. Without it: 403, audited Denied, and the service never asked.
func TestKafkaServicesOverAPI(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	svc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		asked = append(asked, r.Method+" "+r.URL.Path+" "+string(body))
		mu.Unlock()
		switch r.URL.Path {
		case "/connectors":
			fmt.Fprint(w, `{"files":{"info":{"name":"files","type":"source","config":{"connector.class":"FileStreamSource"}},"status":{"connector":{"state":"RUNNING"},"tasks":[]}}}`)
		case "/connectors/files/pause":
			w.WriteHeader(http.StatusAccepted)
		case "/ksql":
			fmt.Fprint(w, `[{"@type":"currentStatus","statementText":"x","commandStatus":{"status":"SUCCESS","message":"done"}}]`)
		case "/query-stream":
			fmt.Fprintln(w, `{"queryId":"q1","columnNames":["ID"],"columnTypes":["INTEGER"]}`)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/v1/transform":
			fmt.Fprint(w, `[]`)
		case "/v1/cluster/partition_balancer/status":
			fmt.Fprint(w, `{"status":"ready"}`)
		case "/v1/transform/upper":
			w.WriteHeader(http.StatusOK)
		case "/v1/debug/bundle":
			fmt.Fprint(w, `{"job_id":"j","status":"running"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer svc.Close()
	count := func(part string) int {
		mu.Lock()
		defer mu.Unlock()
		n := 0
		for _, a := range asked {
			if strings.Contains(a, part) {
				n++
			}
		}
		return n
	}

	cl, err := kfake.NewCluster(kfake.NumBrokers(1))
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	host, port, _ := net.SplitHostPort(cl.ListenAddrs()[0])
	p, _ := strconv.Atoi(port)

	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	in := driverInput(t, root, "k", "kafka")
	in["host"], in["port"], in["database"] = host, p, ""
	in["params"] = url.Values{"sasl": {"none"}, "connect.1.name": {"main"}, "connect.1.url": {svc.URL}, "ksql.url": {svc.URL}, "rpadmin.url": {svc.URL}}.Encode()
	in["profiles"] = []map[string]any{{"name": "rw", "user": "app", "secret": "secret-k"}}
	connID := createConnection(t, e, admin, in)["id"].(string)

	member := func(email, role string, functions ...string) *session {
		t.Helper()
		s := e.inviteAndAccept(admin, email)
		r := makeRole(t, e, admin, role, roleGrant(connID, []string{"*"}, functions, "rw"))
		if w := e.request("POST", "/api/roles/"+r["id"].(string)+"/assignments", map[string]string{"userId": s.user["id"].(string)}, admin, nil); w.Code != http.StatusOK {
			t.Fatalf("assign %s: %d %s", role, w.Code, w.Body)
		}
		return s
	}
	viewer := member("viewer@example.com", "kafka-browse", "browse")
	querier := member("querier@example.com", "kafka-query", "browse", "query")
	ddl := member("ddl@example.com", "kafka-ddl", "browse", "query", "ddl")
	op := func(s *session, name string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body["connection"] = connID
		return e.request("POST", "/api/broker/"+name, body, s, nil)
	}
	call := func(s *session, name string, body map[string]any) any {
		t.Helper()
		w := op(s, name, body)
		var out any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body)
		}
		return out
	}
	denied := func(s *session, fn string) int {
		n := 0
		for _, r := range auditRows(t, e, "API-BROKER-OP") {
			if r.UserID == s.user["id"] && r.Result == audit.Denied && r.Function == fn && r.Connection == connID {
				n++
			}
		}
		return n
	}
	sql := func(s string) map[string]any { return map[string]any{"req": map[string]any{"sql": s}} }
	show := "SHOW STREAMS;"
	create := "CREATE STREAM s (id INT) WITH (kafka_topic='s', value_format='JSON');"
	sel := "SELECT * FROM s EMIT CHANGES;"

	// Browse sees, and runs no statement, not even one that only reads.
	for _, name := range []string{"KafkaConnectClusters", "KafkaKsqlInfo", "KafkaRedpanda"} {
		call(viewer, name, map[string]any{})
	}
	before := denied(viewer, "query")
	for _, name := range []string{"KafkaKsql", "KafkaKsqlStream"} {
		if w := op(viewer, name, sql(show)); w.Code != http.StatusForbidden {
			t.Errorf("viewer %s: %d %s", name, w.Code, w.Body)
		}
	}
	if got := denied(viewer, "query"); got != before+2 {
		t.Errorf("viewer denied query %d times, want %d", got, before+2)
	}

	// Query: reads run; any other statement, connector or Redpanda change is refused.
	ddlOps := []struct {
		name string
		body map[string]any
	}{
		{"KafkaConnectorValidate", map[string]any{"req": map[string]any{"cluster": "main", "name": "x", "create": true, "config": map[string]any{"connector.class": "FileStreamSource"}}}},
		{"KafkaConnectorSave", map[string]any{"req": map[string]any{"cluster": "main", "name": "x", "create": true, "config": map[string]any{"connector.class": "FileStreamSource"}}}},
		{"KafkaConnectorAction", map[string]any{"req": map[string]any{"cluster": "main", "name": "files", "action": "pause"}}},
		{"KafkaKsqlTerminate", map[string]any{"query": "CSAS_S_1"}},
		{"KafkaTransformDelete", map[string]any{"name": "upper"}},
		{"KafkaDebugBundleStart", map[string]any{}},
		{"KafkaDebugBundleDownload", map[string]any{"filename": "b.zip"}},
		{"KafkaKsql", sql(create)},
		{"KafkaKsql", sql("SHOW STREAMS; DROP STREAM s;")},
	}
	before = denied(querier, "ddl")
	for _, x := range ddlOps {
		if w := op(querier, x.name, x.body); w.Code != http.StatusForbidden {
			t.Errorf("querier %s: %d %s", x.name, w.Code, w.Body)
		}
	}
	if got := denied(querier, "ddl"); got != before+len(ddlOps) {
		t.Errorf("querier denied ddl %d times, want %d", got, before+len(ddlOps))
	}
	call(querier, "KafkaKsql", sql(show))
	st := call(querier, "KafkaKsqlStream", sql(sel)).(map[string]any)
	if st["tail"] == "" || st["queryId"] != "q1" {
		t.Fatalf("stream: %v", st)
	}
	call(querier, "BrokerUntail", map[string]any{"tail": st["tail"]})
	if w := op(querier, "KafkaKsqlStream", sql("DROP STREAM s;")); w.Code != http.StatusBadRequest {
		t.Errorf("a DROP streamed: %d %s", w.Code, w.Body)
	}
	if n := count("CREATE STREAM") + count("DROP STREAM") + count("/pause") + count("DELETE /v1/transform/") + count("POST /v1/debug/bundle"); n != 0 {
		t.Fatalf("a refused op reached the services: %v", asked)
	}

	// DDL: they run.
	call(ddl, "KafkaKsql", sql(create))
	call(ddl, "KafkaConnectorAction", map[string]any{"req": map[string]any{"cluster": "main", "name": "files", "action": "pause"}})
	call(ddl, "KafkaTransformDelete", map[string]any{"name": "upper"})
	call(ddl, "KafkaDebugBundleStart", map[string]any{})
	if count("CREATE STREAM") != 1 || count("PUT /connectors/files/pause") != 1 || count("DELETE /v1/transform/upper") != 1 || count("POST /v1/debug/bundle") != 1 {
		t.Fatalf("asked: %v", asked)
	}
}
