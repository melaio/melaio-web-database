package brokerc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// NATSConn is a connection to a NATS server (or cluster): core publish,
// request and subscribe, and JetStream's streams, consumers and key-value
// buckets when the account has JetStream.
type NATSConn struct {
	nc *nats.Conn
	js jetstream.JetStream
}

// homePath turns ~/… into the home folder's path.
func homePath(p string) string {
	if rest, ok := strings.CutPrefix(p, "~/"); ok {
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, rest)
		}
	}
	return p
}

// natsOpts is the servers' URL list and the options to connect with. Params:
// auth=token (Password is the token) | creds (creds=the .creds file) | nkey
// (nkey=the seed file); otherwise User and Password when there's a user.
// tls, insecure, servername as everywhere; ca=a CA file of its own.
func natsOpts(s Spec) (string, []nats.Option, error) {
	q, err := s.params()
	if err != nil {
		return "", nil, err
	}
	tc := tlsConfig(q, "") // without servername, each server's certificate is checked for its own name
	scheme := "nats"
	if tc != nil {
		scheme = "tls"
	}
	var urls []string
	for _, h := range s.hosts() {
		urls = append(urls, scheme+"://"+h)
	}
	opts := []nats.Option{nats.Name("melaio"), nats.Timeout(15 * time.Second), nats.MaxReconnects(60)}
	if tc != nil {
		opts = append(opts, nats.Secure(tc))
	}
	if ca := strings.TrimSpace(q.Get("ca")); ca != "" {
		opts = append(opts, nats.RootCAs(homePath(ca)))
	}
	switch auth := strings.ToLower(strings.TrimSpace(q.Get("auth"))); auth {
	case "", "user":
		if s.User != "" {
			opts = append(opts, nats.UserInfo(s.User, s.Password))
		}
	case "token":
		opts = append(opts, nats.Token(s.Password))
	case "creds":
		f := strings.TrimSpace(q.Get("creds"))
		if f == "" {
			return "", nil, errors.New("choose the .creds file")
		}
		opts = append(opts, nats.UserCredentials(homePath(f)))
	case "nkey":
		f := strings.TrimSpace(q.Get("nkey"))
		if f == "" {
			return "", nil, errors.New("choose the NKey seed file")
		}
		o, err := nats.NkeyOptionFromSeed(homePath(f))
		if err != nil {
			return "", nil, fmt.Errorf("the NKey seed file: %w", err)
		}
		opts = append(opts, o)
	default:
		return "", nil, fmt.Errorf("unknown auth=%s — user, token, creds or nkey", auth)
	}
	return strings.Join(urls, ","), opts, nil
}

// OpenNATS connects to the servers (the first that answers).
func OpenNATS(ctx context.Context, s Spec) (*NATSConn, error) {
	u, opts, err := natsOpts(s)
	if err != nil {
		return nil, err
	}
	type res struct {
		nc  *nats.Conn
		err error
	}
	ch := make(chan res, 1)
	go func() {
		nc, err := nats.Connect(u, opts...)
		ch <- res{nc, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			return nil, r.err
		}
		js, err := jetstream.New(r.nc)
		if err != nil {
			r.nc.Close()
			return nil, err
		}
		return &NATSConn{nc: r.nc, js: js}, nil
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.nc != nil {
				r.nc.Close()
			}
		}()
		return nil, ctx.Err()
	}
}

func (n *NATSConn) Close() { n.nc.Close() }

// Info is the server it's connected to (Controller: that one) and the
// cluster's others it knows of, and whether the account has JetStream.
func (n *NATSConn) Info(ctx context.Context) (Info, error) {
	info := Info{Driver: NATS, Version: n.nc.ConnectedServerVersion(), Cluster: n.nc.ConnectedClusterName(), Nodes: []Node{}}
	seen := map[string]bool{}
	add := func(raw, id string, here bool) {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" || seen[u.Host] {
			return
		}
		seen[u.Host] = true
		host, port, _ := net.SplitHostPort(u.Host)
		p, _ := strconv.Atoi(port)
		info.Nodes = append(info.Nodes, Node{ID: id, Host: host, Port: p, Controller: here})
	}
	add(n.nc.ConnectedUrlRedacted(), n.nc.ConnectedServerName(), true)
	for _, s := range n.nc.Servers() {
		add(s, "", false)
	}
	if _, err := n.js.AccountInfo(ctx); err == nil {
		info.JetStream = true
	}
	return info, nil
}

