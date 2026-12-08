package brokerc

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
)

// Cluster and topic administration (US-P111.5.1): the cluster's health, a
// broker's configs and log dirs, moving partitions between brokers, electing
// preferred leaders, cloning and recreating topics.

// adminTimeout bounds the calls of the cluster pages, so a broker that's gone
// says so instead of holding the page until a proxy answers 502 (NFR-P111.3).
const adminTimeout = 20 * time.Second

// adminErr says why an admin call ran out of time (pctx is ctx with adminTimeout).
func adminErr(ctx, pctx context.Context, err error, what string) error {
	if err != nil && pctx.Err() != nil && ctx.Err() == nil {
		return fmt.Errorf("the brokers didn't answer about %s in %s", what, adminTimeout)
	}
	return err
}

// alterErr is the first error of an AlterConfigs call, with the broker's words.
func alterErr(rs kadm.AlterConfigsResponses, err error) error {
	if err != nil {
		return err
	}
	for _, r := range rs {
		if r.Err != nil {
			return withMessage(r.Err, r.ErrMessage)
		}
	}
	return nil
}

// ids is a list of broker IDs, never null in JSON.
func ids(x []int32) []int32 {
	if x == nil {
		return []int32{}
	}
	return x
}

// ---------- cluster overview ----------

// PartitionProblem is a partition that isn't healthy. Kinds: no-leader,
// offline (a replica's broker or log dir is down), under-replicated (fewer
// in-sync replicas than replicas).
type PartitionProblem struct {
	Topic     string   `json:"topic"`
	Partition int32    `json:"partition"`
	Leader    int32    `json:"leader"`
	Replicas  []int32  `json:"replicas"`
	ISR       []int32  `json:"isr"`
	Offline   []int32  `json:"offline,omitempty"`
	Kinds     []string `json:"kinds"`
}

// ClusterBroker is a broker of the overview: Replicas, how many partition
// replicas it holds; Leaders, how many of them it leads.
type ClusterBroker struct {
	ID         int32  `json:"id"`
	Host       string `json:"host"`
	Port       int32  `json:"port"`
	Rack       string `json:"rack,omitempty"`
	Controller bool   `json:"controller,omitempty"`
	Version    string `json:"version,omitempty"`
	Replicas   int    `json:"replicas"`
	Leaders    int    `json:"leaders"`
}

// ClusterInfo is the cluster overview (SCR-KAFKA-CLUSTER): only the brokers
// that are up are listed, as the metadata has them.
type ClusterInfo struct {
	Version         string             `json:"version,omitempty"`
	Cluster         string             `json:"cluster,omitempty"`
	Controller      int32              `json:"controller"`
	Brokers         []ClusterBroker    `json:"brokers"`
	Topics          int                `json:"topics"`
	Partitions      int                `json:"partitions"`
	UnderReplicated int                `json:"underReplicated"`
	Offline         int                `json:"offline"`
	NoLeader        int                `json:"noLeader"`
	Problems        []PartitionProblem `json:"problems"`
}

// partitionKinds is what's wrong with a partition (nil: nothing).
func partitionKinds(p kadm.PartitionDetail) []string {
	var ks []string
	if p.Leader < 0 {
		ks = append(ks, "no-leader")
	}
	if len(p.OfflineReplicas) > 0 {
		ks = append(ks, "offline")
	}
	if len(p.ISR) < len(p.Replicas) {
		ks = append(ks, "under-replicated")
	}
	return ks
}

