// SPDX-License-Identifier: Apache-2.0

// Package broker opens and keeps the message-broker connections (Kafka, NATS,
// RabbitMQ) the Database tool browses. One client per connection: opened on
// first use, kept while the tool uses it (a live tail keeps it open), closed
// after 30 idle minutes, when the connection is edited or deleted, or with the
// server. A broker is a connection of one of the broker drivers (FR-DBS1.3).
package broker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/melaio/melaio-web-db/internal/conn"
	"github.com/melaio/melaio-web-db/pkgs/brokerc"
)

// idleTimeout is how long a connection nothing uses stays open.
const idleTimeout = 30 * time.Minute

// The wire types, straight from the client package (the web UI knows them).
type (
	Info           = brokerc.Info
	Message        = brokerc.Message
	Topic          = brokerc.Topic
	TopicInfo      = brokerc.TopicInfo
	CreateTopicReq = brokerc.CreateTopicReq
	Group          = brokerc.Group
	GroupInfo      = brokerc.GroupInfo
	ResetReq       = brokerc.ResetReq
	PublishReq     = brokerc.PublishReq
	ReadReq        = brokerc.ReadReq
	ReadRes        = brokerc.ReadRes

	EditOffsetsReq   = brokerc.EditOffsetsReq
	OffsetPlan       = brokerc.OffsetPlan
	DeleteOffsetsReq = brokerc.DeleteOffsetsReq
	TopicGroup       = brokerc.TopicGroup

	ClusterInfo   = brokerc.ClusterInfo
	KafkaBroker   = brokerc.KafkaBroker
	ReassignReq   = brokerc.ReassignReq
	PartitionMove = brokerc.PartitionMove
	Reassignment  = brokerc.Reassignment
	Election      = brokerc.Election
	MetricsReq    = brokerc.MetricsReq
	MetricsRes    = brokerc.MetricsRes

	ACL         = brokerc.ACL
	ACLFilter   = brokerc.ACLFilter
	ACLList     = brokerc.ACLList
	ScramUser   = brokerc.ScramUser
	ScramReq    = brokerc.ScramReq
	Quota       = brokerc.Quota
	QuotaEntity = brokerc.QuotaEntity
	QuotaReq    = brokerc.QuotaReq

	SchemaList        = brokerc.SchemaList
	SchemaSubjectInfo = brokerc.SchemaSubjectInfo
	SchemaVersion     = brokerc.SchemaVersion
	SchemaCreateReq   = brokerc.SchemaCreateReq
	SchemaDeleteReq   = brokerc.SchemaDeleteReq
	SerdeConfig       = brokerc.SerdeConfig

	ScanReq          = brokerc.ScanReq
	ScanStats        = brokerc.ScanStats
	ExportReq        = brokerc.ExportReq
	ExportRes        = brokerc.ExportRes
	DeleteRecordsReq = brokerc.DeleteRecordsReq

	NATSAccount    = brokerc.NATSAccount
	NATSStream     = brokerc.NATSStream
	NATSReadReq    = brokerc.NATSReadReq
	NATSConsumer   = brokerc.NATSConsumer
	NATSBucket     = brokerc.NATSBucket
	NATSKeys       = brokerc.NATSKeys
	NATSEntryRes   = brokerc.NATSEntryRes
	NATSPublishReq = brokerc.NATSPublishReq
	NATSReply      = brokerc.NATSReply

	RabbitOverview     = brokerc.RabbitOverview
	RabbitQueue        = brokerc.RabbitQueue
	RabbitQueueInfo    = brokerc.RabbitQueueInfo
	RabbitQueueReq     = brokerc.RabbitQueueReq
	RabbitGetReq       = brokerc.RabbitGetReq
	RabbitExchange     = brokerc.RabbitExchange
	RabbitExchangeInfo = brokerc.RabbitExchangeInfo
	RabbitExchangeReq  = brokerc.RabbitExchangeReq
	RabbitBinding      = brokerc.RabbitBinding
	RabbitConnection   = brokerc.RabbitConnection
	RabbitPublishReq   = brokerc.RabbitPublishReq
)