// NATSAccount is the account's JetStream use and limits (-1: none).
type NATSAccount struct {
	Enabled      bool   `json:"enabled"`
	Domain       string `json:"domain,omitempty"`
	Memory       uint64 `json:"memory"`
	Store        uint64 `json:"store"`
	Streams      int    `json:"streams"`
	Consumers    int    `json:"consumers"`
	MaxMemory    int64  `json:"maxMemory"`
	MaxStore     int64  `json:"maxStore"`
	MaxStreams   int    `json:"maxStreams"`
	MaxConsumers int    `json:"maxConsumers"`
}

func (n *NATSConn) Account(ctx context.Context) (NATSAccount, error) {
	a, err := n.js.AccountInfo(ctx)
	if err != nil {
		if errors.Is(err, jetstream.ErrJetStreamNotEnabled) || strings.Contains(err.Error(), "not enabled") {
			return NATSAccount{}, nil
		}
		return NATSAccount{}, err
	}
	return NATSAccount{
		Enabled: true, Domain: a.Domain, Memory: a.Memory, Store: a.Store, Streams: a.Streams, Consumers: a.Consumers,
		MaxMemory: a.Limits.MaxMemory, MaxStore: a.Limits.MaxStore, MaxStreams: a.Limits.MaxStreams, MaxConsumers: a.Limits.MaxConsumers,
	}, nil
}

// ---------- names for JetStream's policies ----------

func retentionOf(p jetstream.RetentionPolicy) string {
	switch p {
	case jetstream.InterestPolicy:
		return "interest"
	case jetstream.WorkQueuePolicy:
		return "workqueue"
	}
	return "limits"
}

func retentionFrom(s string) jetstream.RetentionPolicy {
	switch s {
	case "interest":
		return jetstream.InterestPolicy
	case "workqueue":
		return jetstream.WorkQueuePolicy
	}
	return jetstream.LimitsPolicy
}

func storageOf(t jetstream.StorageType) string {
	if t == jetstream.MemoryStorage {
		return "memory"
	}
	return "file"
}

func storageFrom(s string) jetstream.StorageType {
	if s == "memory" {
		return jetstream.MemoryStorage
	}
	return jetstream.FileStorage
}

func deliverOf(p jetstream.DeliverPolicy) string {
	switch p {
	case jetstream.DeliverLastPolicy:
		return "last"
	case jetstream.DeliverNewPolicy:
		return "new"
	case jetstream.DeliverByStartSequencePolicy:
		return "seq"
	case jetstream.DeliverByStartTimePolicy:
		return "time"
	case jetstream.DeliverLastPerSubjectPolicy:
		return "last_per_subject"
	}
	return "all"
}

func deliverFrom(s string) jetstream.DeliverPolicy {
	switch s {
	case "last":
		return jetstream.DeliverLastPolicy
	case "new":
		return jetstream.DeliverNewPolicy
	case "seq":
		return jetstream.DeliverByStartSequencePolicy
	case "time":
		return jetstream.DeliverByStartTimePolicy
	case "last_per_subject":
		return jetstream.DeliverLastPerSubjectPolicy
	}
	return jetstream.DeliverAllPolicy
}

func ackOf(p jetstream.AckPolicy) string {
	switch p {
	case jetstream.AckAllPolicy:
		return "all"
	case jetstream.AckNonePolicy:
		return "none"
	}
	return "explicit"
}

func ackFrom(s string) jetstream.AckPolicy {
	switch s {
	case "all":
		return jetstream.AckAllPolicy
	case "none":
		return jetstream.AckNonePolicy
	}
	return jetstream.AckExplicitPolicy
}

