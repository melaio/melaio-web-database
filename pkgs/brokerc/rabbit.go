package brokerc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

// RabbitConn is a connection to RabbitMQ: AMQP 0-9-1 for publishing and live
// tails, and the management plugin's HTTP API for the rest (queues,
// exchanges, bindings, connections, peeking at a queue's messages).
type RabbitConn struct {
	conn   *amqp.Connection
	api    *rabbitAPI
	vhost  string
	apiErr string // why the management API doesn't answer ("": it does)
}

type rabbitAPI struct {
	base, user, pass string
	hc               *http.Client
}

// do calls the management API; out gets the JSON answer.
func (a *rabbitAPI) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, rd)
	if err != nil {
		return err
	}
	req.SetBasicAuth(a.user, a.pass)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("the management API at %s doesn't answer (%v) — is the rabbitmq_management plugin on? Set api=… in the connection's parameters when it's elsewhere", a.base, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return errors.New("the management API refused the user — it needs the management, monitoring or administrator tag")
	case resp.StatusCode >= 300:
		var e struct {
			Error  string `json:"error"`
			Reason string `json:"reason"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Reason
		if msg == "" {
			msg = e.Error
		}
		if msg == "" {
			msg = strings.TrimSpace(string(data))
		}
		return fmt.Errorf("%s (HTTP %d)", msg, resp.StatusCode)
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func esc(s string) string { return url.PathEscape(s) }

// v is the vhost as it goes in an API path.
func (r *RabbitConn) v() string { return esc(r.vhost) }

// exName is an exchange as it goes in an API path ("": the default exchange).
func exName(name string) string {
	if name == "" {
		return "amq.default"
	}
	return esc(name)
}

// OpenRabbit connects over AMQP (the first host that answers) and checks
// the management API. No user: guest/guest. Params: tls, insecure,
// servername; api=the management API's URL, or apiPort=its port.
func OpenRabbit(ctx context.Context, s Spec) (*RabbitConn, error) {
	q, err := s.params()
	if err != nil {
		return nil, err
	}
	vhost := s.Vhost
	if vhost == "" {
		vhost = "/"
	}
	user, pass := s.User, s.Password
	if user == "" && pass == "" {
		user, pass = "guest", "guest"
	}
	tc := tlsConfig(q, "")
	scheme := "amqp"
	if tc != nil {
		scheme = "amqps"
	}
	cfg := amqp.Config{
		SASL: []amqp.Authentication{&amqp.PlainAuth{Username: user, Password: pass}}, Vhost: vhost,
		Heartbeat: 10 * time.Second, Dial: amqp.DefaultDial(15 * time.Second), Properties: amqp.Table{"connection_name": "Melaio"},
	}
	hosts := s.hosts()
	type res struct {
		c   *amqp.Connection
		err error
	}
	ch := make(chan res, 1)
	go func() {
		var last error
		for _, h := range hosts {
			c := cfg
			if tc != nil {
				c.TLSClientConfig = tc.Clone() // each host's own name to check, unless servername says
			}
			conn, err := amqp.DialConfig(scheme+"://"+h+"/", c)
			if err == nil {
				ch <- res{conn, nil}
				return
			}
			last = err
		}
		ch <- res{nil, last}
	}()
	var conn *amqp.Connection
	select {
	case r := <-ch:
		if r.err != nil {
			if strings.Contains(r.err.Error(), "vhost") {
				return nil, fmt.Errorf("%w — the user may not have access to the virtual host %q", r.err, vhost)
			}
			return nil, r.err
		}
		conn = r.c
	case <-ctx.Done():
		go func() {
			if r := <-ch; r.c != nil {
				r.c.Close()
			}
		}()
		return nil, ctx.Err()
	}
	base := strings.TrimRight(strings.TrimSpace(q.Get("api")), "/")
	if base == "" {
		host, _, _ := net.SplitHostPort(hosts[0])
		port, sch := "15672", "http"
		if tc != nil {
			port, sch = "15671", "https"
		}
		if p := strings.TrimSpace(q.Get("apiPort")); p != "" {
			port = p
		}
		base = sch + "://" + net.JoinHostPort(host, port)
	}
	hc := &http.Client{Timeout: 30 * time.Second}
	if tc != nil {
		hc.Transport = &http.Transport{Proxy: http.ProxyFromEnvironment, TLSClientConfig: tc.Clone()}
	}
	r := &RabbitConn{conn: conn, vhost: vhost, api: &rabbitAPI{base: base, user: user, pass: pass, hc: hc}}
	pctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	if err := r.api.do(pctx, http.MethodGet, "/api/whoami", nil, nil); err != nil {
		r.apiErr = err.Error()
	}
	return r, nil
}

func (r *RabbitConn) Close() { _ = r.conn.Close() }

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []byte:
		return string(t)
	}
	return ""
}

// Info is the server it's connected to, and whether the management API answers.
func (r *RabbitConn) Info(ctx context.Context) (Info, error) {
	p := r.conn.Properties
	info := Info{Driver: RabbitMQ, Version: str(p["version"]), Cluster: str(p["cluster_name"]), Nodes: []Node{}, Management: r.api.base}
	if r.apiErr != "" {
		info.Management, info.ManagementError = "", r.apiErr
	}
	if a := r.conn.RemoteAddr(); a != nil {
		host, port, _ := net.SplitHostPort(a.String())
		n, _ := strconv.Atoi(port)
		info.Nodes = append(info.Nodes, Node{ID: str(p["cluster_name"]), Host: host, Port: n, Controller: true})
	}
	return info, nil
}

// text is a header or property value as text.
func text(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		s, _ := shown(t)
		return s
	case time.Time:
		return t.Format(time.RFC3339)
	case bool, int, int8, int16, int32, int64, uint8, uint16, uint32, uint64, float32, float64:
		return fmt.Sprint(t)
	}
	if b, err := json.Marshal(v); err == nil {
		return string(b)
	}
	return fmt.Sprint(v)
}

func headersOf(h map[string]any) []Header {
	keys := make([]string, 0, len(h))
	for k := range h {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []Header
	for _, k := range keys {
		out = append(out, Header{Key: k, Value: text(h[k])})
	}
	return out
}

// ---------- overview ----------

type rate struct {
	Rate float64 `json:"rate"`
}

type msgStats struct {
	Publish    rate `json:"publish_details"`
	DeliverGet rate `json:"deliver_get_details"`
	PublishIn  rate `json:"publish_in_details"`
	PublishOut rate `json:"publish_out_details"`
}

// RabbitNode is a node of the cluster (Uptime in ms; limits in bytes).
type RabbitNode struct {
	Name          string `json:"name"`
	Running       bool   `json:"running"`
	Type          string `json:"type,omitempty"`
	MemUsed       int64  `json:"memUsed"`
	MemLimit      int64  `json:"memLimit"`
	MemAlarm      bool   `json:"memAlarm,omitempty"`
	DiskFree      int64  `json:"diskFree"`
	DiskFreeLimit int64  `json:"diskFreeLimit"`
	DiskAlarm     bool   `json:"diskAlarm,omitempty"`
	FdUsed        int    `json:"fdUsed"`
	FdTotal       int    `json:"fdTotal"`
	Uptime        int64  `json:"uptime"`
}

// RabbitOverview is the broker at a glance (rates: messages a second).
type RabbitOverview struct {
	Version     string       `json:"version"`
	Erlang      string       `json:"erlang"`
	Cluster     string       `json:"cluster"`
	Node        string       `json:"node"`
	Messages    int64        `json:"messages"`
	Ready       int64        `json:"ready"`
	Unacked     int64        `json:"unacked"`
	Connections int          `json:"connections"`
	Channels    int          `json:"channels"`
	Exchanges   int          `json:"exchanges"`
	Queues      int          `json:"queues"`
	Consumers   int          `json:"consumers"`
	PublishRate float64      `json:"publishRate"`
	DeliverRate float64      `json:"deliverRate"`
	Vhosts      []string     `json:"vhosts"`
	Nodes       []RabbitNode `json:"nodes"`
}

func (r *RabbitConn) Overview(ctx context.Context) (RabbitOverview, error) {
	var o struct {
		Version string   `json:"rabbitmq_version"`
		Erlang  string   `json:"erlang_version"`
		Cluster string   `json:"cluster_name"`
		Node    string   `json:"node"`
		Stats   msgStats `json:"message_stats"`
		Totals  struct {
			Messages int64 `json:"messages"`
			Ready    int64 `json:"messages_ready"`
			Unacked  int64 `json:"messages_unacknowledged"`
		} `json:"queue_totals"`
		Objects struct {
			Connections, Channels, Exchanges, Queues, Consumers int
		} `json:"object_totals"`
	}
	if err := r.api.do(ctx, http.MethodGet, "/api/overview", nil, &o); err != nil {
		return RabbitOverview{}, err
	}
	out := RabbitOverview{
		Version: o.Version, Erlang: o.Erlang, Cluster: o.Cluster, Node: o.Node,
		Messages: o.Totals.Messages, Ready: o.Totals.Ready, Unacked: o.Totals.Unacked,
		Connections: o.Objects.Connections, Channels: o.Objects.Channels, Exchanges: o.Objects.Exchanges, Queues: o.Objects.Queues, Consumers: o.Objects.Consumers,
		PublishRate: o.Stats.Publish.Rate, DeliverRate: o.Stats.DeliverGet.Rate, Vhosts: []string{}, Nodes: []RabbitNode{},
	}
	var vhosts []struct{ Name string }
	if r.api.do(ctx, http.MethodGet, "/api/vhosts", nil, &vhosts) == nil {
		for _, v := range vhosts {
			out.Vhosts = append(out.Vhosts, v.Name)
		}
	}
	var nodes []struct {
		Name          string
		Running       bool
		Type          string
		MemUsed       int64 `json:"mem_used"`
		MemLimit      int64 `json:"mem_limit"`
		MemAlarm      bool  `json:"mem_alarm"`
		DiskFree      int64 `json:"disk_free"`
		DiskFreeLimit int64 `json:"disk_free_limit"`
		DiskAlarm     bool  `json:"disk_free_alarm"`
		FdUsed        int   `json:"fd_used"`
		FdTotal       int   `json:"fd_total"`
		Uptime        int64
	}
	if r.api.do(ctx, http.MethodGet, "/api/nodes", nil, &nodes) == nil { // needs the monitoring tag
		for _, n := range nodes {
			out.Nodes = append(out.Nodes, RabbitNode(n))
		}
	}
	return out, nil
}

// ---------- queues ----------

// RabbitQueue is a queue of the vhost (rates: messages a second).
type RabbitQueue struct {
	Name        string         `json:"name"`
	Type        string         `json:"type"` // classic | quorum | stream
	State       string         `json:"state,omitempty"`
	Node        string         `json:"node,omitempty"`
	Durable     bool           `json:"durable"`
	AutoDelete  bool           `json:"autoDelete,omitempty"`
	Exclusive   bool           `json:"exclusive,omitempty"`
	Messages    int64          `json:"messages"`
	Ready       int64          `json:"ready"`
	Unacked     int64          `json:"unacked"`
	Consumers   int            `json:"consumers"`
	Memory      int64          `json:"memory"`
	PublishRate float64        `json:"publishRate"`
	DeliverRate float64        `json:"deliverRate"`
	Args        map[string]any `json:"args,omitempty"`
	IdleSince   string         `json:"idleSince,omitempty"`
}

type mgmtQueue struct {
	Name       string
	Type       string
	State      string
	Node       string
	Durable    bool
	AutoDelete bool  `json:"auto_delete"`
	Exclusive  bool  `json:"exclusive"`
	Messages   int64 `json:"messages"`
	Ready      int64 `json:"messages_ready"`
	Unacked    int64 `json:"messages_unacknowledged"`
	Consumers  int
	Memory     int64
	Stats      msgStats       `json:"message_stats"`
	Args       map[string]any `json:"arguments"`
	IdleSince  string         `json:"idle_since"`
}

func (m mgmtQueue) out() RabbitQueue {
	t := m.Type
	if t == "" {
		t = "classic"
	}
	return RabbitQueue{
		Name: m.Name, Type: t, State: m.State, Node: m.Node, Durable: m.Durable, AutoDelete: m.AutoDelete, Exclusive: m.Exclusive,
		Messages: m.Messages, Ready: m.Ready, Unacked: m.Unacked, Consumers: m.Consumers, Memory: m.Memory,
		PublishRate: m.Stats.Publish.Rate, DeliverRate: m.Stats.DeliverGet.Rate, Args: m.Args, IdleSince: m.IdleSince,
	}
}

func (r *RabbitConn) Queues(ctx context.Context) ([]RabbitQueue, error) {
	var list []mgmtQueue
	if err := r.api.do(ctx, http.MethodGet, "/api/queues/"+r.v(), nil, &list); err != nil {
		return nil, err
	}
	out := make([]RabbitQueue, 0, len(list))
	for _, q := range list {
		out = append(out, q.out())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// RabbitBinding is a route from an exchange to a queue or another exchange.
type RabbitBinding struct {
	Source          string         `json:"source"`
	Destination     string         `json:"destination"`
	DestinationType string         `json:"destinationType"` // queue | exchange
	RoutingKey      string         `json:"routingKey"`
	PropertiesKey   string         `json:"propertiesKey"`
	Args            map[string]any `json:"args,omitempty"`
}

type mgmtBinding struct {
	Source          string
	Destination     string
	DestinationType string         `json:"destination_type"`
	RoutingKey      string         `json:"routing_key"`
	PropertiesKey   string         `json:"properties_key"`
	Args            map[string]any `json:"arguments"`
}

func (r *RabbitConn) bindings(ctx context.Context, path string) ([]RabbitBinding, error) {
	var list []mgmtBinding
	if err := r.api.do(ctx, http.MethodGet, path, nil, &list); err != nil {
		return nil, err
	}
	out := make([]RabbitBinding, 0, len(list))
	for _, b := range list {
		out = append(out, RabbitBinding(b))
	}
	return out, nil
}

// RabbitConsumer is a consumer of a queue.
type RabbitConsumer struct {
	Tag         string `json:"tag"`
	Channel     string `json:"channel"`
	Connection  string `json:"connection"`
	Peer        string `json:"peer"`
	AckRequired bool   `json:"ackRequired"`
	Prefetch    int    `json:"prefetch"`
}

// RabbitQueueInfo is a queue with its bindings and consumers.
type RabbitQueueInfo struct {
	Queue     RabbitQueue      `json:"queue"`
	Bindings  []RabbitBinding  `json:"bindings"`
	Consumers []RabbitConsumer `json:"consumers"`
}

func (r *RabbitConn) Queue(ctx context.Context, name string) (RabbitQueueInfo, error) {
	var q mgmtQueue
	if err := r.api.do(ctx, http.MethodGet, "/api/queues/"+r.v()+"/"+esc(name), nil, &q); err != nil {
		return RabbitQueueInfo{}, err
	}
	info := RabbitQueueInfo{Queue: q.out(), Bindings: []RabbitBinding{}, Consumers: []RabbitConsumer{}}
	if b, err := r.bindings(ctx, "/api/queues/"+r.v()+"/"+esc(name)+"/bindings"); err == nil {
		info.Bindings = b
	}
	var cons []struct {
		Tag         string `json:"consumer_tag"`
		AckRequired bool   `json:"ack_required"`
		Prefetch    int    `json:"prefetch_count"`
		Queue       struct{ Name string } `json:"queue"`
		Channel     struct {
			Name           string
			ConnectionName string `json:"connection_name"`
			PeerHost       string `json:"peer_host"`
			PeerPort       int    `json:"peer_port"`
		} `json:"channel_details"`
	}
	if r.api.do(ctx, http.MethodGet, "/api/consumers/"+r.v(), nil, &cons) == nil {
		for _, c := range cons {
			if c.Queue.Name != name {
				continue
			}
			peer := c.Channel.PeerHost
			if c.Channel.PeerPort > 0 {
				peer = net.JoinHostPort(peer, strconv.Itoa(c.Channel.PeerPort))
			}
			info.Consumers = append(info.Consumers, RabbitConsumer{Tag: c.Tag, Channel: c.Channel.Name, Connection: c.Channel.ConnectionName, Peer: peer, AckRequired: c.AckRequired, Prefetch: c.Prefetch})
		}
	}
	return info, nil
}

// RabbitQueueReq makes a queue. MessageTTL in ms, MaxLength in messages (0: none).
type RabbitQueueReq struct {
	Name               string `json:"name"`
	Type               string `json:"type"` // classic | quorum | stream
	Durable            bool   `json:"durable"`
	AutoDelete         bool   `json:"autoDelete,omitempty"`
	MessageTTL         int64  `json:"messageTtl,omitempty"`
	MaxLength          int64  `json:"maxLength,omitempty"`
	DeadLetterExchange string `json:"deadLetterExchange,omitempty"`
	DeadLetterKey      string `json:"deadLetterKey,omitempty"`
}

func (r *RabbitConn) SaveQueue(ctx context.Context, q RabbitQueueReq) error {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return errors.New("name the queue")
	}
	args := map[string]any{}
	replicated := q.Type == "quorum" || q.Type == "stream"
	if replicated {
		args["x-queue-type"] = q.Type
	}
	if q.MessageTTL > 0 {
		args["x-message-ttl"] = q.MessageTTL
	}
	if q.MaxLength > 0 {
		args["x-max-length"] = q.MaxLength
	}
	if dlx := strings.TrimSpace(q.DeadLetterExchange); dlx != "" {
		args["x-dead-letter-exchange"] = dlx
		if k := strings.TrimSpace(q.DeadLetterKey); k != "" {
			args["x-dead-letter-routing-key"] = k
		}
	}
	body := map[string]any{"durable": q.Durable || replicated, "auto_delete": q.AutoDelete && !replicated, "arguments": args}
	return r.api.do(ctx, http.MethodPut, "/api/queues/"+r.v()+"/"+esc(name), body, nil)
}

func (r *RabbitConn) DeleteQueue(ctx context.Context, name string) error {
	return r.api.do(ctx, http.MethodDelete, "/api/queues/"+r.v()+"/"+esc(name), nil, nil)
}

// PurgeQueue deletes the messages ready in a queue (unacknowledged ones stay).
func (r *RabbitConn) PurgeQueue(ctx context.Context, name string) error {
	return r.api.do(ctx, http.MethodDelete, "/api/queues/"+r.v()+"/"+esc(name)+"/contents", nil, nil)
}

// RabbitGetReq takes messages from the front of a queue: Remove false puts
// them back (marked redelivered), true acknowledges them — they're gone.
type RabbitGetReq struct {
	Queue  string `json:"queue"`
	Count  int    `json:"count"`
	Remove bool   `json:"remove,omitempty"`
}

// propsOf is a message's headers, its other properties as text, and its
// timestamp (unix ms; 0: none).
func propsOf(p map[string]any) ([]Header, map[string]string, int64) {
	var hdrs []Header
	var at int64
	props := map[string]string{}
	for k, v := range p {
		switch k {
		case "headers":
			if h, ok := v.(map[string]any); ok {
				hdrs = headersOf(h)
			}
		case "timestamp":
			if f, ok := v.(float64); ok {
				at = int64(f) * 1000
			}
		default:
			if s := text(v); s != "" {
				props[k] = s
			}
		}
	}
	return hdrs, props, at
}

func (r *RabbitConn) Get(ctx context.Context, q RabbitGetReq) (ReadRes, error) {
	count := q.Count
	if count <= 0 {
		count = 50
	}
	count = min(count, 1000)
	ack := "ack_requeue_true"
	if q.Remove {
		ack = "ack_requeue_false"
	}
	var msgs []struct {
		Payload     string
		Encoding    string `json:"payload_encoding"`
		Bytes       int    `json:"payload_bytes"`
		Redelivered bool
		Exchange    string
		RoutingKey  string         `json:"routing_key"`
		Properties  map[string]any `json:"properties"`
	}
	body := map[string]any{"count": count, "ackmode": ack, "encoding": "auto", "truncate": maxValue}
	if err := r.api.do(ctx, http.MethodPost, "/api/queues/"+r.v()+"/"+esc(q.Queue)+"/get", body, &msgs); err != nil {
		return ReadRes{}, err
	}
	res := ReadRes{Messages: []Message{}}
	for i, m := range msgs {
		data := []byte(m.Payload)
		if m.Encoding == "base64" {
			if b, err := base64.StdEncoding.DecodeString(m.Payload); err == nil {
				data = b
			}
		}
		out := Message{Seq: int64(i + 1), Topic: m.RoutingKey, Exchange: m.Exchange, Offset: int64(i + 1), Size: m.Bytes, Redelivered: m.Redelivered}
		out.Value, out.ValueBin, out.Cut = value(data)
		if m.Bytes > len(data) {
			out.Cut = true
		}
		out.Headers, out.Props, out.At = propsOf(m.Properties)
		res.Messages = append(res.Messages, out)
	}
	return res, nil
}

// ---------- exchanges and bindings ----------

// RabbitExchange is an exchange of the vhost ("": the default exchange).
type RabbitExchange struct {
	Name           string         `json:"name"`
	Type           string         `json:"type"`
	Durable        bool           `json:"durable"`
	AutoDelete     bool           `json:"autoDelete,omitempty"`
	Internal       bool           `json:"internal,omitempty"`
	Args           map[string]any `json:"args,omitempty"`
	PublishInRate  float64        `json:"publishInRate"`
	PublishOutRate float64        `json:"publishOutRate"`
}

type mgmtExchange struct {
	Name       string
	Type       string
	Durable    bool
	AutoDelete bool           `json:"auto_delete"`
	Internal   bool           `json:"internal"`
	Args       map[string]any `json:"arguments"`
	Stats      msgStats       `json:"message_stats"`
}

func (m mgmtExchange) out() RabbitExchange {
	return RabbitExchange{Name: m.Name, Type: m.Type, Durable: m.Durable, AutoDelete: m.AutoDelete, Internal: m.Internal, Args: m.Args, PublishInRate: m.Stats.PublishIn.Rate, PublishOutRate: m.Stats.PublishOut.Rate}
}

func (r *RabbitConn) Exchanges(ctx context.Context) ([]RabbitExchange, error) {
	var list []mgmtExchange
	if err := r.api.do(ctx, http.MethodGet, "/api/exchanges/"+r.v(), nil, &list); err != nil {
		return nil, err
	}
	out := make([]RabbitExchange, 0, len(list))
	for _, e := range list {
		out = append(out, e.out())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// RabbitExchangeInfo is an exchange with where it routes to (Bindings) and
// the exchanges that route to it (Incoming).
type RabbitExchangeInfo struct {
	Exchange RabbitExchange  `json:"exchange"`
	Bindings []RabbitBinding `json:"bindings"`
	Incoming []RabbitBinding `json:"incoming"`
}

func (r *RabbitConn) Exchange(ctx context.Context, name string) (RabbitExchangeInfo, error) {
	var e mgmtExchange
	p := "/api/exchanges/" + r.v() + "/" + exName(name)
	if err := r.api.do(ctx, http.MethodGet, p, nil, &e); err != nil {
		return RabbitExchangeInfo{}, err
	}
	info := RabbitExchangeInfo{Exchange: e.out(), Bindings: []RabbitBinding{}, Incoming: []RabbitBinding{}}
	if name != "" {
		if b, err := r.bindings(ctx, p+"/bindings/source"); err == nil {
			info.Bindings = b
		}
		if b, err := r.bindings(ctx, p+"/bindings/destination"); err == nil {
			info.Incoming = b
		}
	}
	return info, nil
}

// RabbitExchangeReq makes an exchange.
type RabbitExchangeReq struct {
	Name       string `json:"name"`
	Type       string `json:"type"` // direct | fanout | topic | headers
	Durable    bool   `json:"durable"`
	AutoDelete bool   `json:"autoDelete,omitempty"`
	Internal   bool   `json:"internal,omitempty"`
}

func (r *RabbitConn) SaveExchange(ctx context.Context, q RabbitExchangeReq) error {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		return errors.New("name the exchange")
	}
	t := q.Type
	if t == "" {
		t = "direct"
	}
	body := map[string]any{"type": t, "durable": q.Durable, "auto_delete": q.AutoDelete, "internal": q.Internal, "arguments": map[string]any{}}
	return r.api.do(ctx, http.MethodPut, "/api/exchanges/"+r.v()+"/"+esc(name), body, nil)
}

func (r *RabbitConn) DeleteExchange(ctx context.Context, name string) error {
	return r.api.do(ctx, http.MethodDelete, "/api/exchanges/"+r.v()+"/"+esc(name), nil, nil)
}

// bindingPath is the API path of the bindings from source to destination.
func (r *RabbitConn) bindingPath(b RabbitBinding) string {
	kind := "q"
	if b.DestinationType == "exchange" {
		kind = "e"
	}
	return "/api/bindings/" + r.v() + "/e/" + esc(b.Source) + "/" + kind + "/" + esc(b.Destination)
}

// Bind routes Source's messages with RoutingKey to Destination (a queue or an exchange).
func (r *RabbitConn) Bind(ctx context.Context, b RabbitBinding) error {
	if strings.TrimSpace(b.Source) == "" {
		return errors.New("choose the exchange to bind from — the default exchange routes by queue name and takes no bindings")
	}
	if strings.TrimSpace(b.Destination) == "" {
		return errors.New("choose where it goes")
	}
	return r.api.do(ctx, http.MethodPost, r.bindingPath(b), map[string]any{"routing_key": b.RoutingKey, "arguments": map[string]any{}}, nil)
}

func (r *RabbitConn) Unbind(ctx context.Context, b RabbitBinding) error {
	key := b.PropertiesKey
	if key == "" {
		key = "~" // a binding without a routing key or arguments
	}
	return r.api.do(ctx, http.MethodDelete, r.bindingPath(b)+"/"+esc(key), nil, nil)
}

// ---------- connections ----------

// RabbitConnection is a client connected to the broker (rates: bytes a second).
type RabbitConnection struct {
	Name        string  `json:"name"`
	User        string  `json:"user"`
	Vhost       string  `json:"vhost"`
	Peer        string  `json:"peer"`
	Client      string  `json:"client,omitempty"`
	State       string  `json:"state,omitempty"`
	Channels    int     `json:"channels"`
	TLS         bool    `json:"tls,omitempty"`
	RecvRate    float64 `json:"recvRate"`
	SendRate    float64 `json:"sendRate"`
	ConnectedAt int64   `json:"connectedAt,omitempty"`
}

func (r *RabbitConn) Connections(ctx context.Context) ([]RabbitConnection, error) {
	var list []struct {
		Name        string
		User        string
		Vhost       string
		PeerHost    string         `json:"peer_host"`
		PeerPort    int            `json:"peer_port"`
		State       string         `json:"state"`
		Channels    int            `json:"channels"`
		SSL         bool           `json:"ssl"`
		ConnectedAt int64          `json:"connected_at"`
		Client      map[string]any `json:"client_properties"`
		Recv        rate           `json:"recv_oct_details"`
		Send        rate           `json:"send_oct_details"`
	}
	if err := r.api.do(ctx, http.MethodGet, "/api/connections", nil, &list); err != nil {
		return nil, err
	}
	out := make([]RabbitConnection, 0, len(list))
	for _, c := range list {
		client := str(c.Client["connection_name"])
		if client == "" {
			client = strings.TrimSpace(str(c.Client["product"]) + " " + str(c.Client["version"]))
		}
		peer := c.PeerHost
		if c.PeerPort > 0 {
			peer = net.JoinHostPort(c.PeerHost, strconv.Itoa(c.PeerPort))
		}
		out = append(out, RabbitConnection{Name: c.Name, User: c.User, Vhost: c.Vhost, Peer: peer, Client: client, State: c.State, Channels: c.Channels, TLS: c.SSL, RecvRate: c.Recv.Rate, SendRate: c.Send.Rate, ConnectedAt: c.ConnectedAt})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ConnectedAt > out[j].ConnectedAt })
	return out, nil
}

// CloseConnection closes a client's connection (it may reconnect).
func (r *RabbitConn) CloseConnection(ctx context.Context, name string) error {
	return r.api.do(ctx, http.MethodDelete, "/api/connections/"+esc(name), nil, nil)
}

// ---------- publish, tail ----------

// RabbitPublishReq is a message to publish to an exchange ("": the default
// one, where the routing key is a queue's name).
type RabbitPublishReq struct {
	Exchange      string   `json:"exchange"`
	RoutingKey    string   `json:"routingKey"`
	Value         string   `json:"value"`
	ValueBin      bool     `json:"valueBin,omitempty"`
	Headers       []Header `json:"headers,omitempty"`
	ContentType   string   `json:"contentType,omitempty"`
	Persistent    bool     `json:"persistent,omitempty"`
	MessageID     string   `json:"messageId,omitempty"`
	CorrelationID string   `json:"correlationId,omitempty"`
	ReplyTo       string   `json:"replyTo,omitempty"`
	Expiration    string   `json:"expiration,omitempty"` // ms
	Type          string   `json:"type,omitempty"`
	Priority      uint8    `json:"priority,omitempty"`
}

// Publish sends one message with a publisher confirm, as mandatory: one no
// queue gets is an error.
func (r *RabbitConn) Publish(ctx context.Context, q RabbitPublishReq) (Message, error) {
	ch, err := r.conn.Channel()
	if err != nil {
		return Message{}, err
	}
	defer ch.Close()
	if err := ch.Confirm(false); err != nil {
		return Message{}, err
	}
	returns := ch.NotifyReturn(make(chan amqp.Return, 1))
	closed := ch.NotifyClose(make(chan *amqp.Error, 1))
	pub := amqp.Publishing{
		ContentType: q.ContentType, MessageId: q.MessageID, CorrelationId: q.CorrelationID, ReplyTo: q.ReplyTo,
		Expiration: q.Expiration, Type: q.Type, Priority: q.Priority, Timestamp: time.Now(), Body: bytesOf(q.Value, q.ValueBin),
	}
	if q.Persistent {
		pub.DeliveryMode = amqp.Persistent
	}
	if len(q.Headers) > 0 {
		pub.Headers = amqp.Table{}
		for _, h := range q.Headers {
			if k := strings.TrimSpace(h.Key); k != "" {
				pub.Headers[k] = string(bytesOf(h.Value, h.Bin))
			}
		}
	}
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dc, err := ch.PublishWithDeferredConfirmWithContext(pctx, q.Exchange, q.RoutingKey, true, false, pub)
	if err != nil {
		return Message{}, err
	}
	select {
	case <-dc.Done():
	case e := <-closed: // the exchange doesn't exist, the user may not write to it…
		if e != nil {
			return Message{}, errors.New(e.Reason)
		}
		return Message{}, errors.New("the channel closed before the broker confirmed the message")
	case <-pctx.Done():
		return Message{}, errors.New("the broker didn't confirm the message in 15 s")
	}
	if !dc.Acked() {
		return Message{}, errors.New("the broker refused the message (nack)")
	}
	select {
	case ret := <-returns:
		to := q.Exchange
		if to == "" {
			to = "the default exchange"
		}
		return Message{}, fmt.Errorf("nothing is bound to %s with routing key %q — no queue got the message (%s)", to, q.RoutingKey, ret.ReplyText)
	default:
	}
	m := Message{At: pub.Timestamp.UnixMilli(), Topic: q.RoutingKey, Exchange: q.Exchange, Size: len(pub.Body), Props: map[string]string{}}
	m.Value, m.ValueBin, m.Cut = value(pub.Body)
	m.Headers = headersOf(map[string]any(pub.Headers))
	return m, nil
}

func rabbitDelivery(d amqp.Delivery) Message {
	m := Message{At: d.Timestamp.UnixMilli(), Topic: d.RoutingKey, Exchange: d.Exchange, Offset: int64(d.DeliveryTag), Size: len(d.Body), Redelivered: d.Redelivered}
	if d.Timestamp.IsZero() {
		m.At = time.Now().UnixMilli()
	}
	m.Value, m.ValueBin, m.Cut = value(d.Body)
	m.Headers = headersOf(map[string]any(d.Headers))
	props := map[string]string{
		"content_type": d.ContentType, "content_encoding": d.ContentEncoding, "message_id": d.MessageId, "correlation_id": d.CorrelationId,
		"reply_to": d.ReplyTo, "expiration": d.Expiration, "type": d.Type, "user_id": d.UserId, "app_id": d.AppId,
	}
	if d.DeliveryMode > 0 {
		props["delivery_mode"] = strconv.Itoa(int(d.DeliveryMode))
	}
	if d.Priority > 0 {
		props["priority"] = strconv.Itoa(int(d.Priority))
	}
	for k, v := range props {
		if v == "" {
			delete(props, k)
		}
	}
	if len(props) > 0 {
		m.Props = props
	}
	return m
}

// Tail listens to an exchange without taking anyone's messages: a queue of
// its own (exclusive, deleted with it) bound with each key (none: "#",
// everything on a topic exchange). args: the exchange, then the keys.
func (r *RabbitConn) Tail(args []string) (*Tail, error) {
	list := subjectsOf(args)
	if len(list) == 0 {
		return nil, errors.New("choose the exchange to listen to")
	}
	exchange, keys := list[0], list[1:]
	if len(keys) == 0 {
		keys = []string{"#"}
	}
	ch, err := r.conn.Channel()
	if err != nil {
		return nil, err
	}
	q, err := ch.QueueDeclare("", false, true, true, false, nil)
	if err != nil {
		_ = ch.Close()
		return nil, err
	}
	for _, k := range keys {
		if err := ch.QueueBind(q.Name, k, exchange, false, nil); err != nil {
			_ = ch.Close()
			return nil, fmt.Errorf("binding to %s: %w", exchange, err)
		}
	}
	deliveries, err := ch.Consume(q.Name, "melaio-tail", true, true, false, false, nil)
	if err != nil {
		_ = ch.Close()
		return nil, err
	}
	t := &Tail{stop: func() { _ = ch.Close() }}
	closed := ch.NotifyClose(make(chan *amqp.Error, 1))
	go func() {
		for d := range deliveries {
			t.add(rabbitDelivery(d))
		}
		var why error
		if e, ok := <-closed; ok && e != nil {
			why = errors.New(e.Reason)
		}
		t.end(why)
	}()
	return t, nil
}