// TailReq starts a live tail: what arrives on its topics from now on (Kafka
// topics; Partition >= 0: only that partition of the one topic). NATS tails
// subjects, RabbitMQ an exchange then its binding keys.
type TailReq struct {
	Topics    []string      `json:"topics"`
	Partition int32         `json:"partition"`
	Serde     brokerc.Serde `json:"serde,omitempty"` // Kafka: how keys and values are read (US-P111.2.2)
}

// TailState is what a tail heard since the last look.
type TailState struct {
	Messages []Message  `json:"messages"`
	Error    string     `json:"error,omitempty"`  // the last problem it had (or why it stopped)
	Closed   bool       `json:"closed,omitempty"` // it stopped listening
	Scan     *ScanStats `json:"scan,omitempty"`   // a filtered scan's counts (US-P111.3.1)
}

// Service keeps the open broker connections.
type Service struct {
	conns *conn.Service
	mu    sync.Mutex
	dial  sync.Mutex // one sign-in at a time
	open  map[string]*client
	sweep bool
	stop  chan struct{}
	once  sync.Once
}

// client is one open connection and the tails it keeps.
type client struct {
	kafka *brokerc.KafkaConn
	nats  *brokerc.NATSConn
	rmq   *brokerc.RabbitConn
	info  Info
	mu    sync.Mutex
	tails map[string]*brokerc.Tail
	used  time.Time
}

func (b *client) touch() {
	b.mu.Lock()
	b.used = time.Now()
	b.mu.Unlock()
}

func (b *client) idle() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Since(b.used)
}

func (b *client) listening() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.tails)
}

// keep holds a tail (or a filtered scan) for the UI to poll; its id.
func (b *client) keep(t *brokerc.Tail) string {
	tid := fmt.Sprintf("tail%d", time.Now().UnixNano())
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tails == nil {
		b.tails = map[string]*brokerc.Tail{}
	}
	b.tails[tid] = t
	return tid
}

func (b *client) close() {
	b.mu.Lock()
	tails := b.tails
	b.tails = nil
	b.mu.Unlock()
	for _, t := range tails {
		t.Close()
	}
	if b.kafka != nil {
		b.kafka.Close()
	}
	if b.nats != nil {
		b.nats.Close()
	}
	if b.rmq != nil {
		b.rmq.Close()
	}
}

// New returns a service over the declared connections.
func New(conns *conn.Service) *Service {
	return &Service{conns: conns, open: map[string]*client{}, stop: make(chan struct{})}
}

// CloseAll ends every open connection (the server stops).
func (s *Service) CloseAll() {
	s.once.Do(func() { close(s.stop) })
	s.mu.Lock()
	open := s.open
	s.open = map[string]*client{}
	s.mu.Unlock()
	for _, b := range open {
		b.close()
	}
}

// clientOf is a saved connection, open (opened the first time). profileID
// names the grant's profile; empty: the connection's first.
func (s *Service) clientOf(ctx context.Context, id, profileID string) (*client, error) {
	s.mu.Lock()
	b := s.open[id]
	s.mu.Unlock()
	if b != nil {
		b.touch()
		return b, nil
	}
	s.dial.Lock()
	defer s.dial.Unlock()
	s.mu.Lock()
	b = s.open[id]
	s.mu.Unlock()
	if b != nil {
		b.touch()
		return b, nil
	}
	c, err := s.conns.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if !conn.IsBrokerDriver(c.Driver) {
		return nil, fmt.Errorf("%q is not a message broker", c.Driver)
	}
	p, err := profileOf(c, profileID)
	if err != nil {
		return nil, err
	}
	b, err = Dial(ctx, c, p)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.open[id] = b
	first := !s.sweep
	s.sweep = true
	s.mu.Unlock()
	if first {
		go s.sweeper()
	}
	return b, nil
}

func profileOf(c conn.Connection, id string) (conn.Profile, error) {
	if id == "" {
		if len(c.Profiles) == 0 {
			return conn.Profile{}, errors.New("the connection has no profile to sign in with")
		}
		return c.Profiles[0], nil
	}
	for _, p := range c.Profiles {
		if p.ID == id || p.Name == id {
			return p, nil
		}
	}
	return conn.Profile{}, errors.New("the grant's profile is no longer in the connection")
}

