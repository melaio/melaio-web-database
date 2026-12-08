// SPDX-License-Identifier: Apache-2.0

package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/twmb/franz-go/pkg/kfake"
)

// US-P111.6.1/AC5 (with AC1–AC3 over the API): every op of the Security
// page — reading too — needs Security; without it 403, audited Denied, and
// nothing changes. With it they run. AC2: a SCRAM password reaches neither
// the audit nor the server's log.
func TestKafkaSecurityOverAPI(t *testing.T) {
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(prev)

	cl, err := kfake.NewCluster(kfake.NumBrokers(1)) // no authorizer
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
	others := member("others@example.com", "kafka-all-but-security", "browse", "write", "ddl", "export", "monitor")
	sec := member("sec@example.com", "kafka-security", "browse", "security")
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

	const pw = "Scram-Pw-7f3a9c"
	user := map[string]any{"type": "user", "name": "app"}
	acl := map[string]any{"resourceType": "TOPIC", "resourceName": "orders", "pattern": "LITERAL", "principal": "User:app", "host": "*", "operation": "READ", "permission": "ALLOW"}
	ops := []struct {
		name string
		body map[string]any
	}{
		{"KafkaACLs", map[string]any{"filter": map[string]any{}}},
		{"KafkaTopicACLs", map[string]any{"topic": "orders"}},
		{"KafkaCreateACL", map[string]any{"acl": acl}},
		{"KafkaDeleteACL", map[string]any{"acl": acl}},
		{"KafkaScramUsers", map[string]any{}},
		{"KafkaScramSave", map[string]any{"req": map[string]any{"user": "app", "mechanism": "SCRAM-SHA-256", "password": pw, "create": true}}},
		{"KafkaScramDelete", map[string]any{"user": "app", "mechanism": ""}},
		{"KafkaQuotas", map[string]any{}},
		{"KafkaSetQuota", map[string]any{"req": map[string]any{"entity": []any{user}, "set": map[string]any{"producer_byte_rate": 1024}}}},
		{"KafkaDeleteQuota", map[string]any{"entity": []any{user}}},
	}

	// AC5: every op without Security, reading too, is 403 and Denied.
	for i, x := range ops {
		if w := op(others, x.name, x.body); w.Code != http.StatusForbidden || denied(others, "security") != i+1 {
			t.Fatalf("%s without Security: %d %s (denied %d)", x.name, w.Code, w.Body, denied(others, "security"))
		}
	}
	if u := call(sec, "KafkaScramUsers", map[string]any{}).([]any); len(u) != 0 {
		t.Fatalf("a refused save made a user: %v", u)
	}
	if q := call(sec, "KafkaQuotas", map[string]any{}).([]any); len(q) != 0 {
		t.Fatalf("a refused quota was set: %v", q)
	}

	// AC1: with Security, the page says the cluster has no authorizer.
	if l := call(sec, "KafkaACLs", map[string]any{"filter": map[string]any{}}).(map[string]any); l["enabled"] != false {
		t.Fatalf("acls: %v", l)
	}
	if l := call(sec, "KafkaTopicACLs", map[string]any{"topic": "orders"}).(map[string]any); l["enabled"] != false {
		t.Fatalf("topic acls: %v", l)
	}
	if w := op(sec, "KafkaCreateACL", map[string]any{"acl": acl}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "no authorizer") {
		t.Fatalf("create acl: %d %s", w.Code, w.Body)
	}

	// AC2, AC3 with Security.
	call(sec, "KafkaScramSave", ops[5].body)
	if u := call(sec, "KafkaScramUsers", map[string]any{}).([]any); len(u) != 1 || u[0].(map[string]any)["user"] != "app" || strings.Contains(fmt.Sprint(u), pw) {
		t.Fatalf("users: %v", u)
	}
	call(sec, "KafkaSetQuota", ops[8].body)
	if q := call(sec, "KafkaQuotas", map[string]any{}).([]any); len(q) != 1 {
		t.Fatalf("quotas: %v", q)
	}
	call(sec, "KafkaDeleteQuota", ops[9].body)
	if q := call(sec, "KafkaQuotas", map[string]any{}).([]any); len(q) != 0 {
		t.Fatalf("deleted quota: %v", q)
	}
	call(sec, "KafkaScramDelete", ops[6].body)
	if u := call(sec, "KafkaScramUsers", map[string]any{}).([]any); len(u) != 0 {
		t.Fatalf("deleted user: %v", u)
	}

	// AC2: the password is in no audit row (denied or not) and no log line.
	for _, r := range auditRows(t, e, "") {
		if strings.Contains(fmt.Sprintf("%+v", r), pw) {
			t.Fatalf("an audit row has the password: %+v", r)
		}
	}
	if strings.Contains(logs.String(), pw) {
		t.Fatalf("the log has the password:\n%s", logs.String())
	}
}
