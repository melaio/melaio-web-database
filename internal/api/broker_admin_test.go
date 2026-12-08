// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/twmb/franz-go/pkg/kfake"
)

// US-P111.5.1/AC8 (with AC6 over the API): the cluster pages read with
// Browse; changing configs, moving partitions, electing leaders, cloning,
// recreating and notes need DDL; the charts need Monitor. Without them 403
// and audited Denied, and nothing changes. A note is kept by the server.
func TestKafkaAdminOverAPI(t *testing.T) {
	cl, err := kfake.NewCluster(kfake.NumBrokers(3))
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
	reader := member("reader@example.com", "kafka-read", "browse", "write")
	ddl := member("ddl@example.com", "kafka-ddl", "browse", "write", "ddl")
	monitor := member("monitor@example.com", "kafka-monitor", "browse", "monitor")
	op := func(s *session, name string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body["connection"] = connID
		return e.request("POST", "/api/broker/"+name, body, s, nil)
	}
	ok := func(w *httptest.ResponseRecorder, what string) map[string]any {
		t.Helper()
		var out map[string]any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%s: %d %s", what, w.Code, w.Body)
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
	if w := op(reader, "KafkaCreateTopic", map[string]any{"req": map[string]any{"name": "orders", "partitions": 2, "replicas": 2}}); w.Code != http.StatusOK {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}

	// Browse reads the cluster, a broker and the moves in progress.
	if c := ok(op(reader, "KafkaCluster", map[string]any{}), "cluster"); len(c["brokers"].([]any)) != 3 {
		t.Fatalf("cluster: %v", c)
	}
	ok(op(reader, "KafkaBroker", map[string]any{"broker": 0}), "broker")
	if w := op(reader, "KafkaReassignments", map[string]any{"topic": "orders"}); w.Code != http.StatusOK {
		t.Fatalf("reassignments: %d %s", w.Code, w.Body)
	}

	// AC8: every change without DDL is 403 and Denied; the charts without Monitor too.
	writes := []struct {
		name string
		body map[string]any
	}{
		{"KafkaSetBrokerConfig", map[string]any{"broker": 0, "key": "log.cleaner.backoff.ms", "value": "20000"}},
		{"KafkaSetTopicConfigs", map[string]any{"topic": "orders", "set": map[string]any{"retention.ms": "3600000"}}},
		{"KafkaReassign", map[string]any{"req": map[string]any{"topic": "orders", "replicas": 3}}},
		{"KafkaCancelReassign", map[string]any{"topic": "orders"}},
		{"KafkaElectLeaders", map[string]any{"topic": "orders"}},
		{"KafkaCloneTopic", map[string]any{"from": "orders", "to": "orders-copy"}},
		{"KafkaRecreateTopic", map[string]any{"name": "orders"}},
		{"KafkaSaveTopicNote", map[string]any{"topic": "orders", "note": "# Orders"}},
	}
	for i, x := range writes {
		if w := op(reader, x.name, x.body); w.Code != http.StatusForbidden || denied(reader, "ddl") != i+1 {
			t.Fatalf("%s without DDL: %d %s (denied %d)", x.name, w.Code, w.Body, denied(reader, "ddl"))
		}
	}
	if w := op(reader, "KafkaMetrics", map[string]any{"req": map[string]any{"range": "1h"}}); w.Code != http.StatusForbidden || denied(reader, "monitor") != 1 {
		t.Fatalf("metrics without Monitor: %d %s", w.Code, w.Body)
	}
	topics := func() map[string]bool {
		t.Helper()
		var ts []map[string]any
		w := op(reader, "KafkaTopics", map[string]any{})
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &ts) != nil {
			t.Fatalf("topics: %d %s", w.Code, w.Body)
		}
		out := map[string]bool{}
		for _, x := range ts {
			out[x["name"].(string)] = true
		}
		return out
	}
	if topics()["orders-copy"] {
		t.Fatal("a refused clone made the topic")
	}
	if n := ok(op(reader, "KafkaTopicNote", map[string]any{"topic": "orders"}), "note"); n["note"] != "" {
		t.Fatalf("a refused note was kept: %v", n)
	}

	// With DDL they run.
	for _, x := range writes {
		if w := op(ddl, x.name, x.body); w.Code != http.StatusOK {
			t.Fatalf("%s with DDL: %d %s", x.name, w.Code, w.Body)
		}
	}
	if !topics()["orders-copy"] {
		t.Fatal("no clone")
	}
	// AC6: the note is kept by the server, read back by anyone who browses.
	if n := ok(op(reader, "KafkaTopicNote", map[string]any{"topic": "orders"}), "note"); n["note"] != "# Orders" {
		t.Fatalf("note: %v", n)
	}
	if n := ok(op(reader, "KafkaTopicNote", map[string]any{"topic": "orders-copy"}), "note"); n["note"] != "" {
		t.Fatalf("another topic's note: %v", n)
	}

	// AC7, AC8: Monitor sees the charts — none here, the connection names no Prometheus.
	if m := ok(op(monitor, "KafkaMetrics", map[string]any{"req": map[string]any{"range": "1h"}}), "metrics"); m["enabled"] != false {
		t.Fatalf("metrics: %v", m)
	}
}