// Dial connects as a connection and profile say (saved, or being edited).
func Dial(ctx context.Context, c conn.Connection, p conn.Profile) (*client, error) {
	spec := specOf(c, p)
	switch c.Driver {
	case conn.BrokerKafka:
		k, err := brokerc.OpenKafka(ctx, spec)
		if err != nil {
			return nil, err
		}
		info, err := k.Info(ctx)
		if err != nil {
			k.Close()
			return nil, err
		}
		return &client{kafka: k, info: info, used: time.Now()}, nil
	case conn.BrokerNATS:
		n, err := brokerc.OpenNATS(ctx, spec)
		if err != nil {
			return nil, err
		}
		info, err := n.Info(ctx)
		if err != nil {
			n.Close()
			return nil, err
		}
		return &client{nats: n, info: info, used: time.Now()}, nil
	case conn.BrokerRabbitMQ:
		r, err := brokerc.OpenRabbit(ctx, spec)
		if err != nil {
			return nil, err
		}
		info, err := r.Info(ctx)
		if err != nil {
			r.Close()
			return nil, err
		}
		return &client{rmq: r, info: info, used: time.Now()}, nil
	}
	return nil, fmt.Errorf("unknown broker type %q", c.Driver)
}

// specOf is how brokerc reaches a connection as a profile.
func specOf(c conn.Connection, p conn.Profile) brokerc.Spec {
	return brokerc.Spec{Driver: c.Driver, Host: c.Host, Port: c.Port, User: p.User, Password: p.Secret, Params: c.Params, Vhost: c.Database}
}

// Test connects and closes a connection being edited: its info, or why not.
// Kafka: the brokers and each service beside them, apart (US-P111.1.1 AC4).
func (s *Service) Test(ctx context.Context, c conn.Connection, p conn.Profile) (Info, error) {
	if c.Driver == conn.BrokerKafka {
		return brokerc.TestKafka(ctx, specOf(c, p))
	}
	b, err := Dial(ctx, c, p)
	if err != nil {
		return Info{}, err
	}
	defer b.close()
	return b.info, nil
}

// Open opens a saved connection (again, if it was closed) and answers its info.
func (s *Service) Open(ctx context.Context, id, profileID string) (Info, error) {
	b, err := s.clientOf(ctx, id, profileID)
	if err != nil {
		return Info{}, err
	}
	return b.info, nil
}

// Close ends a saved connection; its next use opens it again.
func (s *Service) Close(id string) {
	s.mu.Lock()
	b := s.open[id]
	delete(s.open, id)
	s.mu.Unlock()
	if b != nil {
		b.close()
	}
}

// Forget ends an edited or deleted connection's client, so the next use reads
// the connection as it is now.
func (s *Service) Forget(id string) { s.Close(id) }

func (s *Service) sweeper() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.mu.Lock()
			var dead []string
			for id, b := range s.open {
				if b.listening() == 0 && b.idle() > idleTimeout {
					dead = append(dead, id)
				}
			}
			clients := make([]*client, 0, len(dead))
			for _, id := range dead {
				clients = append(clients, s.open[id])
				delete(s.open, id)
			}
			s.mu.Unlock()
			for _, b := range clients {
				b.close()
			}
		}
	}
}

func (s *Service) kafkaOf(ctx context.Context, id, profileID string) (*brokerc.KafkaConn, error) {
	b, err := s.clientOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	if b.kafka == nil {
		return nil, errors.New("this connection isn't a Kafka connection")
	}
	return b.kafka, nil
}

func (s *Service) natsOf(ctx context.Context, id, profileID string) (*brokerc.NATSConn, error) {
	b, err := s.clientOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	if b.nats == nil {
		return nil, errors.New("this connection isn't a NATS connection")
	}
	return b.nats, nil
}

func (s *Service) rabbitOf(ctx context.Context, id, profileID string) (*brokerc.RabbitConn, error) {
	b, err := s.clientOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	if b.rmq == nil {
		return nil, errors.New("this connection isn't a RabbitMQ connection")
	}
	return b.rmq, nil
}

// ---------------------------------------------------------------- Kafka

func (s *Service) KafkaTopics(ctx context.Context, id, profileID string) ([]Topic, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.Topics(ctx)
}

