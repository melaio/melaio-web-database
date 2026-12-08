// SPDX-License-Identifier: Apache-2.0

package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/melaio/melaio-web-db/internal/audit"
	"github.com/twmb/franz-go/pkg/sr"
	"github.com/twmb/franz-go/pkg/sr/srfake"
)

// US-P111.2.1/AC7: on the web, a role without DDL gets 403 for creating,
// deleting and changing compatibility, each written to the audit as Denied;
// with Browse it still reads the registry. A role with DDL makes the changes.
func TestKafkaSchemaOpsNeedDDL(t *testing.T) {
	reg := srfake.New()
	defer reg.Close()
	if _, _, err := reg.RegisterSchema("orders-value", sr.Schema{Schema: `"string"`}); err != nil {
		t.Fatal(err)
	}
	e, root := newConnEnv(t)
	e.seedAdmin()
	admin := e.loginOK("admin@example.com", goodPassword)
	in := driverInput(t, root, "k", "kafka")
	in["database"] = ""
	in["params"] = url.Values{"sr.url": {reg.URL()}}.Encode()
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
	editor := member("editor@example.com", "kafka-ddl", "browse", "ddl")
	op := func(s *session, name string, body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		body["connection"] = connID
		return e.request("POST", "/api/broker/"+name, body, s, nil)
	}

	changes := []struct {
		op   string
		body map[string]any
	}{
		{"KafkaSchemaCreate", map[string]any{"req": map[string]any{"subject": "orders-value", "schema": `"int"`}}},
		{"KafkaSchemaDelete", map[string]any{"req": map[string]any{"subject": "orders-value", "version": 1}}},
		{"KafkaSchemaSetCompat", map[string]any{"subject": "orders-value", "level": "FULL"}},
		{"KafkaSchemaSetCompat", map[string]any{"subject": "", "level": "NONE"}},
	}
	for _, c := range changes {
		if w := op(viewer, c.op, c.body); w.Code != http.StatusForbidden {
			t.Fatalf("%s without DDL: %d %s", c.op, w.Code, w.Body)
		}
	}
	denied := 0
	for _, r := range auditRows(t, e, "API-BROKER-OP") {
		if r.UserID == viewer.user["id"] && r.Result == audit.Denied && r.Function == "ddl" && r.Connection == connID {
			denied++
		}
	}
	if denied != len(changes) {
		t.Fatalf("%d Denied audit rows, want %d", denied, len(changes))
	}

	// Browse still reads, and nothing changed.
	w := op(viewer, "KafkaSchemas", map[string]any{})
	if w.Code != http.StatusOK {
		t.Fatalf("list with Browse: %d %s", w.Code, w.Body)
	}
	l := decode(t, w)
	subs, _ := l["subjects"].([]any)
	if l["configured"] != true || len(subs) != 1 {
		t.Fatalf("list: %s", w.Body)
	}
	if row := subs[0].(map[string]any); row["subject"] != "orders-value" || row["version"] != float64(1) || row["deleted"] == true || row["compatibility"] != nil {
		t.Fatalf("a denied change went through: %s", w.Body)
	}
	if w := op(viewer, "KafkaSchemaSubject", map[string]any{"subject": "orders-value"}); w.Code != http.StatusOK {
		t.Fatalf("subject with Browse: %d %s", w.Code, w.Body)
	}

	// DDL makes the changes.
	if w := op(editor, "KafkaSchemaSetCompat", map[string]any{"subject": "orders-value", "level": "FULL"}); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"FULL"`) {
		t.Fatalf("compatibility with DDL: %d %s", w.Code, w.Body)
	}
	if w := op(editor, "KafkaSchemaCreate", map[string]any{"req": map[string]any{"subject": "orders-value", "schema": `"int"`}}); w.Code != http.StatusOK {
		t.Fatalf("create with DDL: %d %s", w.Code, w.Body)
	}
	if w := op(editor, "KafkaSchemaDelete", map[string]any{"req": map[string]any{"subject": "orders-value", "version": 2}}); w.Code != http.StatusOK {
		t.Fatalf("delete with DDL: %d %s", w.Code, w.Body)
	}
}
