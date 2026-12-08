package brokerc

import (
	"context"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
)

// adminCluster is a fake cluster of 3 brokers, no topic.
func adminCluster(t *testing.T) *KafkaConn {
	t.Helper()
	c, err := kfake.NewCluster(kfake.NumBrokers(3))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	k, err := OpenKafka(context.Background(), Spec{Driver: Kafka, Host: strings.Join(c.ListenAddrs(), ",")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Close)
	return k
}

func sptr(s string) *string { return &s }

// findConfig is the last config named key (a fake broker may list a default
// and then the dynamic value that wins over it).
func findConfig(cs []BrokerConfig, key string) (BrokerConfig, bool) {
	var out BrokerConfig
	found := false
	for _, c := range cs {
		if c.Name == key {
			out, found = c, true
		}
	}
	return out, found
}

// setConfigs is the configs set on a topic.
func setConfigs(ti TopicInfo) map[string]string {
	m := map[string]string{}
	for _, c := range ti.Configs {
		if c.Set {
			m[c.Name] = c.Value
		}
	}
	return m
}

func publishAdmin(t *testing.T, k *KafkaConn, topic string, n int, value string) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := k.Publish(context.Background(), PublishReq{Topic: topic, Partition: 0, Key: "k", Value: value}); err != nil {
			t.Fatal(err)
		}
	}
}

// US-P111.5.1/AC1: what's wrong with a partition.
func TestPartitionKinds(t *testing.T) {
	cases := []struct {
		p    kadm.PartitionDetail
		want []string
	}{
		{kadm.PartitionDetail{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2, 3}}, nil},
		{kadm.PartitionDetail{Leader: 1, Replicas: []int32{1, 2, 3}, ISR: []int32{1, 2}}, []string{"under-replicated"}},
		{kadm.PartitionDetail{Leader: -1, Replicas: []int32{3}, ISR: []int32{}, OfflineReplicas: []int32{3}}, []string{"no-leader", "offline", "under-replicated"}},
	}
	for _, c := range cases {
		if got := partitionKinds(c.p); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%+v: %v, want %v", c.p, got, c.want)
		}
	}
}

