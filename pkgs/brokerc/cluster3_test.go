package brokerc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// stack3 is the compose file of the 3-broker cluster, from this package.
const stack3 = "../../scripts/kafka-stack-3.yml"

// US-P111.5.1 (Required tests) on a cluster of 3 brokers: a broker config
// set and deleted, the replication factor changed, partitions reassigned (and
// a reassignment cancelled), preferred leaders elected, a topic cloned, and
// under-replicated partitions once a broker stops —
//
//	docker compose -f scripts/kafka-stack-3.yml up -d --wait
//	KAFKA_STACK3=1 go test ./pkgs/brokerc -run TestKafkaCluster3 -v -timeout 10m
//	docker compose -f scripts/kafka-stack-3.yml down -v
func TestKafkaCluster3(t *testing.T) {
	if os.Getenv("KAFKA_STACK3") == "" {
		t.Skip("set KAFKA_STACK3=1 with scripts/kafka-stack-3.yml up")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	k, err := OpenKafka(ctx, Spec{Driver: Kafka, Host: "localhost:39092,localhost:39093,localhost:39094"})
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	topic := fmt.Sprintf("melaio-admin-%d", time.Now().UnixNano())
	if err := k.CreateTopic(ctx, CreateTopicReq{Name: topic, Partitions: 3, Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = k.DeleteTopic(context.Background(), topic) })

	t.Run("overview", func(t *testing.T) {
		info, err := k.Cluster(ctx)
		if err != nil || len(info.Brokers) != 3 || info.Controller < 0 || info.Version == "" || len(info.Problems) != 0 {
			t.Fatalf("%v %+v", err, info)
		}
		t.Logf("version %s, controller %d, %d topics, %d partitions", info.Version, info.Controller, info.Topics, info.Partitions)
	})

	t.Run("broker config", func(t *testing.T) {
		const key = "log.cleaner.backoff.ms"
		if err := k.SetBrokerConfig(ctx, 1, key, sptr("20000")); err != nil {
			t.Fatal(err)
		}
		b, err := k.Broker(ctx, 1)
		if err != nil {
			t.Fatal(err)
		}
		if c, _ := findConfig(b.Configs, key); c.Value != "20000" || c.Source != "dynamic" {
			t.Fatalf("broker 1 after set: %+v", c)
		}
		if o, err := k.Broker(ctx, 2); err != nil {
			t.Fatal(err)
		} else if c, _ := findConfig(o.Configs, key); c.Source == "dynamic" {
			t.Fatalf("broker 2 changed too: %+v", c)
		}
		if err := k.SetBrokerConfig(ctx, 1, key, nil); err != nil {
			t.Fatal(err)
		}
		if b, err = k.Broker(ctx, 1); err != nil {
			t.Fatal(err)
		}
		if c, _ := findConfig(b.Configs, key); c.Source == "dynamic" || c.Value == "20000" {
			t.Fatalf("broker 1 after delete: %+v", c)
		}
		if b.DirsError != "" || len(b.Dirs) == 0 || b.Dirs[0].Total <= 0 {
			t.Fatalf("log dirs: %+v %s", b.Dirs, b.DirsError)
		}
	})

	t.Run("replication factor", func(t *testing.T) {
		if _, err := k.Reassign(ctx, ReassignReq{Topic: topic, Replicas: 3}); err != nil {
			t.Fatal(err)
		}
		waitReplicas(t, k, topic, func(p Partition) bool { return len(p.Replicas) == 3 && len(p.ISR) == 3 })
	})

	t.Run("reassign", func(t *testing.T) {
		if _, err := k.Reassign(ctx, ReassignReq{Topic: topic, Replicas: 1, Brokers: []int32{2}}); err != nil {
			t.Fatal(err)
		}
		waitReplicas(t, k, topic, func(p Partition) bool { return slices.Equal(p.Replicas, []int32{2}) })
	})

	t.Run("cancel reassign", func(t *testing.T) {
		// 2 MB on partition 0, copied at 1 KB/s: still moving when cancelled.
		publishAdmin(t, k, topic, 200, strings.Repeat("x", 10_000))
		throttle := func(v *string) error {
			for _, id := range []int32{1, 2, 3} {
				for _, key := range []string{"leader.replication.throttled.rate", "follower.replication.throttled.rate"} {
					if err := k.SetBrokerConfig(context.Background(), id, key, v); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := throttle(sptr("1024")); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := throttle(nil); err != nil {
				t.Error(err)
			}
		})
		if err := k.SetTopicConfigs(ctx, topic, map[string]*string{"leader.replication.throttled.replicas": sptr("*"), "follower.replication.throttled.replicas": sptr("*")}); err != nil {
			t.Fatal(err)
		}
		if _, err := k.Reassign(ctx, ReassignReq{Topic: topic, Assign: map[int32][]int32{0: {2, 3}}}); err != nil {
			t.Fatal(err)
		}
		rs, err := k.Reassignments(ctx, topic)
		if err != nil || len(rs) != 1 || rs[0].Partition != 0 || !slices.Equal(rs[0].Adding, []int32{3}) {
			t.Fatalf("progress: %v %+v", err, rs)
		}
		if err := k.CancelReassign(ctx, topic, nil); err != nil {
			t.Fatal(err)
		}
		waitReplicas(t, k, topic, func(p Partition) bool { return slices.Equal(p.Replicas, []int32{2}) })
	})

	t.Run("elect preferred leader", func(t *testing.T) {
		el, err := k.ElectLeaders(ctx, topic)
		if err != nil || len(el) != 3 {
			t.Fatalf("%v %+v", err, el)
		}
		for _, e := range el {
			if e.Result == "failed" {
				t.Errorf("partition %d: %s", e.Partition, e.Err)
			}
		}
	})

	t.Run("clone", func(t *testing.T) {
		if err := k.SetTopicConfigs(ctx, topic, map[string]*string{"retention.ms": sptr("3600000")}); err != nil {
			t.Fatal(err)
		}
		copyName := topic + "-copy"
		if err := k.CloneTopic(ctx, topic, copyName); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = k.DeleteTopic(context.Background(), copyName) })
		src, err := k.Topic(ctx, topic)
		if err != nil {
			t.Fatal(err)
		}
		// A new topic reaches every broker's metadata a moment later.
		var dst TopicInfo
		for end := time.Now().Add(15 * time.Second); ; time.Sleep(500 * time.Millisecond) {
			if dst, err = k.Topic(ctx, copyName); err == nil && mapsEqual(setConfigs(dst), setConfigs(src)) || time.Now().After(end) {
				break
			}
		}
		if err != nil {
			t.Fatal(err)
		}
		if dst.Topic.Partitions != src.Topic.Partitions || dst.Topic.Replicas != src.Topic.Replicas || dst.Topic.Messages != 0 ||
			!mapsEqual(setConfigs(dst), setConfigs(src)) || setConfigs(dst)["retention.ms"] != "3600000" {
			t.Fatalf("clone %+v %v of %+v %v", dst.Topic, setConfigs(dst), src.Topic, setConfigs(src))
		}
	})

	// Last: it stops a broker.
	t.Run("under-replicated", func(t *testing.T) {
		rf3 := topic + "-rf3"
		if err := k.CreateTopic(ctx, CreateTopicReq{Name: rf3, Partitions: 3, Replicas: 3}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = k.DeleteTopic(context.Background(), rf3) })
		compose3(t, "stop", "kafka-3")
		t.Cleanup(func() { compose3(t, "up", "-d", "--wait", "kafka-3") })
		deadline := time.Now().Add(90 * time.Second)
		for {
			info, err := k.Cluster(ctx)
			under := 0
			for _, p := range info.Problems {
				if p.Topic == rf3 && slices.Contains(p.Kinds, "under-replicated") {
					under++
				}
			}
			if err == nil && under == 3 && info.UnderReplicated >= 3 && len(info.Brokers) == 2 {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%d under-replicated partitions of %s after 90 s: %v %+v", under, rf3, err, info)
			}
			time.Sleep(2 * time.Second)
		}
	})
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

// compose3 runs docker compose on the 3-broker stack.
func compose3(t *testing.T, args ...string) {
	t.Helper()
	out, err := exec.Command("docker", append([]string{"compose", "-f", stack3}, args...)...).CombinedOutput()
	if err != nil {
		t.Errorf("docker compose %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// waitReplicas waits up to 90 s for the topic to stop moving and every
// partition to be as ok wants.
func waitReplicas(t *testing.T, k *KafkaConn, topic string, ok func(Partition) bool) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	// Each broker answers from its own copy of the metadata, a moment apart:
	// three reads in a row must agree.
	for seen := 0; ; {
		ti, err := k.Topic(context.Background(), topic)
		rs, err2 := k.Reassignments(context.Background(), topic)
		done := err == nil && err2 == nil && len(rs) == 0
		for _, p := range ti.Partitions {
			done = done && ok(p)
		}
		if !done {
			seen = 0
		} else if seen++; seen == 3 {
			return
		} else {
			continue
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s after 90 s: %v %v moving %+v partitions %+v", topic, err, err2, rs, ti.Partitions)
		}
		time.Sleep(time.Second)
	}
}
