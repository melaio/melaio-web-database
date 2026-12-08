package brokerc

import (
	"context"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
)

// offsetsKafka is a cluster where "orders" has 3 partitions of 10 messages
// each (message i stamped base+i s), group "billing" is at 2, 4 and 6 on them
// and group "ledger" at 0 on the empty "audit".
func offsetsKafka(t *testing.T) (*KafkaConn, []string, time.Time) {
	t.Helper()
	c, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(3, "orders", "audit"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	ctx := context.Background()
	seeds := c.ListenAddrs()
	k, err := OpenKafka(ctx, Spec{Driver: Kafka, Host: strings.Join(seeds, ",")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Close)
	pr, err := kgo.NewClient(kgo.SeedBrokers(seeds...), kgo.RecordPartitioner(kgo.ManualPartitioner()))
	if err != nil {
		t.Fatal(err)
	}
	defer pr.Close()
	base := time.Now().Add(-time.Hour).Truncate(time.Second)
	for p := int32(0); p < 3; p++ {
		for i := 0; i < 10; i++ {
			r := &kgo.Record{Topic: "orders", Partition: p, Value: []byte(fmt.Sprint(i)), Timestamp: base.Add(time.Duration(i) * time.Second)}
			if err := pr.ProduceSync(ctx, r).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
	}
	commitAt(t, k, "billing", "orders", 2, 4, 6)
	commitAt(t, k, "ledger", "audit", 0)
	return k, seeds, base
}

// commitAt commits group's offset on partition i of topic at at[i].
func commitAt(t *testing.T, k *KafkaConn, group, topic string, at ...int64) {
	t.Helper()
	offs := make(kadm.Offsets)
	for p, o := range at {
		offs.AddOffset(topic, int32(p), o, -1)
	}
	res, err := k.adm.CommitOffsets(context.Background(), group, offs)
	if err == nil {
		err = res.Error()
	}
	if err != nil {
		t.Fatal(err)
	}
}

// committedOn is group's committed offset on each partition of topic.
func committedOn(t *testing.T, k *KafkaConn, group, topic string) map[int32]int64 {
	t.Helper()
	os, err := k.adm.FetchOffsets(context.Background(), group)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int32]int64{}
	for p, o := range os[topic] {
		if o.Err == nil && o.At >= 0 {
			out[p] = o.At
		}
	}
	return out
}

// US-P111.4.1/AC1: each partition moves on its own — to an offset, the
// start, the end or a time; the preview answers the old offset, the new one
// and the lag after it, and commits nothing.
func TestEditOffsetsByPartition(t *testing.T) {
	k, _, base := offsetsKafka(t)
	ctx := context.Background()
	edits := []OffsetEdit{
		{Topic: "orders", Partition: 0, To: "offset", Offset: 5},
		{Topic: "orders", Partition: 1, To: "start"},
		{Topic: "orders", Partition: 2, To: "time", Time: base.Add(7 * time.Second).UnixMilli()},
	}
	want := []OffsetPlan{
		{Topic: "orders", Partition: 0, Old: 2, New: 5, End: 10, Lag: 5},
		{Topic: "orders", Partition: 1, Old: 4, New: 0, End: 10, Lag: 10},
		{Topic: "orders", Partition: 2, Old: 6, New: 7, End: 10, Lag: 3},
	}
	plan, err := k.EditOffsets(ctx, EditOffsetsReq{Group: "billing", Edits: edits, Preview: true})
	if err != nil || !reflect.DeepEqual(plan, want) {
		t.Fatalf("preview: %+v %v", plan, err)
	}
	if got := committedOn(t, k, "billing", "orders"); !maps.Equal(got, map[int32]int64{0: 2, 1: 4, 2: 6}) {
		t.Fatalf("the preview committed: %v", got)
	}
	if plan, err = k.EditOffsets(ctx, EditOffsetsReq{Group: "billing", Edits: edits}); err != nil || !reflect.DeepEqual(plan, want) {
		t.Fatalf("save: %+v %v", plan, err)
	}
	if got := committedOn(t, k, "billing", "orders"); !maps.Equal(got, map[int32]int64{0: 5, 1: 0, 2: 7}) {
		t.Fatalf("after save: %v", got)
	}
	// Only the partition named moves.
	plan, err = k.EditOffsets(ctx, EditOffsetsReq{Group: "billing", Edits: []OffsetEdit{{Topic: "orders", Partition: 1, To: "end"}}})
	if err != nil || len(plan) != 1 || plan[0].Old != 0 || plan[0].New != 10 || plan[0].Lag != 0 {
		t.Fatalf("to the end: %+v %v", plan, err)
	}
	if got := committedOn(t, k, "billing", "orders"); !maps.Equal(got, map[int32]int64{0: 5, 1: 10, 2: 7}) {
		t.Fatalf("after the end: %v", got)
	}
	for _, bad := range [][]OffsetEdit{
		{{Topic: "orders", Partition: 0, To: "offset", Offset: 11}},
		{{Topic: "orders", Partition: 3, To: "start"}},
		{{Topic: "nope", Partition: 0, To: "end"}},
		{{Topic: "orders", Partition: 0, To: "middle"}},
		{edits[0], edits[0]},
		{},
	} {
		if _, err := k.EditOffsets(ctx, EditOffsetsReq{Group: "billing", Edits: bad}); err == nil {
			t.Errorf("%+v was done", bad)
		}
	}
	if got := committedOn(t, k, "billing", "orders"); !maps.Equal(got, map[int32]int64{0: 5, 1: 10, 2: 7}) {
		t.Fatalf("after refused edits: %v", got)
	}
}

// US-P111.4.1/AC1 and AC4: while a consumer is in the group, saving is
// refused with what to do (the preview still answers) and the group shows the
// member's lag; once it leaves, the edit goes through.
func TestEditOffsetsRefusedWhileConsumersRun(t *testing.T) {
	k, seeds, _ := offsetsKafka(t)
	ctx := context.Background()
	cons, err := kgo.NewClient(kgo.SeedBrokers(seeds...), kgo.ConsumerGroup("billing"), kgo.ConsumeTopics("orders"), kgo.DisableAutoCommit())
	if err != nil {
		t.Fatal(err)
	}
	left := false
	defer func() {
		if !left {
			cons.Close()
		}
	}()
	var info GroupInfo
	for deadline := time.Now().Add(20 * time.Second); ; {
		pctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
		cons.PollFetches(pctx)
		cancel()
		if info, err = k.Group(ctx, "billing"); err == nil && len(info.Members) == 1 && len(info.Members[0].Assigned) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the consumer didn't join: %+v %v", info, err)
		}
	}
	// AC4: the member is behind 8 + 6 + 4.
	if info.Members[0].Lag != 18 {
		t.Fatalf("member lag: %+v", info.Members)
	}
	edit := EditOffsetsReq{Group: "billing", Edits: []OffsetEdit{{Topic: "orders", Partition: 0, To: "end"}}}
	if _, err := k.EditOffsets(ctx, edit); err == nil || !strings.Contains(err.Error(), "stop them first") {
		t.Fatalf("save with a consumer: %v", err)
	}
	if got := committedOn(t, k, "billing", "orders"); !maps.Equal(got, map[int32]int64{0: 2, 1: 4, 2: 6}) {
		t.Fatalf("the refused edit committed: %v", got)
	}
	edit.Preview = true
	if plan, err := k.EditOffsets(ctx, edit); err != nil || len(plan) != 1 || plan[0].New != 10 {
		t.Fatalf("preview with a consumer: %+v %v", plan, err)
	}
	cons.Close()
	left = true
	edit.Preview = false
	for deadline := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		if _, err = k.EditOffsets(ctx, edit); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("after the consumer left: %v", err)
		}
	}
	if got := committedOn(t, k, "billing", "orders"); !maps.Equal(got, map[int32]int64{0: 10, 1: 4, 2: 6}) {
		t.Fatalf("after save: %v", got)
	}
}