// US-P111.5.1/AC1: the overview counts brokers, topics and partitions, and
// names the controller.
func TestClusterOverview(t *testing.T) {
	k := adminCluster(t)
	ctx := context.Background()
	if err := k.CreateTopic(ctx, CreateTopicReq{Name: "orders", Partitions: 3, Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	info, err := k.Cluster(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Brokers) != 3 || info.Topics < 1 || info.Partitions < 3 || info.Version == "" {
		t.Fatalf("%+v", info)
	}
	controllers, replicas := 0, 0
	for _, b := range info.Brokers {
		if b.Controller {
			controllers++
		}
		replicas += b.Replicas
	}
	if controllers != 1 || replicas < 3 {
		t.Fatalf("controllers %d, replicas %d: %+v", controllers, replicas, info.Brokers)
	}
	if len(info.Problems) != 0 || info.UnderReplicated+info.Offline+info.NoLeader != 0 {
		t.Fatalf("a healthy cluster has problems: %+v", info.Problems)
	}
}

// US-P111.5.1/AC2: a broker's configs with their source; a dynamic one set
// and deleted; its log dirs and the topics' sizes on it.
func TestBrokerConfigsAndLogDirs(t *testing.T) {
	k := adminCluster(t)
	ctx := context.Background()
	if err := k.CreateTopic(ctx, CreateTopicReq{Name: "orders", Partitions: 1, Replicas: 3}); err != nil {
		t.Fatal(err)
	}
	publishAdmin(t, k, "orders", 3, "hello")
	info, err := k.Cluster(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := info.Brokers[0].ID
	const key = "log.cleaner.backoff.ms"
	b, err := k.Broker(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := findConfig(b.Configs, key); !ok || c.Source != "default" {
		t.Fatalf("%s before: %+v %v", key, c, ok)
	}
	if err := k.SetBrokerConfig(ctx, id, key, sptr("20000")); err != nil {
		t.Fatal(err)
	}
	if b, err = k.Broker(ctx, id); err != nil {
		t.Fatal(err)
	}
	if c, _ := findConfig(b.Configs, key); c.Value != "20000" || !strings.HasPrefix(c.Source, "dynamic") {
		t.Fatalf("%s after set: %+v", key, c)
	}
	if err := k.SetBrokerConfig(ctx, id, key, nil); err != nil {
		t.Fatal(err)
	}
	if b, err = k.Broker(ctx, id); err != nil {
		t.Fatal(err)
	}
	if c, _ := findConfig(b.Configs, key); c.Value == "20000" || strings.HasPrefix(c.Source, "dynamic") {
		t.Fatalf("%s after delete: %+v", key, c)
	}
	if err := k.SetBrokerConfig(ctx, id, " ", sptr("1")); err == nil {
		t.Fatal("a config without a name")
	}
	if b.DirsError != "" || len(b.Dirs) == 0 || b.Dirs[0].Total <= 0 {
		t.Fatalf("log dirs: %+v %s", b.Dirs, b.DirsError)
	}
	var size int64
	for _, br := range info.Brokers {
		x, err := k.Broker(ctx, br.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, ts := range x.Topics {
			if ts.Topic == "orders" {
				size += ts.Size
			}
		}
	}
	if size <= 0 {
		t.Fatal("orders takes no bytes on any broker")
	}
}

// US-P111.5.1/AC3, AC4: the list has each topic's size and under-replicated
// partitions; several configs change in one save, each with its default.
func TestTopicSizeAndConfigs(t *testing.T) {
	k := adminCluster(t)
	ctx := context.Background()
	for _, name := range []string{"orders", "audit"} {
		if err := k.CreateTopic(ctx, CreateTopicReq{Name: name, Partitions: 2, Replicas: 2}); err != nil {
			t.Fatal(err)
		}
	}
	publishAdmin(t, k, "orders", 3, "hello")
	ts, err := k.Topics(ctx)
	if err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int64{}
	for _, x := range ts {
		sizes[x.Name] = x.Size
		if x.UnderReplicated != 0 {
			t.Errorf("%s: %d under-replicated", x.Name, x.UnderReplicated)
		}
	}
	if sizes["orders"] <= 0 || sizes["audit"] != 0 {
		t.Fatalf("sizes %v", sizes)
	}

	set := map[string]*string{"retention.ms": sptr("3600000"), "cleanup.policy": sptr("compact"), "segment.bytes": sptr("1048576")}
	if err := k.SetTopicConfigs(ctx, "orders", set); err != nil {
		t.Fatal(err)
	}
	ti, err := k.Topic(ctx, "orders")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"retention.ms": "3600000", "cleanup.policy": "compact", "segment.bytes": "1048576"}
	if got := setConfigs(ti); !maps.Equal(got, want) {
		t.Fatalf("set %v, want %v", got, want)
	}
	seen := false
	for _, c := range ti.Configs {
		if c.Name == "cleanup.policy" && c.Set {
			seen = true
			if c.Source != "topic" || c.Default != "delete" {
				t.Fatalf("cleanup.policy: %+v (its default is delete)", c)
			}
		}
	}
	if !seen {
		t.Fatal("cleanup.policy isn't set")
	}
	if ti.Topic.Size <= 0 || len(ti.SizeByBroker) == 0 {
		t.Fatalf("size %d by broker %v", ti.Topic.Size, ti.SizeByBroker)
	}

	if err := k.SetTopicConfigs(ctx, "orders", map[string]*string{"cleanup.policy": nil, "segment.bytes": nil}); err != nil {
		t.Fatal(err)
	}
	if ti, err = k.Topic(ctx, "orders"); err != nil {
		t.Fatal(err)
	}
	if got := setConfigs(ti); !maps.Equal(got, map[string]string{"retention.ms": "3600000"}) {
		t.Fatalf("after deleting two: %v", got)
	}
	if err := k.SetTopicConfigs(ctx, "orders", nil); err == nil {
		t.Fatal("nothing to change")
	}
}

// US-P111.5.1/AC4: where the replicas go when the replication factor changes
// or the partitions move to the brokers chosen.
func TestPlanReplicas(t *testing.T) {
	cur := map[int32][]int32{0: {1, 2}, 1: {2, 3}, 2: {3, 1}}
	cases := []struct {
		name    string
		current map[int32][]int32
		rf      int
		brokers []int32
		want    map[int32][]int32
	}{
		{"rf 2 to 3", cur, 3, []int32{1, 2, 3}, map[int32][]int32{0: {1, 2, 3}, 1: {2, 3, 1}, 2: {3, 1, 2}}},
		{"rf 2 to 1 on broker 2", cur, 1, []int32{2}, map[int32][]int32{0: {2}, 1: {2}, 2: {2}}},
		{"as is", cur, 2, []int32{3, 2, 1, 1}, cur},
		{"spread", map[int32][]int32{0: {1}, 1: {1}}, 2, []int32{1, 2, 3}, map[int32][]int32{0: {1, 2}, 1: {1, 3}}},
	}
	for _, c := range cases {
		got, err := planReplicas(c.current, c.rf, c.brokers)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v %v, want %v", c.name, got, err, c.want)
		}
	}
	if _, err := planReplicas(cur, 4, []int32{1, 2, 3}); err == nil || !strings.Contains(err.Error(), "4 replicas need 4 brokers, 3 chosen") {
		t.Fatalf("rf above the brokers: %v", err)
	}
	if _, err := planReplicas(cur, 0, []int32{1}); err == nil {
		t.Fatal("rf 0")
	}
}

// US-P111.5.1/AC4: a reassignment previewed, then run; nothing left to
// cancel once the fake cluster has moved them; preferred leaders elected.
func TestReassignAndElect(t *testing.T) {
	k := adminCluster(t)
	ctx := context.Background()
	if err := k.CreateTopic(ctx, CreateTopicReq{Name: "orders", Partitions: 3, Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	moves, err := k.Reassign(ctx, ReassignReq{Topic: "orders", Replicas: 2, Preview: true})
	if err != nil || len(moves) != 3 {
		t.Fatalf("preview: %v %+v", err, moves)
	}
	for _, m := range moves {
		if len(m.From) != 1 || len(m.To) != 2 || m.To[0] != m.From[0] {
			t.Fatalf("move %+v: the replica it has stays and leads", m)
		}
	}
	ti, err := k.Topic(ctx, "orders")
	if err != nil || ti.Topic.Replicas != 1 {
		t.Fatalf("a preview changed the topic: %v %+v", err, ti.Topic)
	}
	if _, err := k.Reassign(ctx, ReassignReq{Topic: "orders", Replicas: 2}); err != nil {
		t.Fatal(err)
	}
	if rs, err := k.Reassignments(ctx, "orders"); err != nil || len(rs) != 0 {
		t.Fatalf("still moving: %v %+v", err, rs)
	}
	if err := k.CancelReassign(ctx, "orders", nil); err != nil {
		t.Fatalf("nothing to cancel: %v", err)
	}
	for _, c := range []struct {
		q    ReassignReq
		want string
	}{
		{ReassignReq{Topic: "orders", Replicas: 4}, "4 replicas need 4 brokers"},
		{ReassignReq{Topic: "orders", Brokers: []int32{99}}, "there's no broker 99"},
		{ReassignReq{Topic: "orders", Assign: map[int32][]int32{7: {0}}}, "no partition 7"},
		{ReassignReq{Topic: "nope", Replicas: 1}, "nope"},
	} {
		if _, err := k.Reassign(ctx, c.q); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.q, err, c.want)
		}
	}
	el, err := k.ElectLeaders(ctx, "orders")
	if err != nil || len(el) != 3 {
		t.Fatalf("elect: %v %+v", err, el)
	}
	for _, e := range el {
		if e.Result == "failed" {
			t.Errorf("partition %d: %s", e.Partition, e.Err)
		}
	}
}

// US-P111.5.1/AC5: a clone has the same partitions, replication factor and
// configs, no messages; a recreated topic is empty and as it was.
func TestCloneAndRecreate(t *testing.T) {
	k := adminCluster(t)
	ctx := context.Background()
	cfg := map[string]string{"retention.ms": "3600000", "cleanup.policy": "compact"}
	if err := k.CreateTopic(ctx, CreateTopicReq{Name: "orders", Partitions: 3, Replicas: 2, Configs: cfg}); err != nil {
		t.Fatal(err)
	}
	publishAdmin(t, k, "orders", 2, "hello")
	if err := k.CloneTopic(ctx, "orders", "orders-copy"); err != nil {
		t.Fatal(err)
	}
	same := func(name string) {
		t.Helper()
		ti, err := k.Topic(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if ti.Topic.Partitions != 3 || ti.Topic.Replicas != 2 || ti.Topic.Messages != 0 || !maps.Equal(setConfigs(ti), cfg) {
			t.Fatalf("%s: %+v configs %v", name, ti.Topic, setConfigs(ti))
		}
	}
	same("orders-copy")
	for _, to := range []string{"", "orders", "orders-copy"} {
		if err := k.CloneTopic(ctx, "orders", to); err == nil {
			t.Errorf("clone to %q", to)
		}
	}
	if err := k.RecreateTopic(ctx, "orders"); err != nil {
		t.Fatal(err)
	}
	same("orders")
}
