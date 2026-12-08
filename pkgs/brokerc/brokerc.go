// Package brokerc is the Brokers tool's clients for message brokers: Kafka
// (franz-go) now, NATS and RabbitMQ next. What every broker shares — how a
// connection is described, a message, a live tail — is in this file; each
// broker's browser and admin calls are in a file of its own.
package brokerc

import (
	"crypto/tls"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// Brokers (a connection's Driver).
const (
	Kafka    = "kafka"
	NATS     = "nats"
	RabbitMQ = "rabbitmq"
)

// Spec describes a connection. Host: one host, or several (host or
// host:port) joined by commas — Kafka's seed brokers. Params: name=value
// joined by & — tls=true, insecure=true (the certificate isn't checked),
// servername=… (the name it's for); Kafka: sasl=plain|scram-sha-256|scram-sha-512|
// oauthbearer|aws_msk_iam (plain when there's a user and no sasl), aws.session=…
// (AWS_MSK_IAM's session token), and the services that go with the cluster
// (services.go).
type Spec struct {
	Driver   string
	Host     string
	Port     int
	User     string
	Password string
	Params   string
	Vhost    string // RabbitMQ: the virtual host ("": /)
}

// DefaultPort is the port a broker listens on when the connection names none.
func DefaultPort(driver string) int {
	switch driver {
	case Kafka:
		return 9092
	case NATS:
		return 4222
	case RabbitMQ:
		return 5672
	}
	return 0
}

// hosts is the connection's host:port list (localhost when it names none).
func (s Spec) hosts() []string {
	port := s.Port
	if port == 0 {
		port = DefaultPort(s.Driver)
	}
	var out []string
	for _, h := range strings.Split(s.Host, ",") {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(h); err != nil {
			h = net.JoinHostPort(strings.Trim(h, "[]"), strconv.Itoa(port))
		}
		out = append(out, h)
	}
	if len(out) == 0 {
		out = []string{net.JoinHostPort("localhost", strconv.Itoa(port))}
	}
	return out
}

func (s Spec) params() (url.Values, error) {
	q, err := url.ParseQuery(s.Params)
	if err != nil {
		return nil, fmt.Errorf("the connection parameters: %w", err)
	}
	return q, nil
}

func on(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on", "require", "required":
		return true
	}
	return false
}

// tlsConfig is the TLS the parameters ask for (nil: none). host "" leaves
// the name to check to the client (each broker's own).
func tlsConfig(q url.Values, host string) *tls.Config {
	if !on(q.Get("tls")) && !on(q.Get("ssl")) {
		return nil
	}
	name := q.Get("servername")
	if name == "" {
		name = host
	}
	return &tls.Config{ServerName: name, InsecureSkipVerify: on(q.Get("insecure"))} //nolint:gosec // only with insecure=true
}

// Info is what a connection reached.
type Info struct {
	Driver  string `json:"driver"`
	Version string `json:"version,omitempty"`
	Cluster string `json:"cluster,omitempty"`
	Nodes   []Node `json:"nodes"`
	// JetStream: the NATS account has JetStream (streams, consumers, key-value).
	JetStream bool `json:"jetstream,omitempty"`
	// RabbitMQ: the management API's address ("": it doesn't answer — ManagementError says why).
	Management      string `json:"management,omitempty"`
	ManagementError string `json:"managementError,omitempty"`

	// Test connection of a Kafka connection that names services (TestKafka):
	// why the brokers didn't answer, and how each service did.
	BrokerError string         `json:"brokerError,omitempty"`
	Services    []ServiceCheck `json:"services,omitempty"`
}

