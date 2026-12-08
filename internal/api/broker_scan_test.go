// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/hex"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/twmb/franz-go/pkg/kfake"
)

// US-P111.3.1 on the web: a filtered scan runs on the server and is polled
// like a tail with its counts; a filter that doesn't parse is refused with
// its line and column. Export needs Export (403 and audited Denied without)
// and its file holds no masked value; deleting records needs Write and
// moves the partition's start to the offset chosen.
func TestKafkaScanExportDeleteOverAPI(t *testing.T) {
	cl, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "orders"))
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
	in["host"], in["port"], in["database"], in["params"] = host, p, "", "sasl=none"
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
	reader := member("reader@example.com", "kafka-read", "browse")
	exporter := member("exporter@example.com", "kafka-export", "browse", "export")
	owner := member("owner@example.com", "kafka-own", "browse", "write", "ddl")
	op := func(s *session, name string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body["connection"] = connID
		return e.request("POST", "/api/broker/"+name, body, s, nil)
	}
	denied := func(s *session, fn string) bool {
		for _, r := range auditRows(t, e, "API-BROKER-OP") {
			if r.UserID == s.user["id"] && r.Result == audit.Denied && r.Function == fn && r.Connection == connID {
				return true
			}
		}
		return false
	}
	secretsOut := func(what, body string) {
		t.Helper()
		for _, s := range []string{"ann@example.com", "4111111111111111"} {
			if strings.Contains(body, s) || strings.Contains(body, hex.EncodeToString([]byte(s))) {
				t.Fatalf("%s: %q comes out: %s", what, s, body)
			}
		}
	}

	rules := map[string]any{"cfg": map[string]any{"masks": []map[string]any{
		{"topic": "^orders$", "path": "customer.email"},
		{"topic": "^orders$", "path": "customer.card", "how": "ends"},
	}}}
	if w := op(owner, "KafkaSerdeConfigSave", rules); w.Code != http.StatusOK {
		t.Fatalf("rules: %d %s", w.Code, w.Body)
	}
	const order = `{"id":7,"customer":{"email":"ann@example.com","card":"4111111111111111"}}`
	for _, v := range []string{order, order, order, `{"id":8}`} {
		if w := op(owner, "KafkaPublish", map[string]any{"req": map[string]any{"topic": "orders", "partition": -1, "value": v}}); w.Code != http.StatusOK {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
	}
	scan := func(filter string) map[string]any {
		return map[string]any{"topic": "orders", "partition": -1, "from": "start", "filter": filter}
	}

	// AC3: where the filter is wrong, before anything is read.
	if w := op(reader, "KafkaScan", map[string]any{"req": scan("value.id ==")}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "line 1, column") {
		t.Fatalf("bad filter: %d %s", w.Code, w.Body)
	}
	// AC1: the scan runs on the server; the UI polls its matches and counts.
	sw := op(reader, "KafkaScan", map[string]any{"req": scan("value.id == 7")})
	if sw.Code != http.StatusOK {
		t.Fatalf("scan: %d %s", sw.Code, sw.Body)
	}
	tail, _ := decode(t, sw)["tail"].(string)
	var st map[string]any
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the scan didn't stop")
		}
		w := op(reader, "BrokerTailMessages", map[string]any{"tail": tail, "after": 0})
		st = decode(t, w)
		if sc, _ := st["scan"].(map[string]any); sc != nil && sc["stop"] != nil {
			secretsOut("scan", w.Body.String())
			break
		}
	}
	sc := st["scan"].(map[string]any)
	if msgs, _ := st["messages"].([]any); len(msgs) != 3 || sc["scanned"] != float64(4) || sc["matched"] != float64(3) || sc["stop"] != "end" {
		t.Fatalf("scan: %v", st)
	}
	op(reader, "BrokerUntail", map[string]any{"tail": tail})

	// AC5: export needs Export; the file holds no original value.
	exp := map[string]any{"req": map[string]any{"format": "csv", "scan": scan("value.id == 7")}}
	if w := op(reader, "KafkaExport", exp); w.Code != http.StatusForbidden || !denied(reader, "export") {
		t.Fatalf("export without Export: %d %s", w.Code, w.Body)
	}
	w := op(exporter, "KafkaExport", exp)
	if w.Code != http.StatusOK {
		t.Fatalf("export: %d %s", w.Code, w.Body)
	}
	res := decode(t, w)
	fileID, _ := res["fileId"].(string)
	if res["messages"] != float64(3) || fileID == "" {
		t.Fatalf("export: %v", res)
	}
	dl := e.request("GET", "/api/files/"+fileID, nil, exporter, nil)
	body := dl.Body.String()
	if dl.Code != http.StatusOK || !strings.HasPrefix(body, "partition,offset,timestamp,key,value,headers\n") || strings.Count(body, "4***1") != 3 {
		t.Fatalf("file: %d %s", dl.Code, body)
	}
	secretsOut("export file", body)

	// AC6: deleting records needs Write; the partition then starts at the offset.
	del := map[string]any{"req": map[string]any{"topic": "orders", "partition": 0, "to": "offset", "offset": 2}}
	if w := op(reader, "KafkaDeleteRecords", del); w.Code != http.StatusForbidden || !denied(reader, "write") {
		t.Fatalf("delete without Write: %d %s", w.Code, w.Body)
	}
	if w := op(owner, "KafkaDeleteRecords", del); w.Code != http.StatusOK || decode(t, w)["start"] != float64(2) {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	ti := decode(t, op(reader, "KafkaTopic", map[string]any{"name": "orders"}))
	if parts, _ := ti["partitions"].([]any); len(parts) != 1 || parts[0].(map[string]any)["start"] != float64(2) {
		t.Fatalf("topic after delete: %v", ti)
	}
}