func unixMs(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// limit: 0 or less is no limit (-1).
func limit(n int64) int64 {
	if n <= 0 {
		return -1
	}
	return n
}

func subjectsOf(list []string) []string {
	var out []string
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// ---------- streams ----------

// NATSStream is a JetStream stream: its config (what SaveStream takes) and
// its state. MaxAge in ms (0: forever); the Max* limits -1: none.
type NATSStream struct {
	Name              string   `json:"name"`
	Description       string   `json:"description,omitempty"`
	Subjects          []string `json:"subjects"`
	Retention         string   `json:"retention"` // limits | interest | workqueue
	Storage           string   `json:"storage"`   // file | memory
	Discard           string   `json:"discard"`   // old | new
	Replicas          int      `json:"replicas"`
	MaxAge            int64    `json:"maxAge"`
	MaxMsgs           int64    `json:"maxMsgs"`
	MaxBytes          int64    `json:"maxBytes"`
	MaxMsgsPerSubject int64    `json:"maxMsgsPerSubject"`
	Messages          uint64   `json:"messages"`
	Bytes             uint64   `json:"bytes"`
	FirstSeq          uint64   `json:"firstSeq"`
	LastSeq           uint64   `json:"lastSeq"`
	FirstTime         int64    `json:"firstTime,omitempty"`
	LastTime          int64    `json:"lastTime,omitempty"`
	Consumers         int      `json:"consumers"`
	Created           int64    `json:"created,omitempty"`
	Mirror            string   `json:"mirror,omitempty"`
	Sources           []string `json:"sources,omitempty"`
}

func natsStream(i *jetstream.StreamInfo) NATSStream {
	c, st := i.Config, i.State
	s := NATSStream{
		Name: c.Name, Description: c.Description, Subjects: c.Subjects, Retention: retentionOf(c.Retention), Storage: storageOf(c.Storage),
		Discard: "old", Replicas: c.Replicas, MaxAge: c.MaxAge.Milliseconds(), MaxMsgs: c.MaxMsgs, MaxBytes: c.MaxBytes, MaxMsgsPerSubject: c.MaxMsgsPerSubject,
		Messages: st.Msgs, Bytes: st.Bytes, FirstSeq: st.FirstSeq, LastSeq: st.LastSeq, FirstTime: unixMs(st.FirstTime), LastTime: unixMs(st.LastTime),
		Consumers: st.Consumers, Created: unixMs(i.Created),
	}
	if s.Subjects == nil {
		s.Subjects = []string{}
	}
	if c.Discard == jetstream.DiscardNew {
		s.Discard = "new"
	}
	if c.Mirror != nil {
		s.Mirror = c.Mirror.Name
	}
	for _, src := range c.Sources {
		if src != nil {
			s.Sources = append(s.Sources, src.Name)
		}
	}
	return s
}

func (n *NATSConn) Streams(ctx context.Context) ([]NATSStream, error) {
	l := n.js.ListStreams(ctx)
	out := []NATSStream{}
	for i := range l.Info() {
		out = append(out, natsStream(i))
	}
	if err := l.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (n *NATSConn) Stream(ctx context.Context, name string) (NATSStream, error) {
	s, err := n.js.Stream(ctx, name)
	if err != nil {
		return NATSStream{}, err
	}
	return natsStream(s.CachedInfo()), nil
}

// SaveStream makes a stream (create) or changes one: what the form has, the
// rest of its config kept. The server refuses what can't change (storage,
// a work queue's retention).
func (n *NATSConn) SaveStream(ctx context.Context, q NATSStream, create bool) error {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return errors.New("name the stream")
	}
	var cfg jetstream.StreamConfig
	if !create {
		s, err := n.js.Stream(ctx, name)
		if err != nil {
			return err
		}
		cfg = s.CachedInfo().Config
	}
	cfg.Name, cfg.Description, cfg.Subjects = name, q.Description, subjectsOf(q.Subjects)
	cfg.Retention, cfg.Storage, cfg.Discard = retentionFrom(q.Retention), storageFrom(q.Storage), jetstream.DiscardOld
	if q.Discard == "new" {
		cfg.Discard = jetstream.DiscardNew
	}
	cfg.Replicas = max(q.Replicas, 1)
	cfg.MaxAge = time.Duration(max(q.MaxAge, 0)) * time.Millisecond
	cfg.MaxMsgs, cfg.MaxBytes, cfg.MaxMsgsPerSubject = limit(q.MaxMsgs), limit(q.MaxBytes), limit(q.MaxMsgsPerSubject)
	var err error
	if create {
		_, err = n.js.CreateStream(ctx, cfg)
	} else {
		_, err = n.js.UpdateStream(ctx, cfg)
	}
	return err
}

func (n *NATSConn) DeleteStream(ctx context.Context, name string) error {
	return n.js.DeleteStream(ctx, name)
}

// PurgeStream deletes a stream's messages (subject "": all; otherwise the ones on it).
func (n *NATSConn) PurgeStream(ctx context.Context, name, subject string) error {
	s, err := n.js.Stream(ctx, name)
	if err != nil {
		return err
	}
	var opts []jetstream.StreamPurgeOpt
	if subject = strings.TrimSpace(subject); subject != "" {
		opts = append(opts, jetstream.WithPurgeSubject(subject))
	}
	return s.Purge(ctx, opts...)
}

func (n *NATSConn) DeleteMsg(ctx context.Context, stream string, seq uint64) error {
	s, err := n.js.Stream(ctx, stream)
	if err != nil {
		return err
	}
	return s.DeleteMsg(ctx, seq)
}

func natsMessage(subject string, data []byte, h nats.Header, reply string, at time.Time, seq uint64) Message {
	m := Message{At: at.UnixMilli(), Topic: subject, Offset: int64(seq), Size: len(data), Reply: reply}
	m.Value, m.ValueBin, m.Cut = value(data)
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range h[k] {
			text, bin := shown([]byte(v))
			m.Headers = append(m.Headers, Header{Key: k, Value: text, Bin: bin})
		}
	}
	return m
}

// NATSReadReq reads messages stored in a stream: the newest (default), from
// the start, from Seq, or from the first at or after Time; Subject filters
// them (wildcards too). At most Limit (100 by default, 1000 at most).
type NATSReadReq struct {
	Stream  string `json:"stream"`
	Subject string `json:"subject,omitempty"`
	From    string `json:"from"` // newest | start | seq | time
	Seq     uint64 `json:"seq,omitempty"`
	Time    int64  `json:"time,omitempty"` // unix ms
	Limit   int    `json:"limit,omitempty"`
}

// natsScan is the most messages a filtered "newest" read goes through.
const natsScan = 50000

// Read reads with an ordered consumer (ephemeral: it leaves nothing behind).
// Offset is each message's stream sequence. Partial: it stopped before the
// end (a filtered read of the newest that had too many to go through).
func (n *NATSConn) Read(ctx context.Context, q NATSReadReq) (ReadRes, error) {
	lim := q.Limit
	if lim <= 0 {
		lim = 100
	}
	lim = min(lim, 1000)
	s, err := n.js.Stream(ctx, q.Stream)
	if err != nil {
		return ReadRes{}, err
	}
	st := s.CachedInfo().State
	res := ReadRes{Messages: []Message{}}
	if st.Msgs == 0 {
		return res, nil
	}
	cfg := jetstream.OrderedConsumerConfig{DeliverPolicy: jetstream.DeliverByStartSequencePolicy, OptStartSeq: st.FirstSeq}
	if f := strings.TrimSpace(q.Subject); f != "" {
		cfg.FilterSubjects = []string{f}
	}
	ring := false // keep only the last lim of what's read
	switch q.From {
	case "start":
	case "seq":
		cfg.OptStartSeq = max(q.Seq, st.FirstSeq)
	case "time":
		t := time.UnixMilli(q.Time)
		cfg.DeliverPolicy, cfg.OptStartSeq, cfg.OptStartTime = jetstream.DeliverByStartTimePolicy, 0, &t
	default: // the newest
		if cfg.FilterSubjects != nil {
			ring = true
		} else if st.LastSeq >= st.FirstSeq+uint64(lim) {
			cfg.OptStartSeq = st.LastSeq - uint64(lim) + 1
		}
	}
	if cfg.DeliverPolicy == jetstream.DeliverByStartSequencePolicy && cfg.OptStartSeq > st.LastSeq {
		return res, nil
	}
	c, err := s.OrderedConsumer(ctx, cfg)
	if err != nil {
		return ReadRes{}, err
	}
	deadline, scanned := time.Now().Add(15*time.Second), 0
	for {
		if ctx.Err() != nil {
			return ReadRes{}, ctx.Err()
		}
		if time.Now().After(deadline) {
			res.Partial = true
			break
		}
		batch, err := c.Fetch(500, jetstream.FetchMaxWait(time.Second))
		if err != nil {
			return ReadRes{}, err
		}
		got, last := 0, uint64(0)
		for m := range batch.Messages() {
			got++
			meta, err := m.Metadata()
			if err != nil {
				continue
			}
			last = meta.Sequence.Stream
			res.Messages = append(res.Messages, natsMessage(m.Subject(), m.Data(), m.Headers(), "", meta.Timestamp, last))
			if ring && len(res.Messages) > 2*lim {
				res.Messages = append([]Message(nil), res.Messages[len(res.Messages)-lim:]...)
			}
		}
		if err := batch.Error(); err != nil && !errors.Is(err, nats.ErrTimeout) && !errors.Is(err, context.DeadlineExceeded) {
			return ReadRes{}, err
		}
		scanned += got
		if got == 0 || last >= st.LastSeq || (!ring && len(res.Messages) >= lim) {
			break
		}
		if ring && scanned >= natsScan {
			res.Partial = true
			break
		}
	}
	if len(res.Messages) > lim {
		if ring {
			res.Messages = res.Messages[len(res.Messages)-lim:]
		} else {
			res.Messages = res.Messages[:lim]
		}
	}
	for i := range res.Messages {
		res.Messages[i].Seq = int64(i + 1)
		res.Messages[i].Stream = q.Stream
	}
	return res, nil
}

// ---------- consumers ----------

// NATSConsumer is a stream's consumer: its config (what SaveConsumer takes —
// Filter: subjects joined by commas; AckWait in ms; StartTime unix ms) and
// where it is.
type NATSConsumer struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Durable     bool   `json:"durable,omitempty"`
	Push        bool   `json:"push,omitempty"`
	Filter      string `json:"filter,omitempty"`
	Deliver     string `json:"deliver"` // all | last | new | seq | time | last_per_subject
	StartSeq    uint64 `json:"startSeq,omitempty"`
	StartTime   int64  `json:"startTime,omitempty"`
	Ack         string `json:"ack"` // explicit | all | none
	AckWait     int64  `json:"ackWait,omitempty"`
	MaxDeliver  int    `json:"maxDeliver,omitempty"`
	Pending     uint64 `json:"pending"`
	AckPending  int    `json:"ackPending"`
	Redelivered int    `json:"redelivered"`
	Waiting     int    `json:"waiting"`
	Delivered   uint64 `json:"delivered"` // the last stream sequence handed out
	AckFloor    uint64 `json:"ackFloor"`
	LastActive  int64  `json:"lastActive,omitempty"`
	Created     int64  `json:"created,omitempty"`
	Paused      bool   `json:"paused,omitempty"`
}

