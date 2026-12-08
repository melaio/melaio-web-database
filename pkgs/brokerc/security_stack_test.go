package brokerc

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"
)

// US-P111.6.1's required test, on a broker whose authorizer is on
// (scripts/kafka-stack-security.yml):
//
//	docker compose -f scripts/kafka-stack-security.yml up -d --wait
//	KAFKA_SECURITY=1 go test ./pkgs/brokerc -run TestKafkaSecurityStack -v
//	docker compose -f scripts/kafka-stack-security.yml down -v
//
// A SCRAM user is made and logs in; an ACL lets it see a topic, and once
// deleted it doesn't; its password changes; quotas are set, edited and
// deleted; the user is deleted and can't log in.
func TestKafkaSecurityStack(t *testing.T) {
	if os.Getenv("KAFKA_SECURITY") == "" {
		t.Skip("set KAFKA_SECURITY=1 with scripts/kafka-stack-security.yml up")
	}
	ctx := context.Background()
	const host = "localhost:19392"
	admin, err := OpenKafka(ctx, Spec{Driver: Kafka, Host: host, User: "admin", Password: "admin-secret", Params: "sasl=plain"})
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	run := time.Now().UnixNano() % 1_000_000
	user, prefix := fmt.Sprintf("melaio-app-%d", run), fmt.Sprintf("sec-%d-", run)
	topic := prefix + "orders"
	const pw1, pw2 = "App-Secret-one", "App-Secret-two"
	ip := "10.11.12.13"
	app, ipE := []QuotaEntity{{Type: "user", Name: &user}}, []QuotaEntity{{Type: "ip", Name: &ip}}
	t.Cleanup(func() {
		_ = admin.DeleteScramUser(ctx, user, "")
		_ = admin.DeleteTopic(ctx, topic)
		_ = admin.DeleteQuota(ctx, app)
		_ = admin.DeleteQuota(ctx, ipE)
	})
	if err := admin.CreateTopic(ctx, CreateTopicReq{Name: topic, Partitions: 1, Replicas: 1}); err != nil {
		t.Fatal(err)
	}

	t.Run("authorizer", func(t *testing.T) {
		if l, err := admin.ACLs(ctx, ACLFilter{}); err != nil || !l.Enabled {
			t.Fatalf("%+v %v", l, err)
		}
	})
	t.Run("scram user logs in", func(t *testing.T) {
		if err := admin.SaveScramUser(ctx, ScramReq{User: user, Mechanism: "SCRAM-SHA-512", Password: pw1, Create: true}); err != nil {
			t.Fatal(err)
		}
		eventually(t, user+" logs in", func() bool { return login(host, user, pw1, "scram-sha-512") == nil })
		if users, err := admin.ScramUsers(ctx); err != nil || !hasScram(users, user, "SCRAM-SHA-512") {
			t.Fatalf("%+v %v", users, err)
		}
	})
	t.Run("acl", func(t *testing.T) {
		k, err := OpenKafka(ctx, Spec{Driver: Kafka, Host: host, User: user, Password: pw1, Params: "sasl=scram-sha-512"})
		if err != nil {
			t.Fatal(err)
		}
		defer k.Close()
		if sees(k, topic) {
			t.Fatal("sees the topic before any ACL")
		}
		acl := ACL{ResourceType: "TOPIC", ResourceName: prefix, Pattern: "PREFIXED", Principal: "User:" + user, Host: "*", Operation: "DESCRIBE", Permission: "ALLOW"}
		if err := admin.CreateACL(ctx, acl); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the ACL lets "+user+" see the topic", func() bool { return sees(k, topic) })
		if l, err := admin.ACLs(ctx, ACLFilter{Principal: user}); err != nil || len(l.ACLs) != 1 || l.ACLs[0] != acl {
			t.Fatalf("by principal: %+v %v", l, err)
		}
		if l, err := admin.TopicACLs(ctx, topic); err != nil || !hasACL(l.ACLs, acl) {
			t.Fatalf("topic ACLs: %+v %v", l, err)
		}
		if err := admin.DeleteACL(ctx, acl); err != nil {
			t.Fatal(err)
		}
		eventually(t, "without the ACL "+user+" doesn't see the topic", func() bool { return !sees(k, topic) })
	})
	t.Run("password change", func(t *testing.T) {
		if err := admin.SaveScramUser(ctx, ScramReq{User: user, Mechanism: "SCRAM-SHA-512", Password: pw2}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the new password logs in, the old one doesn't", func() bool {
			return login(host, user, pw2, "scram-sha-512") == nil && login(host, user, pw1, "scram-sha-512") != nil
		})
	})
	t.Run("quota", func(t *testing.T) {
		quota := func(e []QuotaEntity) map[string]float64 {
			qs, err := admin.Quotas(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, q := range qs {
				if entityLabel(q.Entity) == entityLabel(e) {
					return q.Values
				}
			}
			return nil
		}
		f := func(v float64) *float64 { return &v }
		if err := admin.SetQuota(ctx, QuotaReq{Entity: app, Set: map[string]*float64{"producer_byte_rate": f(1 << 20), "request_percentage": f(50)}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the user's quota is listed", func() bool {
			v := quota(app)
			return v["producer_byte_rate"] == 1<<20 && v["request_percentage"] == 50
		})
		if err := admin.SetQuota(ctx, QuotaReq{Entity: app, Set: map[string]*float64{"producer_byte_rate": f(4096), "consumer_byte_rate": f(8192), "request_percentage": nil}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the edit is listed", func() bool {
			v := quota(app)
			return len(v) == 2 && v["producer_byte_rate"] == 4096 && v["consumer_byte_rate"] == 8192
		})
		if err := admin.SetQuota(ctx, QuotaReq{Entity: ipE, Set: map[string]*float64{"connection_creation_rate": f(5)}}); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the IP quota is listed", func() bool { return quota(ipE)["connection_creation_rate"] == 5 })
		if err := admin.DeleteQuota(ctx, app); err != nil {
			t.Fatal(err)
		}
		if err := admin.DeleteQuota(ctx, ipE); err != nil {
			t.Fatal(err)
		}
		eventually(t, "both quotas are gone", func() bool { return quota(app) == nil && quota(ipE) == nil })
	})
	t.Run("delete user", func(t *testing.T) {
		if err := admin.DeleteScramUser(ctx, user, ""); err != nil {
			t.Fatal(err)
		}
		eventually(t, user+" can't log in", func() bool { return login(host, user, pw2, "scram-sha-512") != nil })
		if users, _ := admin.ScramUsers(ctx); hasScram(users, user, "SCRAM-SHA-512") {
			t.Fatal("deleted user listed")
		}
	})
}
