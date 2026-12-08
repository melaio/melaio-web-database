package brokerc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl"
	"github.com/twmb/franz-go/pkg/sasl/aws"
	"github.com/twmb/franz-go/pkg/sasl/oauth"
	"github.com/twmb/franz-go/pkg/sasl/plain"
	"github.com/twmb/franz-go/pkg/sasl/scram"
)

// KafkaConn is a connection to a Kafka cluster (or Redpanda, or anything
// that speaks its protocol): one client for browsing, the admin calls and
// publishing; reads and tails get clients of their own.
type KafkaConn struct {
	opts []kgo.Opt
	cl   *kgo.Client
	adm  *kadm.Client
	spec Spec // its registry, masking rules and .proto files (serde.go, mask.go)
}

func kafkaOpts(s Spec) ([]kgo.Opt, error) {
	q, err := s.params()
	if err != nil {
		return nil, err
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(s.hosts()...),
		kgo.ClientID("melaio"),
		kgo.DialTimeout(15 * time.Second),
		kgo.RecordPartitioner(pickPartitioner{kgo.StickyKeyPartitioner(nil)}),
		kgo.DisableIdempotentWrite(), // needs no IDEMPOTENT_WRITE permission; one message at a time anyway
	}
	if tc := tlsConfig(q, ""); tc != nil { // without servername, each broker's certificate is checked for its own name
		opts = append(opts, kgo.DialTLSConfig(tc))
	}
	mech, err := kafkaSASL(s, q)
	if err != nil {
		return nil, err
	}
	if mech != nil {
		opts = append(opts, kgo.SASL(mech))
	}
	return opts, nil
}

// kafkaSASL is the SASL mechanism the parameters ask for (nil: none).
// oauthbearer sends the password as a static token; aws_msk_iam signs each
// login with the user as the access key and the password as the secret key
// (aws.session: a session token), in the region the broker's host names.
func kafkaSASL(s Spec, q url.Values) (sasl.Mechanism, error) {
	auth := strings.ToLower(strings.TrimSpace(q.Get("sasl")))
	if auth == "" && s.User != "" {
		auth = "plain"
	}
	switch auth {
	case "", "none":
		return nil, nil
	case "plain":
		return plain.Auth{User: s.User, Pass: s.Password}.AsMechanism(), nil
	case "scram-sha-256":
		return scram.Auth{User: s.User, Pass: s.Password}.AsSha256Mechanism(), nil
	case "scram-sha-512":
		return scram.Auth{User: s.User, Pass: s.Password}.AsSha512Mechanism(), nil
	case "oauthbearer":
		if s.Password == "" {
			return nil, errors.New("sasl=oauthbearer needs the token in the password")
		}
		return oauth.Auth{Token: s.Password}.AsMechanism(), nil
	case "aws_msk_iam":
		if s.User == "" || s.Password == "" {
			return nil, errors.New("sasl=aws_msk_iam needs the access key as the user and the secret key as the password")
		}
		return aws.Auth{AccessKey: s.User, SecretKey: s.Password, SessionToken: q.Get("aws.session"), UserAgent: "melaio"}.AsManagedStreamingIAMMechanism(), nil
	}
	return nil, fmt.Errorf("unknown sasl=%s — plain, scram-sha-256, scram-sha-512, oauthbearer or aws_msk_iam", auth)
}

