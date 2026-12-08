package brokerc

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
)

// securityCluster is a fake broker with SASL (admin is a SCRAM-SHA-256 super
// user) and, when acls, an authorizer.
func securityCluster(t *testing.T, acls bool) (string, *KafkaConn) {
	t.Helper()
	opts := []kfake.Opt{kfake.NumBrokers(1), kfake.EnableSASL(), kfake.Superuser("SCRAM-SHA-256", "admin", "admin-pw")}
	if acls {
		opts = append(opts, kfake.EnableACLs())
	}
	c, err := kfake.NewCluster(opts...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	host := strings.Join(c.ListenAddrs(), ",")
	k, err := OpenKafka(context.Background(), Spec{Driver: Kafka, Host: host, User: "admin", Password: "admin-pw", Params: "sasl=scram-sha-256"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Close)
	return host, k
}

// login is nil when user logs in with pass over mech (scram-sha-512…).
func login(host, user, pass, mech string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	k, err := OpenKafka(ctx, Spec{Driver: Kafka, Host: host, User: user, Password: pass, Params: "sasl=" + mech})
	if err == nil {
		k.Close()
	}
	return err
}

// eventually waits up to 20 s for ok: a real broker applies security
// changes through its metadata log.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(500 * time.Millisecond) {
		if ok() {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("after 20 s: %s", what)
		}
	}
}

// sees says whether k's user is shown topic (DESCRIBE on it).
func sees(k *KafkaConn, topic string) bool {
	ts, err := k.adm.ListTopics(context.Background())
	if err != nil {
		return false
	}
	d, ok := ts[topic]
	return ok && d.Err == nil
}

func hasACL(l []ACL, a ACL) bool {
	for _, x := range l {
		if x == a {
			return true
		}
	}
	return false
}

func hasScram(us []ScramUser, user, mech string) bool {
	for _, u := range us {
		if u.User == user {
			for _, m := range u.Mechanisms {
				if m.Mechanism == mech {
					return true
				}
			}
		}
	}
	return false
}