func (s *Service) KafkaTopic(ctx context.Context, id, profileID, name string) (TopicInfo, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return TopicInfo{}, err
	}
	return k.Topic(ctx, name)
}

func (s *Service) KafkaCreateTopic(ctx context.Context, id, profileID string, req CreateTopicReq) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.CreateTopic(ctx, req)
}

func (s *Service) KafkaDeleteTopic(ctx context.Context, id, profileID, name string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.DeleteTopic(ctx, name)
}

func (s *Service) KafkaAddPartitions(ctx context.Context, id, profileID, name string, add int) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.AddPartitions(ctx, name, add)
}

func (s *Service) KafkaSetTopicConfig(ctx context.Context, id, profileID, topic, key string, value *string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.SetConfig(ctx, topic, key, value)
}

func (s *Service) KafkaPurgeTopic(ctx context.Context, id, profileID, name string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.Purge(ctx, name)
}

func (s *Service) KafkaGroups(ctx context.Context, id, profileID string) ([]Group, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.Groups(ctx)
}

func (s *Service) KafkaGroup(ctx context.Context, id, profileID, name string) (GroupInfo, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return GroupInfo{}, err
	}
	return k.Group(ctx, name)
}

func (s *Service) KafkaDeleteGroup(ctx context.Context, id, profileID, name string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.DeleteGroup(ctx, name)
}

func (s *Service) KafkaResetOffsets(ctx context.Context, id, profileID string, req ResetReq) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.ResetOffsets(ctx, req)
}

// KafkaEditOffsets moves an empty group's offset partition by partition
// (US-P111.4.1); Preview only answers where they'd go.
func (s *Service) KafkaEditOffsets(ctx context.Context, id, profileID string, req EditOffsetsReq) ([]OffsetPlan, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.EditOffsets(ctx, req)
}

// KafkaDeleteOffsets deletes a group's committed offsets on a topic or one of its partitions.
func (s *Service) KafkaDeleteOffsets(ctx context.Context, id, profileID string, req DeleteOffsetsReq) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.DeleteOffsets(ctx, req)
}

// KafkaTopicGroups is the groups with offsets on a topic: its Consumers tab.
func (s *Service) KafkaTopicGroups(ctx context.Context, id, profileID, topic string) ([]TopicGroup, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.TopicGroups(ctx, topic)
}

// ---------------------------------------------------------------- cluster and topic admin (US-P111.5.1)

func (s *Service) KafkaCluster(ctx context.Context, id, profileID string) (ClusterInfo, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return ClusterInfo{}, err
	}
	return k.Cluster(ctx)
}

func (s *Service) KafkaBroker(ctx context.Context, id, profileID string, broker int32) (KafkaBroker, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return KafkaBroker{}, err
	}
	return k.Broker(ctx, broker)
}

func (s *Service) KafkaSetBrokerConfig(ctx context.Context, id, profileID string, broker int32, key string, value *string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.SetBrokerConfig(ctx, broker, key, value)
}

func (s *Service) KafkaSetTopicConfigs(ctx context.Context, id, profileID, topic string, set map[string]*string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.SetTopicConfigs(ctx, topic, set)
}

func (s *Service) KafkaReassign(ctx context.Context, id, profileID string, req ReassignReq) ([]PartitionMove, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.Reassign(ctx, req)
}

func (s *Service) KafkaReassignments(ctx context.Context, id, profileID, topic string) ([]Reassignment, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.Reassignments(ctx, topic)
}

func (s *Service) KafkaCancelReassign(ctx context.Context, id, profileID, topic string, partitions []int32) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.CancelReassign(ctx, topic, partitions)
}

func (s *Service) KafkaElectLeaders(ctx context.Context, id, profileID, topic string) ([]Election, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.ElectLeaders(ctx, topic)
}

func (s *Service) KafkaCloneTopic(ctx context.Context, id, profileID, from, to string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.CloneTopic(ctx, from, to)
}

func (s *Service) KafkaRecreateTopic(ctx context.Context, id, profileID, name string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.RecreateTopic(ctx, name)
}

// Security (US-P111.6.1): ACLs, SCRAM users and client quotas.

