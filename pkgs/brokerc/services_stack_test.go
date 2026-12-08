package brokerc

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// US-P111.7.1's required tests, on the stack of scripts/kafka-stack.yml: a
// FileStream connector created, paused, restarted and deleted on Kafka
// Connect; a ksqlDB push query; a data transform, the partition balancer and
// a debug bundle on Redpanda.
//
//	docker compose -f scripts/kafka-stack.yml up -d --wait
//	scripts/redpanda-transform/setup.sh
//	KAFKA_STACK=1 go test ./pkgs/brokerc -run TestKafkaServicesStack -v
func TestKafkaServicesStack(t *testing.T) {
	if os.Getenv("KAFKA_STACK") == "" {
		t.Skip("set KAFKA_STACK=1 with scripts/kafka-stack.yml up")
	}
	ctx := context.Background()
	stamp := strconv.FormatInt(time.Now().UnixNano(), 36)
	wait := func(t *testing.T, what string, within time.Duration, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(within); !ok(); time.Sleep(500 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s: not after %s", what, within)
			}
		}
	}

	t.Run("connect filestream", func(t *testing.T) {
		spec := Spec{Driver: Kafka, Params: url.Values{"connect.1.name": {"main"}, "connect.1.url": {"http://localhost:18083"}}.Encode()}
		name := "melaio-files-" + stamp
		cfg := map[string]string{"connector.class": fileSource, "file": "/etc/hostname", "topic": name, "tasks.max": "1",
			"value.converter": "org.apache.kafka.connect.storage.StringConverter"}
		bad := maps.Clone(cfg)
		delete(bad, "topic")
		v, err := SaveConnector(ctx, spec, ConnectorSaveReq{Cluster: "main", Name: name, Create: true, Config: bad})
		if err != nil || v.Saved || len(v.Errors["topic"]) == 0 {
			t.Fatalf("no topic: %+v %v", v, err)
		}
		if v, err = SaveConnector(ctx, spec, ConnectorSaveReq{Cluster: "main", Name: name, Create: true, Config: cfg}); err != nil || !v.Saved {
			t.Fatalf("create: %+v %v", v, err)
		}
		t.Cleanup(func() { _ = ConnectorAction(ctx, spec, ConnectActionReq{Cluster: "main", Name: name, Action: "delete"}) })
		var info ConnectorInfo
		state := func(want string) {
			wait(t, name+" "+want, 60*time.Second, func() bool {
				info, err = ConnectorOf(ctx, spec, "main", name)
				return err == nil && info.State == want && len(info.Tasks) == 1 && info.Tasks[0].State == want
			})
		}
		act := func(a string) {
			if err := ConnectorAction(ctx, spec, ConnectActionReq{Cluster: "main", Name: name, Action: a}); err != nil {
				t.Fatalf("%s: %v", a, err)
			}
		}
		state("RUNNING")
		if info.Plugin != fileSource || info.Type != "source" || info.Config["file"] != "/etc/hostname" {
			t.Fatalf("%+v", info)
		}
		cls, err := ConnectClusters(ctx, spec)
		if err != nil || len(cls) != 1 || !slices.ContainsFunc(cls[0].Connectors, func(c Connector) bool { return c.Name == name && c.State == "RUNNING" }) {
			t.Fatalf("list: %+v %v", cls, err)
		}
		act("pause")
		state("PAUSED")
		act("resume")
		state("RUNNING")
		act("restart")
		state("RUNNING")
		act("restart-task")
		state("RUNNING")
		act("delete")
		wait(t, name+" gone", 30*time.Second, func() bool {
			_, err := ConnectorOf(ctx, spec, "main", name)
			return err != nil && strings.Contains(err.Error(), "404")
		})
		t.Logf("%s: created, RUNNING, paused, resumed, restarted (connector, task 0), deleted", name)
	})

	t.Run("ksqldb push query", func(t *testing.T) {
		spec := Spec{Driver: Kafka, Params: url.Values{"ksql.url": {"http://localhost:18088"}}.Encode()}
		stream := "MELAIO_ORDERS_" + strings.ToUpper(stamp)
		run := func(sql string) []KsqlResult {
			t.Helper()
			res, err := KsqlRun(ctx, spec, KsqlReq{SQL: sql})
			if err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			return res
		}
		run("CREATE STREAM " + stream + " (id INT, amount DOUBLE) WITH (kafka_topic='" + strings.ToLower(stream) + "', value_format='JSON', partitions=1);")
		t.Cleanup(func() { _, _ = KsqlRun(ctx, spec, KsqlReq{SQL: "DROP STREAM IF EXISTS " + stream + " DELETE TOPIC;"}) })
		tl, head, err := KsqlStream(ctx, spec, KsqlReq{SQL: "SELECT * FROM " + stream + " EMIT CHANGES;", Properties: map[string]string{"auto.offset.reset": "earliest"}})
		if err != nil || head.QueryID == "" || !slices.Equal(head.Columns, []string{"ID", "AMOUNT"}) {
			t.Fatalf("%+v %v", head, err)
		}
		defer tl.Close()
		run("INSERT INTO " + stream + " (id, amount) VALUES (7, 9.5);")
		wait(t, "the pushed row", 30*time.Second, func() bool {
			msgs, _, _ := tl.Since(0)
			return slices.ContainsFunc(msgs, func(m Message) bool { return m.Value == "[7,9.5]" })
		})
		tl.Close()
		if _, _, done := tl.Since(0); !done {
			t.Fatal("Stop didn't stop it")
		}
		t.Logf("push query %s: row [7,9.5] arrived, stopped", head.QueryID)

		copyName := stream + "_COPY"
		run("CREATE STREAM " + copyName + " AS SELECT * FROM " + stream + ";")
		t.Cleanup(func() { _, _ = KsqlRun(ctx, spec, KsqlReq{SQL: "DROP STREAM IF EXISTS " + copyName + " DELETE TOPIC;"}) })
		l, err := KsqlInfo(ctx, spec)
		if err != nil || !slices.ContainsFunc(l.Streams, func(s KsqlSource) bool { return s.Name == stream }) {
			t.Fatalf("streams: %+v %v", l.Streams, err)
		}
		i := slices.IndexFunc(l.Queries, func(q KsqlQuery) bool { return slices.Contains(q.Sinks, copyName) })
		if i < 0 {
			t.Fatalf("no query writes %s: %+v", copyName, l.Queries)
		}
		id := l.Queries[i].ID
		if err := KsqlTerminate(ctx, spec, id); err != nil {
			t.Fatal(err)
		}
		if l, err = KsqlInfo(ctx, spec); err != nil || slices.ContainsFunc(l.Queries, func(q KsqlQuery) bool { return q.ID == id }) {
			t.Fatalf("%s still runs: %+v %v", id, l.Queries, err)
		}
		t.Logf("terminated %s", id)
	})

	rp := Spec{Driver: Kafka, Host: "localhost:29092", Params: url.Values{"rpadmin.url": {"http://localhost:29644"}}.Encode()}
	t.Run("redpanda transforms", func(t *testing.T) {
		const name = "melaio-identity" // deployed by scripts/redpanda-transform/setup.sh
		var tf RedpandaTransform
		var st RedpandaState
		wait(t, name+" running on both partitions", 60*time.Second, func() bool {
			st, _ = RedpandaOf(ctx, rp)
			i := slices.IndexFunc(st.Transforms, func(x RedpandaTransform) bool { return x.Name == name })
			if i < 0 {
				return false
			}
			tf = st.Transforms[i]
			return len(tf.Partitions) == 2 && tf.Partitions[0].Status == "running" && tf.Partitions[1].Status == "running"
		})
		if tf.Input != "melaio-tf-in" || !slices.Equal(tf.Outputs, []string{"melaio-tf-out"}) || !slices.Equal(tf.Env, []string{"MODE"}) {
			t.Fatalf("%+v", tf)
		}
		if b, _ := json.Marshal(st); bytes.Contains(b, []byte("stack-secret")) {
			t.Fatal("an environment value in the answer")
		}
		if err := DeleteTransform(ctx, rp, name); err != nil {
			t.Fatal(err)
		}
		wait(t, name+" gone", 30*time.Second, func() bool {
			st, err := RedpandaOf(ctx, rp)
			return err == nil && st.TransformsError == "" && !slices.ContainsFunc(st.Transforms, func(x RedpandaTransform) bool { return x.Name == name })
		})
		t.Logf("%s: %+v, deleted", name, tf.Partitions)
	})

	t.Run("redpanda balancer and debug bundle", func(t *testing.T) {
		st, err := RedpandaOf(ctx, rp)
		if err != nil || st.Balancer == nil || st.BalancerError != "" || st.Balancer.Status == "" {
			t.Fatalf("balancer: %+v %v", st, err)
		}
		b, err := StartDebugBundle(ctx, rp)
		if err != nil {
			t.Fatal(err)
		}
		wait(t, "the debug bundle", 5*time.Minute, func() bool {
			st, _ = RedpandaOf(ctx, rp)
			if st.Bundle != nil && st.Bundle.JobID == b.JobID && st.Bundle.Status == "error" {
				t.Fatalf("bundle failed: %+v", st.Bundle)
			}
			return st.Bundle != nil && st.Bundle.JobID == b.JobID && st.Bundle.Status == "success"
		})
		var buf bytes.Buffer
		n, err := DownloadDebugBundle(ctx, rp, st.Bundle.Filename, &buf)
		if err != nil || n == 0 || !bytes.HasPrefix(buf.Bytes(), []byte("PK")) {
			t.Fatalf("download: %d %v", n, err)
		}
		t.Logf("balancer %s; bundle %s: %d bytes", st.Balancer.Status, st.Bundle.Filename, n)
	})
}