// US-P111.6.1/AC1, AC4: list, filter, create and delete ACLs; a topic's ACLs.
func TestKafkaACLs(t *testing.T) {
	ctx := context.Background()
	_, k := securityCluster(t, true)
	before, err := k.ACLs(ctx, ACLFilter{})
	if err != nil || !before.Enabled {
		t.Fatalf("authorizer on: %+v %v", before, err)
	}
	n0 := len(before.ACLs)
	acls := []ACL{
		{ResourceType: "TOPIC", ResourceName: "orders", Pattern: "LITERAL", Principal: "User:app", Host: "*", Operation: "READ", Permission: "ALLOW"},
		{ResourceType: "TOPIC", ResourceName: "ord", Pattern: "PREFIXED", Principal: "User:app", Host: "*", Operation: "WRITE", Permission: "ALLOW"},
		{ResourceType: "TOPIC", ResourceName: "payments", Pattern: "LITERAL", Principal: "User:bob", Host: "10.0.0.1", Operation: "READ", Permission: "DENY"},
		{ResourceType: "GROUP", ResourceName: "billing", Pattern: "PREFIXED", Principal: "User:app", Host: "*", Operation: "READ", Permission: "ALLOW"},
		{ResourceType: "CLUSTER", ResourceName: "kafka-cluster", Pattern: "LITERAL", Principal: "User:ops", Host: "*", Operation: "DESCRIBE", Permission: "ALLOW"},
		{ResourceType: "TOPIC", ResourceName: "*", Pattern: "LITERAL", Principal: "User:audit", Host: "*", Operation: "DESCRIBE", Permission: "ALLOW"},
	}
	for _, a := range acls {
		if err := k.CreateACL(ctx, a); err != nil {
			t.Fatalf("create %+v: %v", a, err)
		}
	}
	// Short forms: a bare principal is a User, no host is every host, no pattern is literal.
	if err := k.CreateACL(ctx, ACL{ResourceType: "group", ResourceName: "etl", Principal: "carol", Operation: "read", Permission: "allow"}); err != nil {
		t.Fatal(err)
	}
	carol := ACL{ResourceType: "GROUP", ResourceName: "etl", Pattern: "LITERAL", Principal: "User:carol", Host: "*", Operation: "READ", Permission: "ALLOW"}
	all, err := k.ACLs(ctx, ACLFilter{})
	if err != nil || len(all.ACLs) != n0+len(acls)+1 {
		t.Fatalf("list: %+v %v", all, err)
	}
	for _, a := range append(acls, carol) {
		if !hasACL(all.ACLs, a) {
			t.Errorf("not listed: %+v", a)
		}
	}

	// AC1: filters by principal, resource and operation.
	for _, c := range []struct {
		f    ACLFilter
		want int
	}{
		{ACLFilter{Principal: "app"}, 3},
		{ACLFilter{Principal: "User:BOB"}, 1},
		{ACLFilter{Resource: "pay"}, 1},
		{ACLFilter{ResourceType: "group"}, 2},
		{ACLFilter{Operation: "read"}, 4},
		{ACLFilter{Principal: "app", Operation: "WRITE"}, 1},
	} {
		l, err := k.ACLs(ctx, c.f)
		if err != nil || len(l.ACLs) != c.want {
			t.Errorf("%+v: %d ACLs, want %d (%v)", c.f, len(l.ACLs), c.want, err)
		}
	}

	// AC4: a topic's ACLs — literal on its name or *, prefixed on a start of it.
	topicACLs := func(topic string) string {
		t.Helper()
		l, err := k.TopicACLs(ctx, topic)
		if err != nil || !l.Enabled {
			t.Fatalf("topic %s: %+v %v", topic, l, err)
		}
		var out []string
		for _, a := range l.ACLs {
			out = append(out, a.Pattern+":"+a.ResourceName)
		}
		return strings.Join(out, ",")
	}
	for topic, want := range map[string]string{
		"orders":   "LITERAL:*,LITERAL:orders,PREFIXED:ord",
		"order":    "LITERAL:*,PREFIXED:ord",
		"payments": "LITERAL:*,LITERAL:payments",
	} {
		if got := topicACLs(topic); got != want {
			t.Errorf("%s: %s, want %s", topic, got, want)
		}
	}

	for _, bad := range []ACL{
		{ResourceType: "TOPIC", ResourceName: "x", Principal: "User:a", Operation: "ANY", Permission: "ALLOW"},
		{ResourceType: "TOPIC", ResourceName: "x", Pattern: "MATCH", Principal: "User:a", Operation: "READ", Permission: "ALLOW"},
		{ResourceType: "TOPIC", ResourceName: "x", Operation: "READ", Permission: "ALLOW"},
		{ResourceType: "TOPIC", Principal: "User:a", Operation: "READ", Permission: "ALLOW"},
		{ResourceType: "USER", ResourceName: "x", Principal: "User:a", Operation: "READ", Permission: "ALLOW"},
		{ResourceType: "TOPIC", ResourceName: "x", Principal: "User:a", Operation: "READ", Permission: "ANY"},
	} {
		if err := k.CreateACL(ctx, bad); err == nil {
			t.Errorf("created %+v", bad)
		}
	}

	// AC1: delete one ACL, exactly.
	if err := k.DeleteACL(ctx, acls[1]); err != nil {
		t.Fatal(err)
	}
	if got := topicACLs("orders"); got != "LITERAL:*,LITERAL:orders" {
		t.Errorf("after delete: %s", got)
	}
	if err := k.DeleteACL(ctx, acls[1]); err == nil {
		t.Error("deleted twice")
	}
	if l, _ := k.ACLs(ctx, ACLFilter{}); len(l.ACLs) != n0+len(acls) {
		t.Errorf("after delete: %d ACLs", len(l.ACLs))
	}
}

// US-P111.6.1/AC1: a cluster without an authorizer says so.
func TestKafkaACLsWithoutAuthorizer(t *testing.T) {
	ctx := context.Background()
	_, k := securityCluster(t, false)
	l, err := k.ACLs(ctx, ACLFilter{})
	if err != nil || l.Enabled || l.ACLs == nil || len(l.ACLs) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	if b, _ := json.Marshal(l); !strings.Contains(string(b), `"enabled":false`) {
		t.Fatalf("json: %s", b)
	}
	if l, err := k.TopicACLs(ctx, "orders"); err != nil || l.Enabled {
		t.Fatalf("topic: %+v %v", l, err)
	}
	err = k.CreateACL(ctx, ACL{ResourceType: "TOPIC", ResourceName: "orders", Principal: "User:app", Operation: "READ", Permission: "ALLOW"})
	if err == nil || !strings.Contains(err.Error(), "no authorizer") {
		t.Fatalf("create: %v", err)
	}
}