// Node is a server of the cluster.
type Node struct {
	ID         string `json:"id"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	Rack       string `json:"rack,omitempty"`
	Controller bool   `json:"controller,omitempty"`
}

// Header is a message header. Bin: Value is escaped (see Unescape).
type Header struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	Bin   bool   `json:"bin,omitempty"`
}

// Message is one read, heard by a tail, or just published. Key and Value
// that aren't UTF-8 come escaped (KeyBin, ValueBin); a long Value is cut.
type Message struct {
	Seq       int64    `json:"seq"`
	At        int64    `json:"at"`    // unix ms (the broker's timestamp)
	Topic     string   `json:"topic"` // Kafka topic (NATS subject, RabbitMQ queue next)
	Partition int32    `json:"partition"`
	Offset    int64    `json:"offset"`
	Key       string   `json:"key,omitempty"`
	KeyBin    bool     `json:"keyBin,omitempty"`
	Value     string   `json:"value"`
	ValueBin  bool     `json:"valueBin,omitempty"`
	Size      int      `json:"size"`          // the value's bytes
	Cut       bool     `json:"cut,omitempty"` // Value is its first maxValue bytes
	Headers   []Header `json:"headers,omitempty"`
	Reply     string   `json:"reply,omitempty"`  // NATS: the subject it asks to be answered on
	Stream    string   `json:"stream,omitempty"` // NATS JetStream: the stream it was stored in (Offset: its sequence)
	// RabbitMQ: the exchange it was published to (Topic: its routing key), whether it was
	// delivered before, and its AMQP properties (content_type, message_id…).
	Exchange    string            `json:"exchange,omitempty"`
	Redelivered bool              `json:"redelivered,omitempty"`
	Props       map[string]string `json:"props,omitempty"`

	// Kafka (US-P111.2.2): what the key and value were read as, the registry
	// schema they were written with, why one couldn't be read as asked (it is
	// then in hex), and whether a masking rule hid part of them.
	KeyFormat   string     `json:"keyFormat,omitempty"`
	KeySchema   *SchemaUse `json:"keySchema,omitempty"`
	KeyError    string     `json:"keyError,omitempty"`
	ValueFormat string     `json:"valueFormat,omitempty"`
	ValueSchema *SchemaUse `json:"valueSchema,omitempty"`
	ValueError  string     `json:"valueError,omitempty"`
	Masked      bool       `json:"masked,omitempty"`
}

// maxValue is the most of a message's value that comes to the UI.
const maxValue = 256 << 10

// shown is b as text: itself when it's UTF-8, else with the bytes that
// aren't written \xNN (and \ as \\) — and true.
func shown(b []byte) (string, bool) {
	if utf8.Valid(b) {
		return string(b), false
	}
	var sb strings.Builder
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		switch {
		case r == utf8.RuneError && n == 1:
			fmt.Fprintf(&sb, `\x%02x`, b[i])
		case r == '\\':
			sb.WriteString(`\\`)
		default:
			sb.Write(b[i : i+n])
		}
		i += n
	}
	return sb.String(), true
}

// value is a message's value as text (see shown), cut to maxValue at a rune's start.
func value(b []byte) (text string, bin, cut bool) {
	if len(b) > maxValue {
		n := maxValue
		for n > maxValue-utf8.UTFMax && !utf8.RuneStart(b[n]) {
			n--
		}
		b, cut = b[:n], true
	}
	text, bin = shown(b)
	return text, bin, cut
}

// Unescape is the bytes an escaped text stands for (\xNN, \\).
func Unescape(s string) []byte {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			if s[i+1] == '\\' {
				b = append(b, '\\')
				i++
				continue
			}
			if s[i+1] == 'x' && i+4 <= len(s) {
				if n, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
					b = append(b, byte(n))
					i += 3
					continue
				}
			}
		}
		b = append(b, s[i])
	}
	return b
}

func bytesOf(s string, escaped bool) []byte {
	if escaped {
		return Unescape(s)
	}
	return []byte(s)
}

// keepMessages is the most a tail keeps for the UI to pick up.
const keepMessages = 5000

// Tail is a live listener: what arrives on its topics from the moment it
// started, kept for the UI to pick up.
type Tail struct {
	mu   sync.Mutex
	msgs []Message
	seq  int64
	err  string
	done bool
	stop func()

	// A filtered scan (kafka_scan.go) is kept as a Tail too, so the UI polls
	// both the same way: its counts, and when it began.
	scan  *ScanStats
	began time.Time
}

func (t *Tail) add(m Message) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seq++
	m.Seq = t.seq
	t.msgs = append(t.msgs, m)
	if len(t.msgs) > keepMessages {
		t.msgs = append([]Message(nil), t.msgs[len(t.msgs)-keepMessages/2:]...)
	}
}

// warn notes a problem it goes on through (a partition it can't read for now).
func (t *Tail) warn(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.done {
		t.err = err.Error()
	}
}

// end: it stopped listening (err: why; nil: it was closed).
func (t *Tail) end(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.done {
		t.done = true
		if err != nil {
			t.err = err.Error()
		}
	}
}

// Since is what it heard after seq (oldest first), the last problem it
// had, and whether it stopped listening.
func (t *Tail) Since(seq int64) ([]Message, string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	i := len(t.msgs)
	for i > 0 && t.msgs[i-1].Seq > seq {
		i--
	}
	return append([]Message(nil), t.msgs[i:]...), t.err, t.done
}

// Close stops listening.
func (t *Tail) Close() {
	t.mu.Lock()
	t.done = true
	t.mu.Unlock()
	t.stop()
}