// OpenKafka connects to the cluster and checks a broker answers.
func OpenKafka(ctx context.Context, s Spec) (*KafkaConn, error) {
	opts, err := kafkaOpts(s)
	if err != nil {
		return nil, err
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := cl.Ping(pctx); err != nil {
		cl.Close()
		if pctx.Err() != nil && ctx.Err() == nil {
			return nil, fmt.Errorf("no broker of %s answered in 20 s", strings.Join(s.hosts(), ", "))
		}
		return nil, err
	}
	return &KafkaConn{opts: opts, cl: cl, adm: kadm.NewClient(cl), spec: s}, nil
}

func (k *KafkaConn) Close() { k.cl.Close() }

// Info is the cluster and its brokers.
func (k *KafkaConn) Info(ctx context.Context) (Info, error) {
	m, err := k.adm.BrokerMetadata(ctx)
	if err != nil {
		return Info{}, err
	}
	info := Info{Driver: Kafka, Cluster: m.Cluster, Nodes: []Node{}}
	for _, b := range m.Brokers {
		n := Node{ID: strconv.Itoa(int(b.NodeID)), Host: b.Host, Port: int(b.Port), Controller: b.NodeID == m.Controller}
		if b.Rack != nil {
			n.Rack = *b.Rack
		}
		info.Nodes = append(info.Nodes, n)
	}
	return info, nil
}

// withMessage adds the broker's own words to an error (when it said more).
func withMessage(err error, msg string) error {
	if err != nil && msg != "" && !strings.Contains(err.Error(), msg) {
		return fmt.Errorf("%w: %s", err, msg)
	}
	return err
}

// ---------- topics ----------

// Topic is a topic in the list. Messages is about how many it holds: the sum
// of its partitions' end − start (compaction and transactions leave gaps).
type Topic struct {
	Name       string `json:"name"`
	Partitions int    `json:"partitions"`
	Replicas   int    `json:"replicas"`
	Internal   bool   `json:"internal,omitempty"`
	Messages   int64  `json:"messages"`
	// Size is the bytes its replicas take on the brokers' disks (-1: no broker
	// said); UnderReplicated, how many of its partitions have fewer in-sync
	// replicas than replicas (US-P111.5.1/AC3).
	Size            int64  `json:"size"`
	UnderReplicated int    `json:"underReplicated,omitempty"`
	Err             string `json:"error,omitempty"`
}

// Partition is one of a topic's partitions: its brokers and offsets (-1: unknown).
type Partition struct {
	ID       int32   `json:"id"`
	Leader   int32   `json:"leader"`
	Replicas []int32 `json:"replicas"`
	ISR      []int32 `json:"isr"`
	Offline  []int32 `json:"offline,omitempty"`
	Start    int64   `json:"start"`
	End      int64   `json:"end"`
	Err      string  `json:"error,omitempty"`
}

// TopicConfig is a topic's config. Set: set on the topic (not the broker's
// default); Source: where its value comes from (sourceName); Default: the value
// it goes back to once deleted from the topic.
type TopicConfig struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Set       bool   `json:"set,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
	Source    string `json:"source,omitempty"`
	Default   string `json:"default,omitempty"`
}

// TopicInfo: SizeByBroker, the bytes the topic takes on each broker.
type TopicInfo struct {
	Topic        Topic           `json:"topic"`
	Partitions   []Partition     `json:"partitions"`
	Configs      []TopicConfig   `json:"configs"`
	SizeByBroker map[int32]int64 `json:"sizeByBroker,omitempty"`
}

// count is how many messages a partition holds (0 when its offsets are unknown).
func count(starts, ends kadm.ListedOffsets, topic string, p int32) int64 {
	s, ok1 := starts.Lookup(topic, p)
	e, ok2 := ends.Lookup(topic, p)
	if !ok1 || !ok2 || s.Err != nil || e.Err != nil || e.Offset < s.Offset {
		return 0
	}
	return e.Offset - s.Offset
}

// Topics lists every topic, internal ones too.
func (k *KafkaConn) Topics(ctx context.Context) ([]Topic, error) {
	td, err := k.adm.ListTopicsWithInternal(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Topic, 0, len(td))
	if len(td) == 0 {
		return out, nil
	}
	names := td.Names()
	starts, _ := k.adm.ListStartOffsets(ctx, names...) // a topic whose offsets can't be listed shows no count
	ends, _ := k.adm.ListEndOffsets(ctx, names...)
	sizes, sized := k.topicSizes(ctx, nil)
	for _, t := range td.Sorted() {
		x := Topic{Name: t.Topic, Partitions: len(t.Partitions), Replicas: t.Partitions.NumReplicas(), Internal: t.IsInternal, Size: -1}
		if t.Err != nil {
			x.Err = t.Err.Error()
		}
		if sized {
			x.Size = sumSizes(sizes[t.Topic])
		}
		for p, pd := range t.Partitions {
			x.Messages += count(starts, ends, t.Topic, p)
			if len(pd.ISR) < len(pd.Replicas) {
				x.UnderReplicated++
			}
		}
		out = append(out, x)
	}
	return out, nil
}

func (k *KafkaConn) topic(ctx context.Context, name string) (kadm.TopicDetail, error) {
	td, err := k.adm.ListTopics(ctx, name)
	if err != nil {
		return kadm.TopicDetail{}, err
	}
	t, ok := td[name]
	if !ok {
		return t, fmt.Errorf("there's no topic %q", name)
	}
	if t.Err != nil {
		return t, fmt.Errorf("%s: %w", name, t.Err)
	}
	return t, nil
}

// Topic is a topic's partitions and configs.
func (k *KafkaConn) Topic(ctx context.Context, name string) (TopicInfo, error) {
	t, err := k.topic(ctx, name)
	if err != nil {
		return TopicInfo{}, err
	}
	starts, _ := k.adm.ListStartOffsets(ctx, name)
	ends, _ := k.adm.ListEndOffsets(ctx, name)
	info := TopicInfo{
		Topic:      Topic{Name: name, Partitions: len(t.Partitions), Replicas: t.Partitions.NumReplicas(), Internal: t.IsInternal, Size: -1},
		Partitions: []Partition{},
		Configs:    []TopicConfig{},
	}
	if sizes, sized := k.topicSizes(ctx, kadm.TopicDetails{name: t}.TopicsSet()); sized {
		info.Topic.Size = sumSizes(sizes[name])
		info.SizeByBroker = sizes[name]
	}
	for _, p := range t.Partitions.Sorted() {
		x := Partition{ID: p.Partition, Leader: p.Leader, Replicas: p.Replicas, ISR: p.ISR, Offline: p.OfflineReplicas, Start: -1, End: -1}
		if p.Err != nil {
			x.Err = p.Err.Error()
		}
		if len(p.ISR) < len(p.Replicas) {
			info.Topic.UnderReplicated++
		}
		if s, ok := starts.Lookup(name, p.Partition); ok && s.Err == nil {
			x.Start = s.Offset
		}
		if e, ok := ends.Lookup(name, p.Partition); ok && e.Err == nil {
			x.End = e.Offset
		}
		if x.Start >= 0 && x.End >= x.Start {
			info.Topic.Messages += x.End - x.Start
		}
		info.Partitions = append(info.Partitions, x)
	}
	rcs, err := k.adm.DescribeTopicConfigs(ctx, name)
	if err == nil && len(rcs) > 0 && rcs[0].Err == nil {
		for _, c := range rcs[0].Configs {
			// Source 1 is DYNAMIC_TOPIC_CONFIG: set on the topic itself.
			info.Configs = append(info.Configs, TopicConfig{
				Name: c.Key, Value: c.MaybeValue(), Set: c.Source == 1, Sensitive: c.Sensitive,
				Source: sourceName(int8(c.Source)), Default: fallback(c),
			})
		}
		sort.Slice(info.Configs, func(i, j int) bool { return info.Configs[i].Name < info.Configs[j].Name })
	}
	return info, nil
}

// CreateTopicReq: Partitions and Replicas 0 take the cluster's defaults.
type CreateTopicReq struct {
	Name       string            `json:"name"`
	Partitions int32             `json:"partitions"`
	Replicas   int16             `json:"replicas"`
	Configs    map[string]string `json:"configs,omitempty"`
}

func (k *KafkaConn) CreateTopic(ctx context.Context, q CreateTopicReq) error {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return errors.New("name the topic")
	}
	p, r := q.Partitions, q.Replicas
	if p <= 0 {
		p = -1
	}
	if r <= 0 {
		r = -1
	}
	var cfg map[string]*string
	for key, v := range q.Configs {
		if cfg == nil {
			cfg = map[string]*string{}
		}
		cfg[key] = kadm.StringPtr(v)
	}
	res, err := k.adm.CreateTopic(ctx, p, r, cfg, name)
	return withMessage(err, res.ErrMessage)
}

func (k *KafkaConn) DeleteTopic(ctx context.Context, name string) error {
	_, err := k.adm.DeleteTopic(ctx, name)
	return err
}

// AddPartitions gives a topic add more partitions (Kafka never takes any away).
func (k *KafkaConn) AddPartitions(ctx context.Context, name string, add int) error {
	if add <= 0 {
		return errors.New("add at least one partition")
	}
	rs, err := k.adm.CreatePartitions(ctx, add, name)
	if err != nil {
		return err
	}
	return rs.Error()
}

// SetConfig sets one of a topic's configs (value nil: back to the default).
func (k *KafkaConn) SetConfig(ctx context.Context, topic, key string, value *string) error {
	op := kadm.SetConfig
	if value == nil {
		op = kadm.DeleteConfig
	}
	rs, err := k.adm.AlterTopicConfigs(ctx, []kadm.AlterConfig{{Op: op, Name: key, Value: value}}, topic)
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

// Purge deletes every message the topic holds now (DeleteRecords up to each partition's end).
func (k *KafkaConn) Purge(ctx context.Context, topic string) error {
	ends, err := k.adm.ListEndOffsets(ctx, topic)
	if err != nil {
		return err
	}
	if err := ends.Error(); err != nil {
		return err
	}
	rs, err := k.adm.DeleteRecords(ctx, ends.Offsets())
	if err != nil {
		return err
	}
	return rs.Error()
}

// ---------- consumer groups ----------

// Group is a consumer group in the list; Lag: the messages its members are behind, summed.
type Group struct {
	Name     string   `json:"name"`
	State    string   `json:"state"`
	Type     string   `json:"type,omitempty"`     // consumer, connect…
	Protocol string   `json:"protocol,omitempty"` // the assignor (range, cooperative-sticky…)
	Members  int      `json:"members"`
	Lag      int64    `json:"lag"`
	Topics   []string `json:"topics"`
	Err      string   `json:"error,omitempty"`
}

// Member is a consumer in a group and the partitions it was given.
type Member struct {
	ID       string       `json:"id"`
	Instance string       `json:"instance,omitempty"`
	Client   string       `json:"client"`
	Host     string       `json:"host"`
	Assigned []Assignment `json:"assigned"`
	Lag      int64        `json:"lag"`
}

type Assignment struct {
	Topic      string  `json:"topic"`
	Partitions []int32 `json:"partitions"`
}

// GroupOffset is where a group is in a partition. Committed -1: nothing
// committed yet; Lag -1: unknown.
type GroupOffset struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Committed int64  `json:"committed"`
	End       int64  `json:"end"`
	Lag       int64  `json:"lag"`
	Member    string `json:"member,omitempty"` // the client consuming it
	Err       string `json:"error,omitempty"`
}

type GroupInfo struct {
	Group       Group         `json:"group"`
	Coordinator string        `json:"coordinator,omitempty"`
	Members     []Member      `json:"members"`
	Offsets     []GroupOffset `json:"offsets"`
}

func groupOf(l kadm.DescribedGroupLag) Group {
	g := Group{Name: l.Group, State: l.State, Type: l.ProtocolType, Protocol: l.Protocol, Members: len(l.Members), Topics: []string{}}
	if err := l.Error(); err != nil {
		g.Err = err.Error()
	}
	for t, ps := range l.Lag {
		g.Topics = append(g.Topics, t)
		for _, ml := range ps {
			if ml.Lag > 0 {
				g.Lag += ml.Lag
			}
		}
	}
	sort.Strings(g.Topics)
	return g
}

// groupTimeout bounds the group calls. They go to every broker (ListGroups)
// or to each group's coordinator, at the addresses the brokers advertise: when
// one of those can't be reached from here, franz-go retries until the request
// ends, and a proxy in front answers a bare 502.
const groupTimeout = 20 * time.Second

// groupErr says why a group call ran out of time (pctx is ctx with groupTimeout).
func groupErr(ctx, pctx context.Context, err error) error {
	if err != nil && pctx.Err() != nil && ctx.Err() == nil {
		return fmt.Errorf("the brokers didn't answer about consumer groups in %s — topics come from the seed broker, groups from every broker and each group's coordinator: check the brokers' advertised.listeners are reachable from this server", groupTimeout)
	}
	return err
}

// Groups lists the consumer groups with their lag.
func (k *KafkaConn) Groups(ctx context.Context) ([]Group, error) {
	pctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	lags, err := k.allLags(pctx)
	if err != nil {
		return nil, groupErr(ctx, pctx, err)
	}
	out := []Group{}
	for _, l := range lags {
		out = append(out, groupOf(l))
	}
	return out, nil
}

// allLags is every group with its lag, sorted by name.
func (k *KafkaConn) allLags(ctx context.Context) ([]kadm.DescribedGroupLag, error) {
	lg, err := k.adm.ListGroups(ctx)
	if err != nil || len(lg) == 0 {
		return nil, err
	}
	names := make([]string, 0, len(lg))
	for n := range lg {
		names = append(names, n)
	}
	lags, err := k.adm.Lag(ctx, names...)
	if err != nil {
		return nil, err
	}
	return lags.Sorted(), nil
}

// Group is a group's members and where it is in each partition.
func (k *KafkaConn) Group(ctx context.Context, name string) (GroupInfo, error) {
	pctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	lags, err := k.adm.Lag(pctx, name)
	if err != nil {
		return GroupInfo{}, groupErr(ctx, pctx, err)
	}
	l, ok := lags[name]
	if !ok {
		return GroupInfo{}, fmt.Errorf("there's no group %q", name)
	}
	info := GroupInfo{Group: groupOf(l), Members: []Member{}, Offsets: groupOffsets(l, "")}
	if l.Coordinator.Host != "" {
		info.Coordinator = net.JoinHostPort(l.Coordinator.Host, strconv.Itoa(int(l.Coordinator.Port)))
	}
	behind := map[string]int64{} // member id → its lag on the partitions it was given
	for _, ps := range l.Lag {
		for _, ml := range ps {
			if ml.Member != nil && ml.Lag > 0 {
				behind[ml.Member.MemberID] += ml.Lag
			}
		}
	}
	for _, m := range l.Members {
		x := Member{ID: m.MemberID, Client: m.ClientID, Host: m.ClientHost, Assigned: []Assignment{}, Lag: behind[m.MemberID]}
		if m.InstanceID != nil {
			x.Instance = *m.InstanceID
		}
		if a, ok := m.Assigned.AsConsumer(); ok {
			for _, t := range a.Topics {
				x.Assigned = append(x.Assigned, Assignment{Topic: t.Topic, Partitions: t.Partitions})
			}
		}
		info.Members = append(info.Members, x)
	}
	return info, nil
}

// groupOffsets is where the group is on each partition of topic ("": every
// topic), sorted by topic and partition.
func groupOffsets(l kadm.DescribedGroupLag, topic string) []GroupOffset {
	out := []GroupOffset{}
	for t, ps := range l.Lag {
		if topic != "" && t != topic {
			continue
		}
		for _, ml := range ps {
			o := GroupOffset{Topic: ml.Topic, Partition: ml.Partition, Committed: ml.Commit.At, End: ml.End.Offset, Lag: ml.Lag}
			if ml.Member != nil {
				o.Member = ml.Member.ClientID
			}
			if ml.Err != nil {
				o.Err = ml.Err.Error()
			}
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Topic != b.Topic {
			return a.Topic < b.Topic
		}
		return a.Partition < b.Partition
	})
	return out
}

func (k *KafkaConn) DeleteGroup(ctx context.Context, name string) error {
	pctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	r, err := k.adm.DeleteGroup(pctx, name)
	return groupErr(ctx, pctx, withMessage(err, r.ErrMessage))
}

// ResetReq moves a group's committed offsets on a topic ("": every topic it
// has offsets on) to the start, the end, the first message at or after Time,
// or Offset.
type ResetReq struct {
	Group  string `json:"group"`
	Topic  string `json:"topic,omitempty"`
	To     string `json:"to"`             // start | end | time | offset
	Time   int64  `json:"time,omitempty"` // unix ms
	Offset int64  `json:"offset,omitempty"`
}

// ResetOffsets commits new offsets for a group no consumer is in (Kafka refuses otherwise).
func (k *KafkaConn) ResetOffsets(ctx context.Context, q ResetReq) error {
	pctx, cancel := context.WithTimeout(ctx, groupTimeout)
	lags, err := k.adm.Lag(pctx, q.Group)
	cancel()
	if err != nil {
		return groupErr(ctx, pctx, err)
	}
	l, ok := lags[q.Group]
	if !ok {
		return fmt.Errorf("there's no group %q", q.Group)
	}
	if l.DescribeErr != nil {
		return l.DescribeErr
	}
	if len(l.Members) > 0 {
		return stopFirst(q.Group, len(l.Members))
	}
	topics := []string{q.Topic}
	if q.Topic == "" {
		topics = topics[:0]
		for t := range l.Lag {
			topics = append(topics, t)
		}
		sort.Strings(topics)
	}
	if len(topics) == 0 {
		return errors.New("the group has no offsets on any topic yet — choose the topic")
	}
	ends, err := k.adm.ListEndOffsets(ctx, topics...)
	if err != nil {
		return err
	}
	if err := ends.Error(); err != nil {
		return err
	}
	to := ends
	switch q.To {
	case "end", "offset":
	case "start":
		if to, err = k.adm.ListStartOffsets(ctx, topics...); err != nil {
			return err
		}
	case "time":
		if to, err = k.adm.ListOffsetsAfterMilli(ctx, q.Time, topics...); err != nil {
			return err
		}
	default:
		return fmt.Errorf("reset to %q? start, end, time or offset", q.To)
	}
	if err := to.Error(); err != nil {
		return err
	}
	offs := make(kadm.Offsets)
	to.Each(func(o kadm.ListedOffset) {
		at := o.Offset
		switch {
		case q.To == "offset":
			at = q.Offset
		case at < 0: // no message at or after that time: the end
			if e, ok := ends.Lookup(o.Topic, o.Partition); ok {
				at = e.Offset
			}
		}
		offs.AddOffset(o.Topic, o.Partition, at, -1)
	})
	res, err := k.adm.CommitOffsets(ctx, q.Group, offs)
	if err != nil {
		return err
	}
	return res.Error()
}

// stopFirst is why Kafka won't move the offsets of a group consumers are in.
func stopFirst(group string, members int) error {
	return fmt.Errorf("%s has %d consumers running — stop them first: Kafka only moves an empty group's offsets", group, members)
}

// ---------- one partition at a time (US-P111.4.1) ----------

// OffsetEdit moves a group's committed offset on one partition: to the
// start, the end, the first message at or after Time (unix ms), or Offset.
type OffsetEdit struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	To        string `json:"to"`
	Time      int64  `json:"time,omitempty"`
	Offset    int64  `json:"offset,omitempty"`
}

// EditOffsetsReq is the partitions to move; Preview: only work out where
// they'd go, commit nothing.
type EditOffsetsReq struct {
	Group   string       `json:"group"`
	Edits   []OffsetEdit `json:"edits"`
	Preview bool         `json:"preview,omitempty"`
}

// OffsetPlan is a partition's committed offset before an edit (Old, -1:
// nothing committed) and after it (New), and the lag it leaves (End - New).
type OffsetPlan struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	Old       int64  `json:"old"`
	New       int64  `json:"new"`
	End       int64  `json:"end"`
	Lag       int64  `json:"lag"`
}

// EditOffsets works out each partition's new offset and, unless Preview,
// commits them. Kafka only moves an empty group's offsets: with consumers in
// it the commit is refused (a preview still answers).
func (k *KafkaConn) EditOffsets(ctx context.Context, q EditOffsetsReq) ([]OffsetPlan, error) {
	if len(q.Edits) == 0 {
		return nil, errors.New("choose the partitions to move")
	}
	pctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	plan, err := k.planOffsets(pctx, q)
	if err != nil {
		return nil, groupErr(ctx, pctx, err)
	}
	return plan, nil
}

func (k *KafkaConn) planOffsets(ctx context.Context, q EditOffsetsReq) ([]OffsetPlan, error) {
	lags, err := k.adm.Lag(ctx, q.Group)
	if err != nil {
		return nil, err
	}
	l := lags[q.Group] // a group that doesn't exist yet has none: the commit makes it
	if l.DescribeErr != nil && !errors.Is(l.DescribeErr, kerr.GroupIDNotFound) {
		return nil, l.DescribeErr
	}
	if !q.Preview && len(l.Members) > 0 {
		return nil, stopFirst(q.Group, len(l.Members))
	}
	var topics []string
	for _, e := range q.Edits {
		if !slices.Contains(topics, e.Topic) {
			topics = append(topics, e.Topic)
		}
	}
	starts, err := k.adm.ListStartOffsets(ctx, topics...)
	if err != nil {
		return nil, err
	}
	ends, err := k.adm.ListEndOffsets(ctx, topics...)
	if err != nil {
		return nil, err
	}
	plan := make([]OffsetPlan, 0, len(q.Edits))
	offs := make(kadm.Offsets)
	for _, e := range q.Edits {
		if _, twice := offs.Lookup(e.Topic, e.Partition); twice {
			return nil, fmt.Errorf("%s/%d is in the list twice", e.Topic, e.Partition)
		}
		st, ok1 := starts.Lookup(e.Topic, e.Partition)
		end, ok2 := ends.Lookup(e.Topic, e.Partition)
		if !ok1 || !ok2 {
			return nil, fmt.Errorf("%s has no partition %d", e.Topic, e.Partition)
		}
		if st.Err != nil {
			return nil, st.Err
		}
		if end.Err != nil {
			return nil, end.Err
		}
		at := end.Offset
		switch e.To {
		case "end":
		case "start":
			at = st.Offset
		case "time":
			after, err := k.adm.ListOffsetsAfterMilli(ctx, e.Time, e.Topic)
			if err != nil {
				return nil, err
			}
			o, ok := after.Lookup(e.Topic, e.Partition)
			if ok && o.Err != nil {
				return nil, o.Err
			}
			if ok && o.Offset >= 0 { // none at or after that time: the end
				at = o.Offset
			}
		case "offset":
			if e.Offset < st.Offset || e.Offset > end.Offset {
				return nil, fmt.Errorf("%s/%d holds offsets %d to %d — %d is outside them", e.Topic, e.Partition, st.Offset, end.Offset, e.Offset)
			}
			at = e.Offset
		default:
			return nil, fmt.Errorf("move %s/%d to %q? start, end, time or offset", e.Topic, e.Partition, e.To)
		}
		old := int64(-1)
		if ml, ok := l.Lag.Lookup(e.Topic, e.Partition); ok {
			old = ml.Commit.At
		}
		offs.AddOffset(e.Topic, e.Partition, at, -1)
		plan = append(plan, OffsetPlan{Topic: e.Topic, Partition: e.Partition, Old: old, New: at, End: end.Offset, Lag: end.Offset - at})
	}
	sort.Slice(plan, func(i, j int) bool {
		if plan[i].Topic != plan[j].Topic {
			return plan[i].Topic < plan[j].Topic
		}
		return plan[i].Partition < plan[j].Partition
	})
	if q.Preview {
		return plan, nil
	}
	res, err := k.adm.CommitOffsets(ctx, q.Group, offs)
	if err != nil {
		return nil, err
	}
	if err := res.Error(); err != nil {
		return nil, err
	}
	return plan, nil
}

// DeleteOffsetsReq deletes a group's committed offsets on a topic, or on one
// of its partitions (Partition -1: every one).
type DeleteOffsetsReq struct {
	Group     string `json:"group"`
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
}

// DeleteOffsets makes the group forget where it was there.
func (k *KafkaConn) DeleteOffsets(ctx context.Context, q DeleteOffsetsReq) error {
	pctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	return groupErr(ctx, pctx, k.deleteOffsets(pctx, q))
}

func (k *KafkaConn) deleteOffsets(ctx context.Context, q DeleteOffsetsReq) error {
	committed, err := k.adm.FetchOffsets(ctx, q.Group)
	if err != nil {
		return err
	}
	set := make(kadm.TopicsSet)
	for p, o := range committed[q.Topic] {
		if o.Err == nil && o.At >= 0 && (q.Partition < 0 || p == q.Partition) {
			set.Add(q.Topic, p)
		}
	}
	if len(set) == 0 {
		where := q.Topic
		if q.Partition >= 0 {
			where = fmt.Sprintf("%s/%d", q.Topic, q.Partition)
		}
		return fmt.Errorf("%s has no committed offset on %s", q.Group, where)
	}
	res, err := k.adm.DeleteOffsets(ctx, q.Group, set)
	if err == nil {
		err = res.Error()
	}
	if errors.Is(err, kerr.GroupSubscribedToTopic) {
		return fmt.Errorf("%s's consumers are reading %s — stop them first: Kafka only deletes the offsets of a topic no consumer of the group reads", q.Group, q.Topic)
	}
	return err
}

// TopicGroup is a group with offsets on a topic (or consumers given its
// partitions): its state and where it is on each partition (Lag: summed).
type TopicGroup struct {
	Name    string        `json:"name"`
	State   string        `json:"state"`
	Members int           `json:"members"`
	Lag     int64         `json:"lag"`
	Offsets []GroupOffset `json:"offsets"`
	Err     string        `json:"error,omitempty"`
}

// TopicGroups is a topic's Consumers tab: the groups reading it.
func (k *KafkaConn) TopicGroups(ctx context.Context, topic string) ([]TopicGroup, error) {
	pctx, cancel := context.WithTimeout(ctx, groupTimeout)
	defer cancel()
	lags, err := k.allLags(pctx)
	if err != nil {
		return nil, groupErr(ctx, pctx, err)
	}
	out := []TopicGroup{}
	for _, l := range lags {
		if _, ok := l.Lag[topic]; !ok {
			continue
		}
		g := groupOf(l)
		tg := TopicGroup{Name: g.Name, State: g.State, Members: g.Members, Err: g.Err, Offsets: groupOffsets(l, topic)}
		for _, o := range tg.Offsets {
			if o.Lag > 0 {
				tg.Lag += o.Lag
			}
		}
		out = append(out, tg)
	}
	return out, nil
}

// ---------- messages ----------

// PublishReq is a message to send. Partition -1: chosen by the key (or spread
// when there's none); Key "": no key. *Bin: that text is escaped (see Unescape).
// *Format: what the text is sent as ("": string; see SendFormats), with
// *Schema the registry schema avro, protobuf and json-schema need (US-P111.2.2 AC4).
type PublishReq struct {
	Topic       string      `json:"topic"`
	Partition   int32       `json:"partition"`
	Key         string      `json:"key,omitempty"`
	KeyBin      bool        `json:"keyBin,omitempty"`
	KeyFormat   string      `json:"keyFormat,omitempty"`
	KeySchema   *SchemaPick `json:"keySchema,omitempty"`
	Value       string      `json:"value"`
	ValueBin    bool        `json:"valueBin,omitempty"`
	ValueFormat string      `json:"valueFormat,omitempty"`
	ValueSchema *SchemaPick `json:"valueSchema,omitempty"`
	Headers     []Header    `json:"headers,omitempty"`
}

// Publish sends one message and says where it landed, read back the way Read
// reads it. A key or value that doesn't fit its format or schema is an
// error, and nothing is sent.
func (k *KafkaConn) Publish(ctx context.Context, q PublishReq) (Message, error) {
	t, err := k.topic(ctx, q.Topic)
	if err != nil {
		return Message{}, err
	}
	if n := int32(len(t.Partitions)); q.Partition >= n {
		return Message{}, fmt.Errorf("%s has partitions 0–%d", q.Topic, n-1)
	}
	val, err := encode(ctx, k.spec, "the value", q.Value, q.ValueBin, q.ValueFormat, q.ValueSchema)
	if err != nil {
		return Message{}, err
	}
	r := &kgo.Record{Topic: q.Topic, Partition: -1, Value: val}
	if q.Partition >= 0 {
		r.Partition = q.Partition
	}
	if q.Key != "" {
		if r.Key, err = encode(ctx, k.spec, "the key", q.Key, q.KeyBin, q.KeyFormat, q.KeySchema); err != nil {
			return Message{}, err
		}
	}
	for _, h := range q.Headers {
		if h.Key != "" {
			r.Headers = append(r.Headers, kgo.RecordHeader{Key: h.Key, Value: bytesOf(h.Value, h.Bin)})
		}
	}
	c, err := newCodec(k.spec, Serde{})
	if err != nil {
		return Message{}, err
	}
	defer c.close()
	pctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := k.cl.ProduceSync(pctx, r).FirstErr(); err != nil {
		return Message{}, err
	}
	return c.message(ctx, r), nil
}

// pickPartitioner sends a record to the partition it names (Partition ≥ 0)
// and otherwise lets Kafka's default choose: by the key's murmur2 hash, like
// the Java client, or sticky when there's no key.
type pickPartitioner struct{ kgo.Partitioner }

func (p pickPartitioner) ForTopic(t string) kgo.TopicPartitioner {
	return pickTopic{p.Partitioner.ForTopic(t)}
}

type pickTopic struct{ kgo.TopicPartitioner }

func (p pickTopic) RequiresConsistency(r *kgo.Record) bool {
	return r.Partition >= 0 || p.TopicPartitioner.RequiresConsistency(r)
}

func (p pickTopic) Partition(r *kgo.Record, n int) int {
	if r.Partition >= 0 && int(r.Partition) < n {
		return int(r.Partition)
	}
	return p.TopicPartitioner.Partition(r, n)
}

func (p pickTopic) OnNewBatch() {
	if o, ok := p.TopicPartitioner.(kgo.TopicPartitionerOnNewBatch); ok {
		o.OnNewBatch()
	}
}

// ReadReq reads messages already in a topic: the newest (default), from the
// start, from Offset, or from the first at or after Time — at most Limit
// (100 by default, 1000 at most), from one partition or all (-1).
type ReadReq struct {
	Topic     string `json:"topic"`
	Partition int32  `json:"partition"`
	From      string `json:"from"` // newest | start | offset | time
	Offset    int64  `json:"offset,omitempty"`
	Time      int64  `json:"time,omitempty"` // unix ms
	Limit     int    `json:"limit,omitempty"`
	Serde     Serde  `json:"serde,omitempty"` // how keys and values are read (US-P111.2.2)
}

// ReadRes is what was read, oldest first. Partial: it stopped waiting before
// every partition gave all it asked for (gaps left by compaction or transactions).
type ReadRes struct {
	Messages []Message `json:"messages"`
	Partial  bool      `json:"partial,omitempty"`
}

// ranges is where q reads each of its partitions from, and up to (not
// including): its start, Offset, the first message at or after Time, or its
// newest Limit messages — up to its end now, or Limit messages on when capped
// (Read; a filtered scan reads to the end).
func (k *KafkaConn) ranges(ctx context.Context, q ReadReq, capped bool) (map[int32]kgo.Offset, map[int32]int64, error) {
	t, err := k.topic(ctx, q.Topic)
	if err != nil {
		return nil, nil, err
	}
	starts, err := k.adm.ListStartOffsets(ctx, q.Topic)
	if err != nil {
		return nil, nil, err
	}
	ends, err := k.adm.ListEndOffsets(ctx, q.Topic)
	if err != nil {
		return nil, nil, err
	}
	var after kadm.ListedOffsets
	if q.From == "time" {
		if after, err = k.adm.ListOffsetsAfterMilli(ctx, q.Time, q.Topic); err != nil {
			return nil, nil, err
		}
	}
	n := int64(q.Limit)
	from := map[int32]kgo.Offset{}
	stop := map[int32]int64{} // each partition is read up to (not including) this offset
	for _, p := range t.Partitions.Numbers() {
		if q.Partition >= 0 && p != q.Partition {
			continue
		}
		s, ok1 := starts.Lookup(q.Topic, p)
		e, ok2 := ends.Lookup(q.Topic, p)
		if !ok1 || !ok2 || s.Err != nil || e.Err != nil {
			continue
		}
		begin := max(e.Offset-n, s.Offset) // the newest
		switch q.From {
		case "start":
			begin = s.Offset
		case "offset":
			begin = max(q.Offset, s.Offset)
		case "time":
			begin = e.Offset
			if a, ok := after.Lookup(q.Topic, p); ok && a.Err == nil && a.Offset >= 0 {
				begin = max(a.Offset, s.Offset)
			}
		}
		end := e.Offset
		if capped {
			end = min(end, begin+n)
		}
		if begin < end {
			from[p], stop[p] = kgo.NewOffset().At(begin), end
		}
	}
	return from, stop, nil
}

func (k *KafkaConn) Read(ctx context.Context, q ReadReq) (ReadRes, error) {
	if q.Limit <= 0 {
		q.Limit = 100
	}
	if q.Limit > 1000 {
		q.Limit = 1000
	}
	from, stop, err := k.ranges(ctx, q, true)
	if err != nil {
		return ReadRes{}, err
	}
	c, err := newCodec(k.spec, q.Serde)
	if err != nil {
		return ReadRes{}, err
	}
	defer c.close()
	res := ReadRes{Messages: []Message{}}
	if len(from) == 0 {
		return res, nil
	}
	opts := append(append([]kgo.Opt(nil), k.opts...),
		kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{q.Topic: from}),
		kgo.FetchMaxWait(500*time.Millisecond))
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return ReadRes{}, err
	}
	defer cl.Close()
	deadline := time.Now().Add(15 * time.Second)
	for len(stop) > 0 {
		wait := time.Until(deadline)
		if len(res.Messages) > 0 {
			wait = min(wait, 3*time.Second) // nothing more for a while: the rest are gaps
		}
		if wait <= 0 {
			res.Partial = true
			break
		}
		pctx, cancel := context.WithTimeout(ctx, wait)
		fs := cl.PollFetches(pctx)
		timedOut := pctx.Err() != nil
		cancel()
		if ctx.Err() != nil {
			return ReadRes{}, ctx.Err()
		}
		fs.EachRecord(func(r *kgo.Record) {
			end, ok := stop[r.Partition]
			if !ok || r.Offset >= end {
				return
			}
			res.Messages = append(res.Messages, c.message(ctx, r))
			if r.Offset+1 >= end {
				delete(stop, r.Partition)
			}
		})
		if timedOut {
			res.Partial = len(stop) > 0
			break
		}
		var ferr error
		fs.EachError(func(_ string, _ int32, err error) {
			if ferr == nil {
				ferr = err
			}
		})
		if ferr != nil {
			return ReadRes{}, ferr
		}
	}
	sort.SliceStable(res.Messages, func(i, j int) bool {
		a, b := res.Messages[i], res.Messages[j]
		if a.At != b.At {
			return a.At < b.At
		}
		if a.Partition != b.Partition {
			return a.Partition < b.Partition
		}
		return a.Offset < b.Offset
	})
	if len(res.Messages) > q.Limit {
		if q.From == "" || q.From == "newest" {
			res.Messages = res.Messages[len(res.Messages)-q.Limit:]
		} else {
			res.Messages = res.Messages[:q.Limit]
		}
	}
	for i := range res.Messages {
		res.Messages[i].Seq = int64(i + 1)
	}
	return res, nil
}

// Tail listens to topics from their end on (partition ≥ 0: only that
// partition of the one topic), on a client of its own, reading each message
// as serde says and masking it; Close stops it.
func (k *KafkaConn) Tail(ctx context.Context, topics []string, partition int32, serde Serde) (*Tail, error) {
	var names []string
	for _, t := range topics {
		if t = strings.TrimSpace(t); t != "" {
			names = append(names, t)
		}
	}
	if len(names) == 0 {
		return nil, errors.New("choose a topic to tail")
	}
	td, err := k.adm.ListTopics(ctx, names...)
	if err != nil {
		return nil, err
	}
	for _, n := range names {
		t, ok := td[n]
		if !ok {
			return nil, fmt.Errorf("there's no topic %q", n)
		}
		if t.Err != nil {
			return nil, fmt.Errorf("%s: %w", n, t.Err)
		}
	}
	c, err := newCodec(k.spec, serde)
	if err != nil {
		return nil, err
	}
	opts := append([]kgo.Opt(nil), k.opts...)
	if partition >= 0 && len(names) == 1 {
		opts = append(opts, kgo.ConsumePartitions(map[string]map[int32]kgo.Offset{names[0]: {partition: kgo.NewOffset().AtEnd()}}))
	} else {
		opts = append(opts, kgo.ConsumeTopics(names...), kgo.ConsumeResetOffset(kgo.NewOffset().AtEnd()))
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		c.close()
		return nil, err
	}
	lctx, cancel := context.WithCancel(context.Background())
	t := &Tail{stop: func() { cancel(); cl.Close(); c.close() }}
	go func() {
		for {
			fs := cl.PollFetches(lctx)
			if lctx.Err() != nil || fs.IsClientClosed() {
				t.end(nil)
				return
			}
			got := false
			fs.EachRecord(func(r *kgo.Record) {
				got = true
				t.add(c.message(lctx, r))
			})
			failed := false
			fs.EachError(func(topic string, p int32, err error) {
				failed = true
				t.warn(fmt.Errorf("%s/%d: %w", topic, p, err))
			})
			if failed && !got { // don't spin on an error that comes back at once
				select {
				case <-lctx.Done():
				case <-time.After(time.Second):
				}
			}
		}
	}()
	return t, nil
}