// US-P111.4.1/AC2: deleting a group's offsets on one partition, then on the
// whole topic, leaves none there; its other topics keep theirs.
func TestDeleteOffsets(t *testing.T) {
	k, _, _ := offsetsKafka(t)
	ctx := context.Background()
	commitAt(t, k, "billing", "audit", 0)
	if err := k.DeleteOffsets(ctx, DeleteOffsetsReq{Group: "billing", Topic: "orders", Partition: 1}); err != nil {
		t.Fatal(err)
	}
	if got := committedOn(t, k, "billing", "orders"); !maps.Equal(got, map[int32]int64{0: 2, 2: 6}) {
		t.Fatalf("after partition 1: %v", got)
	}
	if err := k.DeleteOffsets(ctx, DeleteOffsetsReq{Group: "billing", Topic: "orders", Partition: -1}); err != nil {
		t.Fatal(err)
	}
	if got := committedOn(t, k, "billing", "orders"); len(got) != 0 {
		t.Fatalf("after the topic: %v", got)
	}
	if got := committedOn(t, k, "billing", "audit"); !maps.Equal(got, map[int32]int64{0: 0}) {
		t.Fatalf("audit: %v", got)
	}
	if err := k.DeleteOffsets(ctx, DeleteOffsetsReq{Group: "billing", Topic: "orders", Partition: -1}); err == nil || !strings.Contains(err.Error(), "no committed offset") {
		t.Fatalf("again: %v", err)
	}
}

// US-P111.4.1/AC3: a topic's Consumers tab lists the groups with offsets on
// it — not the others — with their state and lag on each partition.
func TestTopicGroups(t *testing.T) {
	k, _, _ := offsetsKafka(t)
	ctx := context.Background()
	gs, err := k.TopicGroups(ctx, "orders")
	if err != nil || len(gs) != 1 {
		t.Fatalf("orders: %+v %v", gs, err)
	}
	g := gs[0]
	if g.Name != "billing" || g.State != "Empty" || g.Members != 0 || g.Lag != 18 || len(g.Offsets) != 3 {
		t.Fatalf("billing: %+v", g)
	}
	for i, o := range g.Offsets {
		if o.Topic != "orders" || o.Partition != int32(i) || o.Lag != []int64{8, 6, 4}[i] {
			t.Errorf("partition %d: %+v", i, o)
		}
	}
	if gs, err := k.TopicGroups(ctx, "audit"); err != nil || len(gs) != 1 || gs[0].Name != "ledger" {
		t.Fatalf("audit: %+v %v", gs, err)
	}
}