// US-P111.6.1/AC2: create (SHA-256 or SHA-512), log in, change the
// password, delete; the password is in no listing, String or error.
func TestKafkaScramUsers(t *testing.T) {
	ctx := context.Background()
	host, k := securityCluster(t, false)
	const pw1, pw2 = "pw-one-Secret", "pw-two-Secret"
	if err := k.SaveScramUser(ctx, ScramReq{User: "app", Mechanism: "SCRAM-SHA-512", Password: pw1, Create: true}); err != nil {
		t.Fatal(err)
	}
	users, err := k.ScramUsers(ctx)
	if err != nil || !hasScram(users, "app", "SCRAM-SHA-512") {
		t.Fatalf("list: %+v %v", users, err)
	}
	if err := login(host, "app", pw1, "scram-sha-512"); err != nil {
		t.Fatalf("app logs in: %v", err)
	}
	if login(host, "app", "wrong", "scram-sha-512") == nil {
		t.Fatal("a wrong password logs in")
	}
	err = k.SaveScramUser(ctx, ScramReq{User: "app", Mechanism: "SCRAM-SHA-512", Password: pw2, Create: true})
	if err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("create twice: %v", err)
	}

	// Change the password: the old one no longer logs in.
	if err := k.SaveScramUser(ctx, ScramReq{User: "app", Mechanism: "SCRAM-SHA-512", Password: pw2}); err != nil {
		t.Fatal(err)
	}
	if login(host, "app", pw1, "scram-sha-512") == nil || login(host, "app", pw2, "scram-sha-512") != nil {
		t.Fatal("after the change, only the new password logs in")
	}

	// SHA-256 too, then delete it alone, then the user.
	if err := k.SaveScramUser(ctx, ScramReq{User: "app", Mechanism: "sha-256", Password: pw1, Create: true}); err != nil {
		t.Fatal(err)
	}
	if users, _ := k.ScramUsers(ctx); !hasScram(users, "app", "SCRAM-SHA-256") || !hasScram(users, "app", "SCRAM-SHA-512") {
		t.Fatalf("both: %+v", users)
	}
	if err := k.DeleteScramUser(ctx, "app", "SCRAM-SHA-256"); err != nil {
		t.Fatal(err)
	}
	if users, _ := k.ScramUsers(ctx); hasScram(users, "app", "SCRAM-SHA-256") || !hasScram(users, "app", "SCRAM-SHA-512") {
		t.Fatalf("one deleted: %+v", users)
	}
	if err := k.DeleteScramUser(ctx, "app", ""); err != nil {
		t.Fatal(err)
	}
	if users, _ := k.ScramUsers(ctx); hasScram(users, "app", "SCRAM-SHA-512") {
		t.Fatalf("deleted user listed: %+v", users)
	}
	if login(host, "app", pw2, "scram-sha-512") == nil {
		t.Fatal("a deleted user logs in")
	}
	if err := k.DeleteScramUser(ctx, "app", ""); err == nil {
		t.Fatal("deleted twice")
	}

	for _, bad := range []ScramReq{
		{User: "x", Mechanism: "MD5", Password: pw1},
		{User: "x", Mechanism: "SCRAM-SHA-256"},
		{Mechanism: "SCRAM-SHA-256", Password: pw1},
		{User: "x", Mechanism: "SCRAM-SHA-256", Password: pw1, Iterations: 100},
	} {
		err := k.SaveScramUser(ctx, bad)
		if err == nil {
			t.Errorf("saved %v", bad)
		} else if strings.Contains(err.Error(), pw1) {
			t.Errorf("the error has the password: %v", err)
		}
	}
	// AC2: no String, %+v or listing carries a password.
	req := ScramReq{User: "app", Mechanism: "SCRAM-SHA-512", Password: pw1}
	if s := fmt.Sprint(req) + fmt.Sprintf("%+v %v", req, []ScramReq{req}); strings.Contains(s, pw1) {
		t.Fatalf("printed: %s", s)
	}
	b, _ := json.Marshal(users)
	if strings.Contains(string(b), "pw-") {
		t.Fatalf("listing: %s", b)
	}
}