func natsConsumer(i *jetstream.ConsumerInfo) NATSConsumer {
	c := i.Config
	filter := c.FilterSubject
	if len(c.FilterSubjects) > 0 {
		filter = strings.Join(c.FilterSubjects, ", ")
	}
	x := NATSConsumer{
		Name: i.Name, Description: c.Description, Durable: c.Durable != "", Push: c.DeliverSubject != "", Filter: filter,
		Deliver: deliverOf(c.DeliverPolicy), StartSeq: c.OptStartSeq, Ack: ackOf(c.AckPolicy), AckWait: c.AckWait.Milliseconds(), MaxDeliver: c.MaxDeliver,
		Pending: i.NumPending, AckPending: i.NumAckPending, Redelivered: i.NumRedelivered, Waiting: i.NumWaiting,
		Delivered: i.Delivered.Stream, AckFloor: i.AckFloor.Stream, Created: unixMs(i.Created), Paused: i.Paused,
	}
	if c.OptStartTime != nil {
		x.StartTime = c.OptStartTime.UnixMilli()
	}
	if i.Delivered.Last != nil {
		x.LastActive = i.Delivered.Last.UnixMilli()
	}
	return x
}

func (n *NATSConn) Consumers(ctx context.Context, stream string) ([]NATSConsumer, error) {
	s, err := n.js.Stream(ctx, stream)
	if err != nil {
		return nil, err
	}
	l := s.ListConsumers(ctx)
	out := []NATSConsumer{}
	for i := range l.Info() {
		out = append(out, natsConsumer(i))
	}
	if err := l.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SaveConsumer makes a durable pull consumer, or changes one of that name.
func (n *NATSConn) SaveConsumer(ctx context.Context, stream string, q NATSConsumer) error {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return errors.New("name the consumer")
	}
	cfg := jetstream.ConsumerConfig{
		Name: name, Durable: name, Description: q.Description, DeliverPolicy: deliverFrom(q.Deliver), AckPolicy: ackFrom(q.Ack),
		AckWait: time.Duration(max(q.AckWait, 0)) * time.Millisecond, MaxDeliver: q.MaxDeliver,
	}
	switch subs := subjectsOf(strings.Split(q.Filter, ",")); len(subs) {
	case 0:
	case 1:
		cfg.FilterSubject = subs[0]
	default:
		cfg.FilterSubjects = subs
	}
	switch cfg.DeliverPolicy {
	case jetstream.DeliverByStartSequencePolicy:
		cfg.OptStartSeq = max(q.StartSeq, 1)
	case jetstream.DeliverByStartTimePolicy:
		t := time.UnixMilli(q.StartTime)
		cfg.OptStartTime = &t
	}
	_, err := n.js.CreateOrUpdateConsumer(ctx, stream, cfg)
	return err
}