func (s *Service) KafkaACLs(ctx context.Context, id, profileID string, f ACLFilter) (ACLList, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return ACLList{}, err
	}
	return k.ACLs(ctx, f)
}

func (s *Service) KafkaTopicACLs(ctx context.Context, id, profileID, topic string) (ACLList, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return ACLList{}, err
	}
	return k.TopicACLs(ctx, topic)
}

func (s *Service) KafkaCreateACL(ctx context.Context, id, profileID string, a ACL) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.CreateACL(ctx, a)
}

func (s *Service) KafkaDeleteACL(ctx context.Context, id, profileID string, a ACL) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.DeleteACL(ctx, a)
}

func (s *Service) KafkaScramUsers(ctx context.Context, id, profileID string) ([]ScramUser, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.ScramUsers(ctx)
}

func (s *Service) KafkaScramSave(ctx context.Context, id, profileID string, r ScramReq) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.SaveScramUser(ctx, r)
}

func (s *Service) KafkaScramDelete(ctx context.Context, id, profileID, user, mechanism string) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.DeleteScramUser(ctx, user, mechanism)
}

func (s *Service) KafkaQuotas(ctx context.Context, id, profileID string) ([]Quota, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return k.Quotas(ctx)
}

func (s *Service) KafkaSetQuota(ctx context.Context, id, profileID string, r QuotaReq) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.SetQuota(ctx, r)
}

func (s *Service) KafkaDeleteQuota(ctx context.Context, id, profileID string, entity []QuotaEntity) error {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return k.DeleteQuota(ctx, entity)
}

// KafkaMetrics is the throughput charts from the connection's Prometheus; the
// brokers stay unopened.
func (s *Service) KafkaMetrics(ctx context.Context, id, profileID string, req MetricsReq) (MetricsRes, error) {
	sp, err := s.kafkaSpec(ctx, id, profileID)
	if err != nil {
		return MetricsRes{}, err
	}
	return brokerc.KafkaMetrics(ctx, sp, req)
}

func (s *Service) KafkaPublish(ctx context.Context, id, profileID string, req PublishReq) (Message, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return Message{}, err
	}
	return k.Publish(ctx, req)
}

func (s *Service) KafkaRead(ctx context.Context, id, profileID string, req ReadReq) (ReadRes, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return ReadRes{}, err
	}
	return k.Read(ctx, req)
}

// ---------------------------------------------------------------- scans, export, delete records (US-P111.3.1)

// KafkaScan starts a filtered scan; the UI polls it like a tail
// (TailMessages, with its counts) and stops it with Untail. A filter that
// doesn't parse is the error, before anything is read.
func (s *Service) KafkaScan(ctx context.Context, id, profileID string, req ScanReq) (string, error) {
	b, err := s.clientOf(ctx, id, profileID)
	if err != nil {
		return "", err
	}
	if b.kafka == nil {
		return "", errors.New("this connection isn't a Kafka connection")
	}
	t, err := b.kafka.Scan(ctx, req)
	if err != nil {
		return "", err
	}
	return b.keep(t), nil
}

// KafkaExport writes messages to w as JSON or CSV, masked like every read.
func (s *Service) KafkaExport(ctx context.Context, id, profileID string, req ExportReq, w io.Writer) (ExportRes, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return ExportRes{}, err
	}
	return k.Export(ctx, req, w)
}

// KafkaDeleteRecords deletes a partition's messages before an offset (or a
// time) and answers its start offset now.
func (s *Service) KafkaDeleteRecords(ctx context.Context, id, profileID string, req DeleteRecordsReq) (int64, error) {
	k, err := s.kafkaOf(ctx, id, profileID)
	if err != nil {
		return 0, err
	}
	return k.DeleteRecords(ctx, req)
}

// ---------------------------------------------------------------- Schema Registry

// kafkaSpec is a saved Kafka connection as a profile, its brokers unopened:
// the registry answers on its own (US-P111.2.1).
func (s *Service) kafkaSpec(ctx context.Context, id, profileID string) (brokerc.Spec, error) {
	c, err := s.conns.Get(ctx, id)
	if err != nil {
		return brokerc.Spec{}, err
	}
	if c.Driver != conn.BrokerKafka {
		return brokerc.Spec{}, errors.New("this connection isn't a Kafka connection")
	}
	p, err := profileOf(c, profileID)
	if err != nil {
		return brokerc.Spec{}, err
	}
	return specOf(c, p), nil
}

