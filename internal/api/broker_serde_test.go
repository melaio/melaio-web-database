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

// US-P111.2.2/AC5 on the web: the masking rules a DDL holder saves on the
// connection apply on the server to everyone reading through it. KafkaRead
// and the live tail answer without the original values, whatever format the
// reader picks; without DDL the rules can't be changed (403, audited Denied).
func TestKafkaMaskingOverAPI(t *testing.T) {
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
	owner := member("owner@example.com", "kafka-own", "browse", "write", "ddl")
	op := func(s *session, name string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body["connection"] = connID
		return e.request("POST", "/api/broker/"+name, body, s, nil)
	}

	rules := map[string]any{"cfg": map[string]any{"masks": []map[string]any{
		{"topic": "^orders$", "path": "customer.email"},
		{"topic": "^orders$", "path": "customer.card", "how": "ends"},
	}}}
	if w := op(reader, "KafkaSerdeConfigSave", rules); w.Code != http.StatusForbidden {
		t.Fatalf("save without DDL: %d %s", w.Code, w.Body)
	}
	denied := false
	for _, r := range auditRows(t, e, "API-BROKER-OP") {
		denied = denied || (r.UserID == reader.user["id"] && r.Result == audit.Denied && r.Function == "ddl" && r.Connection == connID)
	}
	if !denied {
		t.Fatal("no Denied audit row for the save without DDL")
	}
	if w := op(owner, "KafkaSerdeConfigSave", rules); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "customer.email") {
		t.Fatalf("save with DDL: %d %s", w.Code, w.Body)
	}
	if w := op(reader, "KafkaSerdeConfig", map[string]any{}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "customer.card") {
		t.Fatalf("rules with Browse: %d %s", w.Code, w.Body)
	}

	const order = `{"id":7,"customer":{"email":"ann@example.com","card":"4111111111111111"}}`
	publish := func() {
		t.Helper()
		if w := op(owner, "KafkaPublish", map[string]any{"req": map[string]any{"topic": "orders", "partition": -1, "value": order}}); w.Code != http.StatusOK {
			t.Fatalf("publish: %d %s", w.Code, w.Body)
		}
	}
	noLeak := func(what string, w *httptest.ResponseRecorder) {
		t.Helper()
		body := w.Body.String()
		if w.Code != http.StatusOK || !strings.Contains(body, `"masked":true`) {
			t.Fatalf("%s: %d %s", what, w.Code, body)
		}
		for _, s := range []string{"ann@example.com", "4111111111111111"} {
			if strings.Contains(body, s) || strings.Contains(body, hex.EncodeToString([]byte(s))) {
				t.Fatalf("%s: %q comes out: %s", what, s, body)
			}
		}
	}
	publish()
	noLeak("read", op(reader, "KafkaRead", map[string]any{"req": map[string]any{"topic": "orders", "partition": -1, "from": "start"}}))
	noLeak("read as hex", op(reader, "KafkaRead", map[string]any{"req": map[string]any{"topic": "orders", "partition": -1, "from": "start", "serde": map[string]any{"value": "hex"}}}))

	tw := op(reader, "BrokerTail", map[string]any{"req": map[string]any{"topics": []string{"orders"}, "partition": -1}})
	if tw.Code != http.StatusOK {
		t.Fatalf("tail: %d %s", tw.Code, tw.Body)
	}
	tail, _ := decode(t, tw)["tail"].(string)
	for deadline := time.Now().Add(20 * time.Second); ; {
		if time.Now().After(deadline) {
			t.Fatal("the tail heard nothing")
		}
		publish()
		time.Sleep(300 * time.Millisecond)
		if w := op(reader, "BrokerTailMessages", map[string]any{"tail": tail, "after": 0}); strings.Contains(w.Body.String(), `"seq"`) {
			noLeak("tail", w)
			break
		}
	}
}