func (n *NATSConn) DeleteConsumer(ctx context.Context, stream, name string) error {
	return n.js.DeleteConsumer(ctx, stream, name)
}

// ---------- key-value ----------

// NATSBucket is a key-value bucket (TTL in ms; 0: values never expire).
type NATSBucket struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Values      uint64 `json:"values"`
	Bytes       uint64 `json:"bytes"`
	History     int64  `json:"history"`
	TTL         int64  `json:"ttl"`
	Storage     string `json:"storage"`
	MaxBytes    int64  `json:"maxBytes,omitempty"`
	Compressed  bool   `json:"compressed,omitempty"`
}

func (n *NATSConn) Buckets(ctx context.Context) ([]NATSBucket, error) {
	l := n.js.KeyValueStores(ctx)
	out := []NATSBucket{}
	for s := range l.Status() {
		out = append(out, NATSBucket{Name: s.Bucket(), Values: s.Values(), Bytes: s.Bytes(), History: s.History(), TTL: s.TTL().Milliseconds(), Storage: strings.ToLower(s.BackingStore()), Compressed: s.IsCompressed()})
	}
	if err := l.Error(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// SaveBucket makes a bucket (History: the values kept per key, 1–64).
func (n *NATSConn) SaveBucket(ctx context.Context, q NATSBucket) error {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return errors.New("name the bucket")
	}
	_, err := n.js.CreateKeyValue(ctx, jetstream.KeyValueConfig{
		Bucket: name, Description: q.Description, History: uint8(min(max(q.History, 1), 64)),
		TTL: time.Duration(max(q.TTL, 0)) * time.Millisecond, MaxBytes: limit(q.MaxBytes), Storage: storageFrom(q.Storage),
	})
	return err
}

func (n *NATSConn) DeleteBucket(ctx context.Context, name string) error {
	return n.js.DeleteKeyValue(ctx, name)
}

// NATSKeys is a bucket's keys (Cut: there were more than maxKeys).
type NATSKeys struct {
	Keys []string `json:"keys"`
	Cut  bool     `json:"cut,omitempty"`
}

const maxKeys = 10000

func (n *NATSConn) Keys(ctx context.Context, bucket string) (NATSKeys, error) {
	kv, err := n.js.KeyValue(ctx, bucket)
	if err != nil {
		return NATSKeys{}, err
	}
	l, err := kv.ListKeys(ctx)
	if err != nil {
		if errors.Is(err, jetstream.ErrNoKeysFound) {
			return NATSKeys{Keys: []string{}}, nil
		}
		return NATSKeys{}, err
	}
	defer func() { _ = l.Stop() }()
	out := NATSKeys{Keys: []string{}}
	for k := range l.Keys() {
		if len(out.Keys) == maxKeys {
			out.Cut = true
			break
		}
		out.Keys = append(out.Keys, k)
	}
	sort.Strings(out.Keys)
	return out, nil
}

// NATSEntry is a key's value at a revision (Op: put | delete | purge).
type NATSEntry struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	ValueBin bool   `json:"valueBin,omitempty"`
	Cut      bool   `json:"cut,omitempty"`
	Size     int    `json:"size"`
	Revision uint64 `json:"revision"`
	Created  int64  `json:"created"`
	Op       string `json:"op"`
}