func (s *Service) KafkaSchemas(ctx context.Context, id, profileID string) (SchemaList, error) {
	spec, err := s.kafkaSpec(ctx, id, profileID)
	if err != nil {
		return SchemaList{}, err
	}
	return brokerc.Schemas(ctx, spec)
}

func (s *Service) KafkaSchemaSubject(ctx context.Context, id, profileID, subject string) (SchemaSubjectInfo, error) {
	spec, err := s.kafkaSpec(ctx, id, profileID)
	if err != nil {
		return SchemaSubjectInfo{}, err
	}
	return brokerc.SchemaSubjectOf(ctx, spec, subject)
}

func (s *Service) KafkaSchemaCreate(ctx context.Context, id, profileID string, req SchemaCreateReq) (SchemaVersion, error) {
	spec, err := s.kafkaSpec(ctx, id, profileID)
	if err != nil {
		return SchemaVersion{}, err
	}
	return brokerc.CreateSchema(ctx, spec, req)
}

func (s *Service) KafkaSchemaDelete(ctx context.Context, id, profileID string, req SchemaDeleteReq) error {
	spec, err := s.kafkaSpec(ctx, id, profileID)
	if err != nil {
		return err
	}
	return brokerc.DeleteSchema(ctx, spec, req)
}

func (s *Service) KafkaSchemaSetCompat(ctx context.Context, id, profileID, subject, level string) (string, error) {
	spec, err := s.kafkaSpec(ctx, id, profileID)
	if err != nil {
		return "", err
	}
	return brokerc.SetSchemaCompat(ctx, spec, subject, level)
}

// ---------------------------------------------------------------- Kafka Connect, ksqlDB, Redpanda Admin (US-P111.7.1)

// KafkaSpec is a saved Kafka connection as brokerc reaches its services, its
// brokers unopened.
func (s *Service) KafkaSpec(ctx context.Context, id, profileID string) (brokerc.Spec, error) {
	return s.kafkaSpec(ctx, id, profileID)
}

// KafkaKsqlStream starts a ksqlDB SELECT or PRINT (AC3), kept like a live
// tail of the open connection: polled with TailMessages, stopped with Untail.
func (s *Service) KafkaKsqlStream(ctx context.Context, id, profileID string, req brokerc.KsqlReq) (brokerc.KsqlStarted, error) {
	spec, err := s.kafkaSpec(ctx, id, profileID)
	if err != nil {
		return brokerc.KsqlStarted{}, err
	}
	b, err := s.clientOf(ctx, id, profileID)
	if err != nil {
		return brokerc.KsqlStarted{}, err
	}
	t, head, err := brokerc.KsqlStream(ctx, spec, req)
	if err != nil {
		return brokerc.KsqlStarted{}, err
	}
	head.Tail = b.keep(t)
	return head, nil
}

// ---------------------------------------------------------------- serde settings (US-P111.2.2)

func (s *Service) kafkaConn(ctx context.Context, id string) (conn.Connection, error) {
	c, err := s.conns.Get(ctx, id)
	if err != nil {
		return conn.Connection{}, err
	}
	if c.Driver != conn.BrokerKafka {
		return conn.Connection{}, errors.New("this connection isn't a Kafka connection")
	}
	return c, nil
}

// KafkaSerdeConfig is the connection's masking rules and .proto files.
func (s *Service) KafkaSerdeConfig(ctx context.Context, id string) (SerdeConfig, error) {
	c, err := s.kafkaConn(ctx, id)
	if err != nil {
		return SerdeConfig{}, err
	}
	return brokerc.SerdeConfigOf(ctx, c.Params)
}

