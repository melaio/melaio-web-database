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

// US-P111.4.1/AC5 (with AC1–AC3 over the API): editing and deleting a
// group's offsets need Write — without it 403 and audited Denied, nothing
// committed — while a topic's Consumers tab needs only Browse.
func TestKafkaOffsetsOverAPI(t *testing.T) {
	cl, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(2, "orders"))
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
	writer := member("writer@example.com", "kafka-write", "browse", "write")
	op := func(s *session, name string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body["connection"] = connID
		return e.request("POST", "/api/broker/"+name, body, s, nil)
	}
	deniedOps := func(s *session) int {
		n := 0
		for _, r := range auditRows(t, e, "API-BROKER-OP") {
			if r.UserID == s.user["id"] && r.Result == audit.Denied && r.Function == "write" && r.Connection == connID {
				n++
			}
		}
		return n
	}
	list := func(w *httptest.ResponseRecorder) []map[string]any {
		t.Helper()
		var out []map[string]any
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return out
	}
	consumers := func() []map[string]any {
		t.Helper()
		return list(op(reader, "KafkaTopicGroups", map[string]any{"topic": "orders"}))
	}
	for i := 0; i < 4; i++ {
		if w := op(writer, "KafkaPublish", map[string]any{"req": map[string]any{"topic": "orders", "partition": 0, "value": "v"}}); w.Code != http.StatusOK {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
	}
	edit := func(preview bool) map[string]any {
		return map[string]any{"req": map[string]any{"group": "billing", "preview": preview, "edits": []map[string]any{{"topic": "orders", "partition": 0, "to": "offset", "offset": 1}}}}
	}
	del := map[string]any{"req": map[string]any{"group": "billing", "topic": "orders", "partition": -1}}

	// AC5: without Write, 403 and Denied in the audit, for both.
	if w := op(reader, "KafkaEditOffsets", edit(false)); w.Code != http.StatusForbidden || deniedOps(reader) != 1 {
		t.Fatalf("edit without Write: %d %s", w.Code, w.Body)
	}
	if w := op(reader, "KafkaDeleteOffsets", del); w.Code != http.StatusForbidden || deniedOps(reader) != 2 {
		t.Fatalf("delete without Write: %d %s", w.Code, w.Body)
	}
	if g := consumers(); len(g) != 0 {
		t.Fatalf("a refused edit committed: %v", g)
	}

	// AC1: the preview answers the old offset, the new one and the lag; Save commits it.
	plan := list(op(writer, "KafkaEditOffsets", edit(true)))
	if len(plan) != 1 || plan[0]["old"] != float64(-1) || plan[0]["new"] != float64(1) || plan[0]["lag"] != float64(3) {
		t.Fatalf("preview: %v", plan)
	}
	if g := consumers(); len(g) != 0 {
		t.Fatalf("the preview committed: %v", g)
	}
	if w := op(writer, "KafkaEditOffsets", edit(false)); w.Code != http.StatusOK {
		t.Fatalf("save: %d %s", w.Code, w.Body)
	}

	// AC3: with Browse, the topic's Consumers tab shows the group and its lag.
	g := consumers()
	if len(g) != 1 || g[0]["name"] != "billing" || g[0]["lag"] != float64(3) {
		t.Fatalf("consumers: %v", g)
	}

	// AC2: deleting the group's offsets on the topic leaves none there.
	if w := op(writer, "KafkaDeleteOffsets", del); w.Code != http.StatusOK {
		t.Fatalf("delete: %d %s", w.Code, w.Body)
	}
	if g := consumers(); len(g) != 0 {
		t.Fatalf("after delete: %v", g)
	}
}