// NATSEntryRes is a key's value (nil: deleted) and its history, newest first.
type NATSEntryRes struct {
	Entry   *NATSEntry  `json:"entry,omitempty"`
	History []NATSEntry `json:"history"`
}

func natsEntry(e jetstream.KeyValueEntry) NATSEntry {
	x := NATSEntry{Key: e.Key(), Size: len(e.Value()), Revision: e.Revision(), Created: unixMs(e.Created()), Op: "put"}
	x.Value, x.ValueBin, x.Cut = value(e.Value())
	switch e.Operation() {
	case jetstream.KeyValueDelete:
		x.Op = "delete"
	case jetstream.KeyValuePurge:
		x.Op = "purge"
	}
	return x
}

func (n *NATSConn) Entry(ctx context.Context, bucket, key string) (NATSEntryRes, error) {
	kv, err := n.js.KeyValue(ctx, bucket)
	if err != nil {
		return NATSEntryRes{}, err
	}
	res := NATSEntryRes{History: []NATSEntry{}}
	e, err := kv.Get(ctx, key)
	switch {
	case err == nil:
		x := natsEntry(e)
		res.Entry = &x
	case !errors.Is(err, jetstream.ErrKeyNotFound):
		return NATSEntryRes{}, err
	}
	if hist, err := kv.History(ctx, key); err == nil {
		for i := len(hist) - 1; i >= 0 && len(res.History) < 64; i-- {
			res.History = append(res.History, natsEntry(hist[i]))
		}
	}
	return res, nil
}