// KafkaSaveSerdeConfig replaces them. The open client closes, so every read
// after it, by anyone, goes through the new rules (AC5).
func (s *Service) KafkaSaveSerdeConfig(ctx context.Context, id string, cfg SerdeConfig) (SerdeConfig, error) {
	c, err := s.kafkaConn(ctx, id)
	if err != nil {
		return SerdeConfig{}, err
	}
	params, err := brokerc.WithSerdeConfig(ctx, c.Params, cfg)
	if err != nil {
		return SerdeConfig{}, err
	}
	saved, err := s.conns.SetParams(ctx, id, params)
	if err != nil {
		return SerdeConfig{}, err
	}
	s.Close(id)
	return brokerc.SerdeConfigOf(ctx, saved.Params)
}

// ---------------------------------------------------------------- tails

// Tail starts a live tail of an open connection; its id is what the UI polls.
func (s *Service) Tail(ctx context.Context, id, profileID string, req TailReq) (string, error) {
	b, err := s.clientOf(ctx, id, profileID)
	if err != nil {
		return "", err
	}
	var t *brokerc.Tail
	switch {
	case b.kafka != nil:
		t, err = b.kafka.Tail(ctx, req.Topics, req.Partition, req.Serde)
	case b.nats != nil:
		t, err = b.nats.Tail(req.Topics)
	case b.rmq != nil: // Topics: the exchange, then the binding keys
		t, err = b.rmq.Tail(req.Topics)
	default:
		err = errors.New("this connection can't be tailed")
	}
	if err != nil {
		return "", err
	}
	return b.keep(t), nil
}

func (s *Service) tailOf(id, tail string) (*client, *brokerc.Tail) {
	s.mu.Lock()
	b := s.open[id]
	s.mu.Unlock()
	if b == nil {
		return nil, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b, b.tails[tail]
}

// TailMessages is what a tail heard after seq.
func (s *Service) TailMessages(id, tail string, after int64) TailState {
	b, t := s.tailOf(id, tail)
	if t == nil {
		return TailState{Messages: []Message{}, Closed: true, Error: "the connection was closed"}
	}
	b.touch()
	msgs, why, done := t.Since(after)
	return TailState{Messages: msgs, Error: why, Closed: done, Scan: t.Progress()}
}

// Untail stops a tail.
func (s *Service) Untail(id, tail string) {
	b, t := s.tailOf(id, tail)
	if t == nil {
		return
	}
	b.mu.Lock()
	delete(b.tails, tail)
	b.mu.Unlock()
	t.Close()
}

// ---------------------------------------------------------------- NATS

func (s *Service) NATSAccount(ctx context.Context, id, profileID string) (NATSAccount, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return NATSAccount{}, err
	}
	return n.Account(ctx)
}

func (s *Service) NATSStreams(ctx context.Context, id, profileID string) ([]NATSStream, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return n.Streams(ctx)
}

func (s *Service) NATSStream(ctx context.Context, id, profileID, name string) (NATSStream, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return NATSStream{}, err
	}
	return n.Stream(ctx, name)
}

func (s *Service) NATSSaveStream(ctx context.Context, id, profileID string, st NATSStream, create bool) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.SaveStream(ctx, st, create)
}

func (s *Service) NATSDeleteStream(ctx context.Context, id, profileID, name string) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.DeleteStream(ctx, name)
}

func (s *Service) NATSPurgeStream(ctx context.Context, id, profileID, name, subject string) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.PurgeStream(ctx, name, subject)
}

func (s *Service) NATSRead(ctx context.Context, id, profileID string, req NATSReadReq) (ReadRes, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return ReadRes{}, err
	}
	return n.Read(ctx, req)
}

func (s *Service) NATSDeleteMsg(ctx context.Context, id, profileID, stream string, seq uint64) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.DeleteMsg(ctx, stream, seq)
}

func (s *Service) NATSConsumers(ctx context.Context, id, profileID, stream string) ([]NATSConsumer, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return n.Consumers(ctx, stream)
}

func (s *Service) NATSSaveConsumer(ctx context.Context, id, profileID, stream string, cons NATSConsumer) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.SaveConsumer(ctx, stream, cons)
}

func (s *Service) NATSDeleteConsumer(ctx context.Context, id, profileID, stream, name string) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.DeleteConsumer(ctx, stream, name)
}

func (s *Service) NATSBuckets(ctx context.Context, id, profileID string) ([]NATSBucket, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return n.Buckets(ctx)
}

func (s *Service) NATSSaveBucket(ctx context.Context, id, profileID string, b NATSBucket) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.SaveBucket(ctx, b)
}