// Cluster is the overview: version, controller, brokers, topics, partitions
// and the partitions that aren't healthy, each with its topic.
func (k *KafkaConn) Cluster(ctx context.Context) (ClusterInfo, error) {
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	m, err := k.adm.Metadata(pctx)
	if err != nil {
		return ClusterInfo{}, adminErr(ctx, pctx, err, "the cluster")
	}
	info := ClusterInfo{Cluster: m.Cluster, Controller: m.Controller, Brokers: []ClusterBroker{}, Problems: []PartitionProblem{}}
	at := map[int32]int{}
	for _, b := range m.Brokers {
		x := ClusterBroker{ID: b.NodeID, Host: b.Host, Port: b.Port, Controller: b.NodeID == m.Controller}
		if b.Rack != nil {
			x.Rack = *b.Rack
		}
		at[b.NodeID] = len(info.Brokers)
		info.Brokers = append(info.Brokers, x)
	}
	for _, t := range m.Topics.Sorted() {
		info.Topics++
		for _, p := range t.Partitions.Sorted() {
			info.Partitions++
			for _, r := range p.Replicas {
				if i, ok := at[r]; ok {
					info.Brokers[i].Replicas++
				}
			}
			if i, ok := at[p.Leader]; ok {
				info.Brokers[i].Leaders++
			}
			kinds := partitionKinds(p)
			if len(kinds) == 0 {
				continue
			}
			for _, kd := range kinds {
				switch kd {
				case "no-leader":
					info.NoLeader++
				case "offline":
					info.Offline++
				case "under-replicated":
					info.UnderReplicated++
				}
			}
			info.Problems = append(info.Problems, PartitionProblem{
				Topic: t.Topic, Partition: p.Partition, Leader: p.Leader,
				Replicas: ids(p.Replicas), ISR: ids(p.ISR), Offline: p.OfflineReplicas, Kinds: kinds,
			})
		}
	}
	info.Version = k.versions(ctx, info.Brokers)
	return info, nil
}

// versions guesses each broker's version from the API versions it speaks (the
// protocol has no version field) and gives the cluster's: one, or each one when
// they differ. A broker that doesn't answer in 5 s has none.
func (k *KafkaConn) versions(ctx context.Context, brokers []ClusterBroker) string {
	vctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	vs, _ := k.adm.ApiVersions(vctx)
	var all []string
	for _, v := range vs.Sorted() {
		if v.Err != nil {
			continue
		}
		g := v.VersionGuess()
		for i := range brokers {
			if brokers[i].ID == v.NodeID {
				brokers[i].Version = g
			}
		}
		if !slices.Contains(all, g) {
			all = append(all, g)
		}
	}
	return strings.Join(all, ", ")
}

// ---------- brokers ----------