// Put sets a key's value (escaped: see Unescape) and says its new revision.
func (n *NATSConn) Put(ctx context.Context, bucket, key, val string, escaped bool) (uint64, error) {
	kv, err := n.js.KeyValue(ctx, bucket)
	if err != nil {
		return 0, err
	}
	return kv.Put(ctx, key, bytesOf(val, escaped))
}

// DeleteKey deletes a key (its history stays) or purges it (its history goes too).
func (n *NATSConn) DeleteKey(ctx context.Context, bucket, key string, purge bool) error {
	kv, err := n.js.KeyValue(ctx, bucket)
	if err != nil {
		return err
	}
	if purge {
		return kv.Purge(ctx, key)
	}
	return kv.Delete(ctx, key)
}

// ---------- core: publish, request, subscribe ----------

// NATSPublishReq is a message to send. JetStream: wait for the stream that
// stores it to say so (its sequence comes back). Timeout: Request's, in ms.
type NATSPublishReq struct {
	Subject   string   `json:"subject"`
	Reply     string   `json:"reply,omitempty"`
	Value     string   `json:"value"`
	ValueBin  bool     `json:"valueBin,omitempty"`
	Headers   []Header `json:"headers,omitempty"`
	JetStream bool     `json:"jetstream,omitempty"`
	Timeout   int      `json:"timeout,omitempty"`
}