// US-P111.6.1/AC3: quotas by user, client-id or IP — list, create, edit, delete.
func TestKafkaQuotas(t *testing.T) {
	ctx := context.Background()
	_, k := securityCluster(t, false)
	f := func(v float64) *float64 { return &v }
	app, etl, ip := sptr("app"), sptr("etl"), sptr("10.0.0.7")
	for _, r := range []QuotaReq{
		{Entity: []QuotaEntity{{Type: "user", Name: app}}, Set: map[string]*float64{"producer_byte_rate": f(1 << 20), "consumer_byte_rate": f(2 << 20), "request_percentage": f(50)}},
		{Entity: []QuotaEntity{{Type: "client-id", Name: etl}}, Set: map[string]*float64{"producer_byte_rate": f(1024)}},
		{Entity: []QuotaEntity{{Type: "user"}}, Set: map[string]*float64{"consumer_byte_rate": f(10)}},
		{Entity: []QuotaEntity{{Type: "ip", Name: ip}}, Set: map[string]*float64{"connection_creation_rate": f(5)}},
	} {
		if err := k.SetQuota(ctx, r); err != nil {
			t.Fatalf("set %s: %v", entityLabel(r.Entity), err)
		}
	}
	byEntity := func() map[string]map[string]float64 {
		t.Helper()
		qs, err := k.Quotas(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]map[string]float64{}
		for _, q := range qs {
			m[entityLabel(q.Entity)] = q.Values
		}
		return m
	}
	want := map[string]map[string]float64{
		"user=app":       {"producer_byte_rate": 1 << 20, "consumer_byte_rate": 2 << 20, "request_percentage": 50},
		"client-id=etl":  {"producer_byte_rate": 1024},
		"user=<default>": {"consumer_byte_rate": 10},
		"ip=10.0.0.7":    {"connection_creation_rate": 5},
	}
	if got := byEntity(); !reflect.DeepEqual(got, want) {
		t.Fatalf("list: %v", got)
	}

	// Edit: a new value, a removed one.
	if err := k.SetQuota(ctx, QuotaReq{Entity: []QuotaEntity{{Type: "user", Name: app}}, Set: map[string]*float64{"producer_byte_rate": f(4096), "request_percentage": nil}}); err != nil {
		t.Fatal(err)
	}
	if got := byEntity()["user=app"]; !reflect.DeepEqual(got, map[string]float64{"producer_byte_rate": 4096, "consumer_byte_rate": 2 << 20}) {
		t.Fatalf("edit: %v", got)
	}

	if err := k.DeleteQuota(ctx, []QuotaEntity{{Type: "client-id", Name: etl}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := byEntity()["client-id=etl"]; ok {
		t.Fatal("deleted quota listed")
	}
	if err := k.DeleteQuota(ctx, []QuotaEntity{{Type: "client-id", Name: etl}}); err == nil {
		t.Fatal("deleted twice")
	}

	for _, bad := range []QuotaReq{
		{Entity: []QuotaEntity{{Type: "ip", Name: ip}, {Type: "user", Name: app}}, Set: map[string]*float64{"producer_byte_rate": f(1)}},
		{Entity: []QuotaEntity{{Type: "group", Name: app}}, Set: map[string]*float64{"producer_byte_rate": f(1)}},
		{Entity: []QuotaEntity{{Type: "user", Name: app}}, Set: map[string]*float64{"foo": f(1)}},
		{Entity: []QuotaEntity{{Type: "user", Name: app}}, Set: map[string]*float64{"producer_byte_rate": f(-1)}},
		{Entity: []QuotaEntity{{Type: "user", Name: app}}},
		{Entity: []QuotaEntity{{Type: "user", Name: sptr(" ")}}, Set: map[string]*float64{"producer_byte_rate": f(1)}},
	} {
		if err := k.SetQuota(ctx, bad); err == nil {
			t.Errorf("set %+v", bad)
		}
	}
}