func (s *Service) NATSDeleteBucket(ctx context.Context, id, profileID, name string) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.DeleteBucket(ctx, name)
}

func (s *Service) NATSKeys(ctx context.Context, id, profileID, bucket string) (NATSKeys, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return NATSKeys{}, err
	}
	return n.Keys(ctx, bucket)
}

func (s *Service) NATSEntry(ctx context.Context, id, profileID, bucket, key string) (NATSEntryRes, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return NATSEntryRes{}, err
	}
	return n.Entry(ctx, bucket, key)
}

func (s *Service) NATSPut(ctx context.Context, id, profileID, bucket, key, value string, bin bool) (uint64, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return 0, err
	}
	return n.Put(ctx, bucket, key, value, bin)
}

func (s *Service) NATSDeleteKey(ctx context.Context, id, profileID, bucket, key string, purge bool) error {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return n.DeleteKey(ctx, bucket, key, purge)
}

func (s *Service) NATSPublish(ctx context.Context, id, profileID string, req NATSPublishReq) (Message, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return Message{}, err
	}
	return n.Publish(ctx, req)
}

func (s *Service) NATSRequest(ctx context.Context, id, profileID string, req NATSPublishReq) (NATSReply, error) {
	n, err := s.natsOf(ctx, id, profileID)
	if err != nil {
		return NATSReply{}, err
	}
	return n.Request(ctx, req)
}

// ---------------------------------------------------------------- RabbitMQ

func (s *Service) RabbitOverview(ctx context.Context, id, profileID string) (RabbitOverview, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return RabbitOverview{}, err
	}
	return r.Overview(ctx)
}

func (s *Service) RabbitQueues(ctx context.Context, id, profileID string) ([]RabbitQueue, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return r.Queues(ctx)
}

func (s *Service) RabbitQueue(ctx context.Context, id, profileID, name string) (RabbitQueueInfo, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return RabbitQueueInfo{}, err
	}
	return r.Queue(ctx, name)
}

func (s *Service) RabbitSaveQueue(ctx context.Context, id, profileID string, req RabbitQueueReq) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.SaveQueue(ctx, req)
}

func (s *Service) RabbitDeleteQueue(ctx context.Context, id, profileID, name string) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.DeleteQueue(ctx, name)
}

func (s *Service) RabbitPurgeQueue(ctx context.Context, id, profileID, name string) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.PurgeQueue(ctx, name)
}

func (s *Service) RabbitGet(ctx context.Context, id, profileID string, req RabbitGetReq) (ReadRes, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return ReadRes{}, err
	}
	return r.Get(ctx, req)
}

func (s *Service) RabbitExchanges(ctx context.Context, id, profileID string) ([]RabbitExchange, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return r.Exchanges(ctx)
}

func (s *Service) RabbitExchange(ctx context.Context, id, profileID, name string) (RabbitExchangeInfo, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return RabbitExchangeInfo{}, err
	}
	return r.Exchange(ctx, name)
}

func (s *Service) RabbitSaveExchange(ctx context.Context, id, profileID string, req RabbitExchangeReq) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.SaveExchange(ctx, req)
}

func (s *Service) RabbitDeleteExchange(ctx context.Context, id, profileID, name string) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.DeleteExchange(ctx, name)
}

func (s *Service) RabbitBind(ctx context.Context, id, profileID string, b RabbitBinding) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.Bind(ctx, b)
}

func (s *Service) RabbitUnbind(ctx context.Context, id, profileID string, b RabbitBinding) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.Unbind(ctx, b)
}

func (s *Service) RabbitConnections(ctx context.Context, id, profileID string) ([]RabbitConnection, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return nil, err
	}
	return r.Connections(ctx)
}

func (s *Service) RabbitCloseConnection(ctx context.Context, id, profileID, name string) error {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return err
	}
	return r.CloseConnection(ctx, name)
}

func (s *Service) RabbitPublish(ctx context.Context, id, profileID string, req RabbitPublishReq) (Message, error) {
	r, err := s.rabbitOf(ctx, id, profileID)
	if err != nil {
		return Message{}, err
	}
	return r.Publish(ctx, req)
}