func natsMsg(q NATSPublishReq) (*nats.Msg, error) {
	subject := strings.TrimSpace(q.Subject)
	if subject == "" {
		return nil, errors.New("name the subject")
	}
	m := nats.NewMsg(subject)
	m.Reply = strings.TrimSpace(q.Reply)
	m.Data = bytesOf(q.Value, q.ValueBin)
	for _, h := range q.Headers {
		if k := strings.TrimSpace(h.Key); k != "" {
			m.Header.Add(k, string(bytesOf(h.Value, h.Bin)))
		}
	}
	return m, nil
}

func (n *NATSConn) Publish(ctx context.Context, q NATSPublishReq) (Message, error) {
	m, err := natsMsg(q)
	if err != nil {
		return Message{}, err
	}
	if q.JetStream {
		ack, err := n.js.PublishMsg(ctx, m)
		if err != nil {
			return Message{}, err
		}
		out := natsMessage(m.Subject, m.Data, m.Header, m.Reply, time.Now(), ack.Sequence)
		out.Stream = ack.Stream
		return out, nil
	}
	if err := n.nc.PublishMsg(m); err != nil {
		return Message{}, err
	}
	if err := n.nc.FlushWithContext(ctx); err != nil {
		return Message{}, err
	}
	return natsMessage(m.Subject, m.Data, m.Header, m.Reply, time.Now(), 0), nil
}

// NATSReply is the answer to a request and how long it took.
type NATSReply struct {
	Message Message `json:"message"`
	Ms      int64   `json:"ms"`
}

// Request sends a message and waits for one answer (5 s unless Timeout says).
func (n *NATSConn) Request(ctx context.Context, q NATSPublishReq) (NATSReply, error) {
	m, err := natsMsg(q)
	if err != nil {
		return NATSReply{}, err
	}
	wait := time.Duration(q.Timeout) * time.Millisecond
	if wait <= 0 {
		wait = 5 * time.Second
	}
	rctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	t0 := time.Now()
	r, err := n.nc.RequestMsgWithContext(rctx, m)
	switch {
	case errors.Is(err, nats.ErrNoResponders):
		return NATSReply{}, fmt.Errorf("nobody answers on %s — no subscriber is listening there", m.Subject)
	case err != nil && rctx.Err() != nil && ctx.Err() == nil:
		return NATSReply{}, fmt.Errorf("no answer on %s in %s", m.Subject, wait)
	case err != nil:
		return NATSReply{}, err
	}
	return NATSReply{Message: natsMessage(r.Subject, r.Data, r.Header, r.Reply, time.Now(), 0), Ms: time.Since(t0).Milliseconds()}, nil
}

// Tail listens to subjects (wildcards: orders.* one token, orders.> the rest).
func (n *NATSConn) Tail(subjects []string) (*Tail, error) {
	t := &Tail{}
	var subs []*nats.Subscription
	stop := func() {
		for _, s := range subs {
			_ = s.Unsubscribe()
		}
	}
	for _, subj := range subjectsOf(subjects) {
		s, err := n.nc.Subscribe(subj, func(m *nats.Msg) {
			t.add(natsMessage(m.Subject, m.Data, m.Header, m.Reply, time.Now(), 0))
		})
		if err != nil {
			stop()
			return nil, fmt.Errorf("%s: %w", subj, err)
		}
		subs = append(subs, s)
	}
	if len(subs) == 0 {
		return nil, errors.New("name a subject to listen to — wildcards: orders.* (one token) or orders.> (all below)")
	}
	t.stop = stop
	_ = n.nc.Flush() // the server has the subscriptions before the first look
	return t, nil
}