// BrokerConfig is a broker's config. Source: default, static (server.properties),
// dynamic (set on this broker), dynamic-default (set for every broker), …;
// Default: the value it goes back to once its dynamic value is deleted.
// A sensitive config has no value.
type BrokerConfig struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Source    string `json:"source"`
	Default   string `json:"default,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
}

// LogDir is one of a broker's log dirs: Size, the bytes its partitions take;
// Total and Usable, its volume's (-1: the broker doesn't say).
type LogDir struct {
	Dir    string `json:"dir"`
	Size   int64  `json:"size"`
	Total  int64  `json:"total"`
	Usable int64  `json:"usable"`
	Err    string `json:"error,omitempty"`
}

// TopicSize is how much of a topic a broker holds.
type TopicSize struct {
	Topic      string `json:"topic"`
	Size       int64  `json:"size"`
	Partitions int    `json:"partitions"`
}

// KafkaBroker is a broker's page: its configs, log dirs and topics by size.
type KafkaBroker struct {
	ID        int32          `json:"id"`
	Configs   []BrokerConfig `json:"configs"`
	Dirs      []LogDir       `json:"dirs"`
	DirsError string         `json:"dirsError,omitempty"`
	Topics    []TopicSize    `json:"topics"`
}

// sourceName names where a config's value comes from (kmsg.ConfigSource).
func sourceName(s int8) string {
	switch s {
	case 1:
		return "topic"
	case 2:
		return "dynamic"
	case 3:
		return "dynamic-default"
	case 4:
		return "static"
	case 5:
		return "default"
	case 6:
		return "logger"
	}
	return "unknown"
}

// fallback is the value a config goes back to once its own is deleted: the
// next of its synonyms (its own value when nothing else is set). A default in
// hours or minutes for a .ms config is given in ms.
func fallback(c kadm.Config) string {
	for _, s := range c.Synonyms {
		if s.Source == c.Source || s.Value == nil {
			continue
		}
		v := *s.Value
		if strings.HasSuffix(c.Key, ".ms") {
			if n, err := strconv.ParseInt(v, 10, 64); err == nil {
				switch {
				case strings.HasSuffix(s.Key, ".hours"):
					v = strconv.FormatInt(n*3_600_000, 10)
				case strings.HasSuffix(s.Key, ".minutes"):
					v = strconv.FormatInt(n*60_000, 10)
				}
			}
		}
		return v
	}
	if c.Source >= 1 && c.Source <= 3 { // set, and the brokers don't say what's under it
		return ""
	}
	return c.MaybeValue()
}

// Broker is one broker's configs, with their source, and its log dirs with
// the size of each topic on it. Log dirs it can't describe leave DirsError.
func (k *KafkaConn) Broker(ctx context.Context, id int32) (KafkaBroker, error) {
	pctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	out := KafkaBroker{ID: id, Configs: []BrokerConfig{}, Dirs: []LogDir{}, Topics: []TopicSize{}}
	rcs, err := k.adm.DescribeBrokerConfigs(pctx, id)
	if err != nil {
		return out, adminErr(ctx, pctx, err, fmt.Sprintf("broker %d", id))
	}
	for _, rc := range rcs {
		if rc.Err != nil {
			return out, withMessage(rc.Err, rc.ErrMessage)
		}
		for _, c := range rc.Configs {
			out.Configs = append(out.Configs, BrokerConfig{
				Name: c.Key, Value: c.MaybeValue(), Source: sourceName(int8(c.Source)), Default: fallback(c), Sensitive: c.Sensitive,
			})
		}
	}
	sort.SliceStable(out.Configs, func(i, j int) bool { return out.Configs[i].Name < out.Configs[j].Name })
	dirs, err := k.adm.DescribeBrokerLogDirs(pctx, id, nil)
	if err != nil {
		out.DirsError = adminErr(ctx, pctx, err, fmt.Sprintf("broker %d's log dirs", id)).Error()
		return out, nil
	}
	sizes := map[string]*TopicSize{}
	for _, d := range dirs.Sorted() {
		x := LogDir{Dir: d.Dir, Size: d.Size(), Total: d.TotalBytes, Usable: d.UsableBytes}
		if d.Err != nil {
			x.Err = d.Err.Error()
		}
		out.Dirs = append(out.Dirs, x)
		d.Topics.Each(func(p kadm.DescribedLogDirPartition) {
			s := sizes[p.Topic]
			if s == nil {
				s = &TopicSize{Topic: p.Topic}
				sizes[p.Topic] = s
			}
			s.Size += p.Size
			s.Partitions++
		})
	}
	for _, s := range sizes {
		out.Topics = append(out.Topics, *s)
	}
	sort.Slice(out.Topics, func(i, j int) bool {
		a, b := out.Topics[i], out.Topics[j]
		return a.Size > b.Size || a.Size == b.Size && a.Topic < b.Topic
	})
	return out, nil
}

// SetBrokerConfig sets a dynamic config of one broker (broker < 0: the
// cluster-wide default every broker takes); value nil deletes it, back to the
// static or default value.
func (k *KafkaConn) SetBrokerConfig(ctx context.Context, broker int32, key string, value *string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("name the config")
	}
	op := kadm.SetConfig
	if value == nil {
		op = kadm.DeleteConfig
	}
	var brokers []int32
	if broker >= 0 {
		brokers = []int32{broker}
	}
	rs, err := k.adm.AlterBrokerConfigs(ctx, []kadm.AlterConfig{{Op: op, Name: key, Value: value}}, brokers...)
	if err := alterErr(rs, err); err != nil || broker < 0 {
		return err
	}
	settle(ctx, func() (kadm.ResourceConfigs, error) { return k.adm.DescribeBrokerConfigs(ctx, broker) }, map[string]*string{key: value}, 2)
	return nil
}

// settle waits (up to 5 s) until describe shows every config of set applied,
// three times in a row: each broker applies a change from its own copy of the
// metadata log and any broker may describe a topic's configs, so a page
// reloaded (or a topic cloned) right after could still get the old values.
func settle(ctx context.Context, describe func() (kadm.ResourceConfigs, error), set map[string]*string, src int8) {
	seen := 0
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); {
		if rcs, err := describe(); err == nil && applied(rcs, set, src) {
			if seen++; seen == 3 {
				return
			}
			continue
		}
		seen = 0
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// applied is whether rcs describe each config of set as set to its value from
// source src (2: a broker's dynamic config, 1: a topic's), or, for a nil
// value, as not set from src any more.
func applied(rcs kadm.ResourceConfigs, set map[string]*string, src int8) bool {
	for key, value := range set {
		var at *string // what src sets key to; nil: nothing
		for _, rc := range rcs {
			for _, c := range rc.Configs {
				if c.Key == key && int8(c.Source) == src {
					v := c.MaybeValue()
					at = &v
				}
			}
		}
		if (value == nil) != (at == nil) || value != nil && *at != *value {
			return false
		}
	}
	return true
}

// topicSizes is how many bytes each topic takes on each broker's disks, every
// replica counted. A broker that doesn't answer in 10 s (or that refuses to
// describe its log dirs) isn't counted; ok is false when none answered.
func (k *KafkaConn) topicSizes(ctx context.Context, s kadm.TopicsSet) (map[string]map[int32]int64, bool) {
	pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	all, _ := k.adm.DescribeAllLogDirs(pctx, s)
	if len(all) == 0 {
		return nil, false
	}
	out := map[string]map[int32]int64{}
	all.Each(func(d kadm.DescribedLogDir) {
		d.Topics.Each(func(p kadm.DescribedLogDirPartition) {
			if out[p.Topic] == nil {
				out[p.Topic] = map[int32]int64{}
			}
			out[p.Topic][p.Broker] += p.Size
		})
	})
	return out, true
}

func sumSizes(by map[int32]int64) int64 {
	var n int64
	for _, s := range by {
		n += s
	}
	return n
}

// ---------- topic configs ----------

// SetTopicConfigs changes several of a topic's configs in one call (a nil
// value: back to its default); the broker checks them all before it applies any.
func (k *KafkaConn) SetTopicConfigs(ctx context.Context, topic string, set map[string]*string) error {
	if len(set) == 0 {
		return errors.New("change at least one config")
	}
	var acs []kadm.AlterConfig
	for _, key := range slices.Sorted(maps.Keys(set)) {
		op := kadm.SetConfig
		if set[key] == nil {
			op = kadm.DeleteConfig
		}
		acs = append(acs, kadm.AlterConfig{Op: op, Name: key, Value: set[key]})
	}
	rs, err := k.adm.AlterTopicConfigs(ctx, acs, topic)
	if err := alterErr(rs, err); err != nil {
		return err
	}
	settle(ctx, func() (kadm.ResourceConfigs, error) { return k.adm.DescribeTopicConfigs(ctx, topic) }, set, 1)
	return nil
}

// ---------- moving partitions ----------

// ReassignReq moves a topic's partitions: to Replicas replicas each (0: as
// many as now) on Brokers (none: any broker), or to the replicas Assign gives
// each partition. Preview only says what would move.
type ReassignReq struct {
	Topic    string            `json:"topic"`
	Replicas int               `json:"replicas,omitempty"`
	Brokers  []int32           `json:"brokers,omitempty"`
	Assign   map[int32][]int32 `json:"assign,omitempty"`
	Preview  bool              `json:"preview,omitempty"`
}

// PartitionMove is a partition whose replicas change: From now, To after.
type PartitionMove struct {
	Partition int32   `json:"partition"`
	From      []int32 `json:"from"`
	To        []int32 `json:"to"`
}

// Reassignment is a partition still moving: its replicas, those being added
// and removed, and the added ones already in sync (it ends once all are).
type Reassignment struct {
	Partition int32   `json:"partition"`
	Replicas  []int32 `json:"replicas"`
	Adding    []int32 `json:"adding"`
	Removing  []int32 `json:"removing"`
	Synced    []int32 `json:"synced"`
}

// planReplicas places each partition's rf replicas on brokers: the replicas it
// has there stay, in order (its leader keeps leading), the others go to the
// brokers that hold the fewest of the topic's replicas so far.
func planReplicas(current map[int32][]int32, rf int, brokers []int32) (map[int32][]int32, error) {
	bs := slices.Clone(brokers)
	slices.Sort(bs)
	bs = slices.Compact(bs)
	if rf < 1 {
		return nil, errors.New("a partition needs at least 1 replica")
	}
	if rf > len(bs) {
		return nil, fmt.Errorf("%d replicas need %d brokers, %d chosen", rf, rf, len(bs))
	}
	load := make(map[int32]int, len(bs))
	ps := slices.Sorted(maps.Keys(current))
	out := make(map[int32][]int32, len(ps))
	for _, p := range ps {
		keep := []int32{}
		for _, r := range current[p] {
			if len(keep) < rf && slices.Contains(bs, r) && !slices.Contains(keep, r) {
				keep = append(keep, r)
				load[r]++
			}
		}
		out[p] = keep
	}
	for _, p := range ps {
		for len(out[p]) < rf {
			best, found := int32(0), false
			for _, b := range bs {
				if slices.Contains(out[p], b) {
					continue
				}
				if !found || load[b] < load[best] {
					best, found = b, true
				}
			}
			out[p] = append(out[p], best)
			load[best]++
		}
	}
	return out, nil
}

// checkBrokers refuses a broker the cluster doesn't have, or one named twice.
func checkBrokers(want, live []int32) error {
	seen := map[int32]bool{}
	for _, id := range want {
		if !slices.Contains(live, id) {
			return fmt.Errorf("there's no broker %d", id)
		}
		if seen[id] {
			return fmt.Errorf("broker %d is named twice", id)
		}
		seen[id] = true
	}
	return nil
}

// Reassign changes the replication factor of a topic or moves its partitions
// to the brokers chosen; the brokers copy the data in the background
// (Reassignments follows it, CancelReassign stops it). It returns the moves.
func (k *KafkaConn) Reassign(ctx context.Context, q ReassignReq) ([]PartitionMove, error) {
	t, err := k.topic(ctx, q.Topic)
	if err != nil {
		return nil, err
	}
	bm, err := k.adm.BrokerMetadata(ctx)
	if err != nil {
		return nil, err
	}
	live := bm.Brokers.NodeIDs()
	current := map[int32][]int32{}
	for p, pd := range t.Partitions {
		current[p] = pd.Replicas
	}
	target := q.Assign
	if len(target) > 0 {
		for p, rs := range target {
			if _, ok := current[p]; !ok {
				return nil, fmt.Errorf("%s has no partition %d", q.Topic, p)
			}
			if len(rs) == 0 {
				return nil, fmt.Errorf("partition %d: choose at least one broker", p)
			}
			if err := checkBrokers(rs, live); err != nil {
				return nil, fmt.Errorf("partition %d: %w", p, err)
			}
		}
	} else {
		brokers := q.Brokers
		if len(brokers) == 0 {
			brokers = live
		}
		if err := checkBrokers(brokers, live); err != nil {
			return nil, err
		}
		rf := q.Replicas
		if rf <= 0 {
			rf = t.Partitions.NumReplicas()
		}
		if target, err = planReplicas(current, rf, brokers); err != nil {
			return nil, err
		}
	}
	moves := []PartitionMove{}
	for _, p := range slices.Sorted(maps.Keys(target)) {
		if !slices.Equal(current[p], target[p]) {
			moves = append(moves, PartitionMove{Partition: p, From: ids(current[p]), To: target[p]})
		}
	}
	if q.Preview || len(moves) == 0 {
		return moves, nil
	}
	var req kadm.AlterPartitionAssignmentsReq
	for _, m := range moves {
		req.Assign(q.Topic, m.Partition, m.To)
	}
	rs, err := k.adm.AlterPartitionAssignments(ctx, req)
	if err != nil {
		return nil, err
	}
	for _, r := range rs.Sorted() {
		if r.Err != nil {
			return nil, fmt.Errorf("partition %d: %w", r.Partition, withMessage(r.Err, r.ErrMessage))
		}
	}
	return moves, nil
}

// Reassignments is the topic's partitions still moving (none: done).
func (k *KafkaConn) Reassignments(ctx context.Context, topic string) ([]Reassignment, error) {
	t, err := k.topic(ctx, topic)
	if err != nil {
		return nil, err
	}
	s := make(kadm.TopicsSet)
	for p := range t.Partitions {
		s.Add(topic, p)
	}
	rs, err := k.adm.ListPartitionReassignments(ctx, s)
	if err != nil {
		return nil, err
	}
	out := []Reassignment{}
	for _, r := range rs.Sorted() {
		x := Reassignment{Partition: r.Partition, Replicas: ids(r.Replicas), Adding: ids(r.AddingReplicas), Removing: ids(r.RemovingReplicas), Synced: []int32{}}
		isr := t.Partitions[r.Partition].ISR
		for _, a := range r.AddingReplicas {
			if slices.Contains(isr, a) {
				x.Synced = append(x.Synced, a)
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// CancelReassign stops the moves of the partitions given (none: every one
// still moving); they keep the replicas they had.
func (k *KafkaConn) CancelReassign(ctx context.Context, topic string, partitions []int32) error {
	if len(partitions) == 0 {
		rs, err := k.Reassignments(ctx, topic)
		if err != nil {
			return err
		}
		for _, r := range rs {
			partitions = append(partitions, r.Partition)
		}
		if len(partitions) == 0 {
			return nil
		}
	}
	var req kadm.AlterPartitionAssignmentsReq
	for _, p := range partitions {
		req.CancelAssign(topic, p)
	}
	rs, err := k.adm.AlterPartitionAssignments(ctx, req)
	if err != nil {
		return err
	}
	for _, r := range rs.Sorted() {
		if r.Err != nil && !errors.Is(r.Err, kerr.NoReassignmentInProgress) { // done in the meantime
			return fmt.Errorf("partition %d: %w", r.Partition, withMessage(r.Err, r.ErrMessage))
		}
	}
	return nil
}

// Election is a partition's preferred leader election. Result: elected,
// not-needed (its preferred replica leads already) or failed (Err says why).
type Election struct {
	Partition int32  `json:"partition"`
	Result    string `json:"result"`
	Err       string `json:"error,omitempty"`
}

// ElectLeaders makes each partition's preferred replica (its first) lead it again.
func (k *KafkaConn) ElectLeaders(ctx context.Context, topic string) ([]Election, error) {
	t, err := k.topic(ctx, topic)
	if err != nil {
		return nil, err
	}
	s := make(kadm.TopicsSet)
	for p := range t.Partitions {
		s.Add(topic, p)
	}
	rs, err := k.adm.ElectLeaders(ctx, kadm.ElectPreferredReplica, s)
	if err != nil {
		return nil, err
	}
	out := []Election{}
	for _, r := range rs[topic] {
		e := Election{Partition: r.Partition, Result: "elected"}
		switch {
		case errors.Is(r.Err, kerr.ElectionNotNeeded):
			e.Result = "not-needed"
		case r.Err != nil:
			e.Result, e.Err = "failed", withMessage(r.Err, r.ErrMessage).Error()
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Partition < out[j].Partition })
	return out, nil
}

// ---------- clone and recreate ----------

// topicTemplate is what makes the topic again: its partitions, replication
// factor and the configs set on it.
func (k *KafkaConn) topicTemplate(ctx context.Context, name string) (CreateTopicReq, error) {
	t, err := k.topic(ctx, name)
	if err != nil {
		return CreateTopicReq{}, err
	}
	q := CreateTopicReq{Name: name, Partitions: int32(len(t.Partitions)), Replicas: int16(t.Partitions.NumReplicas()), Configs: map[string]string{}}
	rcs, err := k.adm.DescribeTopicConfigs(ctx, name)
	if err != nil {
		return q, err
	}
	if len(rcs) == 0 {
		return q, fmt.Errorf("%s: the brokers gave no configs", name)
	}
	if rcs[0].Err != nil {
		return q, withMessage(rcs[0].Err, rcs[0].ErrMessage)
	}
	for _, c := range rcs[0].Configs {
		if c.Source == 1 && c.Value != nil { // DYNAMIC_TOPIC_CONFIG: set on the topic
			q.Configs[c.Key] = *c.Value
		}
	}
	return q, nil
}

// CloneTopic makes topic to like from: the same partitions, replication
// factor and configs, none of its messages.
func (k *KafkaConn) CloneTopic(ctx context.Context, from, to string) error {
	to = strings.TrimSpace(to)
	if to == "" {
		return errors.New("name the new topic")
	}
	if to == from {
		return errors.New("give the copy another name")
	}
	q, err := k.topicTemplate(ctx, from)
	if err != nil {
		return err
	}
	q.Name = to
	return k.CreateTopic(ctx, q)
}

// RecreateTopic deletes a topic and makes it again as it was, empty. Kafka
// deletes in the background, so creating it is tried again for up to 20 s.
func (k *KafkaConn) RecreateTopic(ctx context.Context, name string) error {
	q, err := k.topicTemplate(ctx, name)
	if err != nil {
		return err
	}
	if err := k.DeleteTopic(ctx, name); err != nil {
		return err
	}
	deadline := time.Now().Add(adminTimeout)
	for {
		err := k.CreateTopic(ctx, q)
		if err == nil {
			return nil
		}
		if !errors.Is(err, kerr.TopicAlreadyExists) || time.Now().After(deadline) {
			return fmt.Errorf("deleted %s but couldn't make it again (%d partitions, %d replicas, configs %v): %w", name, q.Partitions, q.Replicas, q.Configs, err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("deleted %s but couldn't make it again: %w", name, ctx.Err())
		case <-time.After(500 * time.Millisecond):
		}
	}
}
