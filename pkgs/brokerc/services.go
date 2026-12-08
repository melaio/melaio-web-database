package brokerc

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The services that go with a Kafka cluster (US-P111.1.1). Each is an HTTP
// API the connection's parameters name, next to sasl= and tls=:
//
//	sr.*         Schema Registry
//	connect.N.*  Kafka Connect, one N (1, 2…) per Connect cluster, with a .name
//	ksql.*       ksqlDB
//	rpadmin.*    Redpanda Admin API
//	prom.*       Prometheus
//
// each with .url, .auth (basic or bearer), .user, .password, .token and .ca
// (a PEM certificate the service's own is checked against).
const (
	SchemaRegistry = "schema-registry"
	KafkaConnect   = "connect"
	KsqlDB         = "ksqldb"
	RedpandaAdmin  = "redpanda-admin"
	Prometheus     = "prometheus"
)

var serviceNames = map[string]string{
	SchemaRegistry: "Schema Registry",
	KafkaConnect:   "Kafka Connect",
	KsqlDB:         "ksqlDB",
	RedpandaAdmin:  "Redpanda Admin API",
	Prometheus:     "Prometheus",
}

// probePaths is what Test connection asks each service: a call its auth guards.
var probePaths = map[string]string{
	SchemaRegistry: "/subjects",
	KafkaConnect:   "/connectors",
	KsqlDB:         "/info",
	RedpandaAdmin:  "/v1/brokers",
	Prometheus:     "/api/v1/status/buildinfo",
}

// serviceTimeout bounds every call to a service (NFR-P111.3).
var serviceTimeout = 20 * time.Second

// Service is one service of a connection.
type Service struct {
	Kind     string
	Name     string // Kafka Connect: the cluster's name
	URL      string
	Auth     string // "" | basic | bearer
	User     string
	Password string
	Token    string
	CA       string
}

// Services lists the services the parameters name (those with a URL):
// Schema Registry, the Kafka Connect clusters by N, ksqlDB, Redpanda Admin,
// Prometheus.
func (s Spec) Services() ([]Service, error) {
	q, err := s.params()
	if err != nil {
		return nil, err
	}
	var out []Service
	add := func(prefix, kind string) {
		if sv, ok := serviceAt(q, prefix, kind); ok {
			out = append(out, sv)
		}
	}
	add("sr", SchemaRegistry)
	for _, n := range connectNumbers(q) {
		add("connect."+strconv.Itoa(n), KafkaConnect)
	}
	add("ksql", KsqlDB)
	add("rpadmin", RedpandaAdmin)
	add("prom", Prometheus)
	return out, nil
}

func serviceAt(q url.Values, prefix, kind string) (Service, bool) {
	sv := Service{
		Kind: kind, Name: strings.TrimSpace(q.Get(prefix + ".name")), URL: strings.TrimSpace(q.Get(prefix + ".url")),
		Auth: strings.TrimSpace(q.Get(prefix + ".auth")), User: q.Get(prefix + ".user"),
		Password: q.Get(prefix + ".password"), Token: q.Get(prefix + ".token"), CA: q.Get(prefix + ".ca"),
	}
	return sv, sv.URL != ""
}

// connectNumbers is the N of every connect.N.url, in order.
func connectNumbers(q url.Values) []int {
	var ns []int
	for k := range q {
		rest, ok := strings.CutPrefix(k, "connect.")
		if !ok {
			continue
		}
		n, field, _ := strings.Cut(rest, ".")
		if i, err := strconv.Atoi(n); err == nil && field == "url" {
			ns = append(ns, i)
		}
	}
	sort.Ints(ns)
	return ns
}

// secretParam reports whether a parameter holds a secret: a service's
// password or token, or aws.session (AWS_MSK_IAM's session token).
func secretParam(key string) bool {
	i := strings.LastIndexByte(key, '.')
	if i < 0 {
		return false
	}
	switch key[i+1:] {
	case "password", "token", "session":
		return true
	}
	return false
}

// RedactParams is params as a list of connections shows them (NFR-P111.4):
// each secret that has a value is there, empty — one is saved. Parameters it
// can't read come out empty, in case they hold one.
func RedactParams(params string) string {
	q, err := url.ParseQuery(params)
	if err != nil {
		return ""
	}
	found := false
	for k, v := range q {
		if secretParam(k) && strings.Join(v, "") != "" {
			q[k] = []string{""}
			found = true
		}
	}
	if !found {
		return params
	}
	return q.Encode()
}

// KeepSecrets is a connection's new parameters with the saved secrets they
// name empty: a form sends back what RedactParams showed it, so an empty
// secret keeps the saved one (like an empty profile password), a typed one
// replaces it, and one left out is gone. A secret stays only with the same
// service URL (aws.session: the same sasl), never moving to another service.
func KeepSecrets(params, old string) string {
	q, err := url.ParseQuery(params)
	if err != nil {
		return params
	}
	o, err := url.ParseQuery(old)
	if err != nil {
		o = url.Values{}
	}
	changed := false
	for k, v := range q {
		if !secretParam(k) || strings.Join(v, "") != "" {
			continue
		}
		changed = true
		owner := k[:strings.LastIndexByte(k, '.')]
		same := q.Get(owner+".url") != "" && q.Get(owner+".url") == o.Get(owner+".url")
		if owner == "aws" {
			same = q.Get("sasl") == o.Get("sasl")
		}
		if saved := o.Get(k); same && saved != "" {
			q.Set(k, saved)
		} else {
			delete(q, k)
		}
	}
	if !changed {
		return params
	}
	return q.Encode()
}

// TestKafka is Test connection for a Kafka connection: the brokers and every
// service beside them, at once, each with its own answer (US-P111.1.1 AC4).
// When the brokers don't answer, BrokerError says why — the call's error only
// when no service is named, as before.
func TestKafka(ctx context.Context, s Spec) (Info, error) {
	var checks []ServiceCheck
	var serr error
	var wg sync.WaitGroup
	wg.Go(func() { checks, serr = TestServices(ctx, s) })
	info, err := kafkaInfo(ctx, s)
	wg.Wait()
	if serr != nil {
		return Info{}, serr
	}
	if err != nil {
		if len(checks) == 0 {
			return Info{}, err
		}
		info = Info{Driver: Kafka, BrokerError: err.Error()}
	}
	info.Services = checks
	return info, nil
}

// kafkaInfo opens the cluster, reads what it is and closes it.
func kafkaInfo(ctx context.Context, s Spec) (Info, error) {
	k, err := OpenKafka(ctx, s)
	if err != nil {
		return Info{}, err
	}
	defer k.Close()
	return k.Info(ctx)
}

// ServiceCheck is how one service answered Test connection.
type ServiceCheck struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	URL   string `json:"url"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// TestServices asks every service the parameters name whether it answers,
// all at once; one that doesn't is an Error of its own, never the call's.
func TestServices(ctx context.Context, s Spec) ([]ServiceCheck, error) {
	svcs, err := s.Services()
	if err != nil {
		return nil, err
	}
	out := make([]ServiceCheck, len(svcs))
	var wg sync.WaitGroup
	for i, sv := range svcs {
		wg.Go(func() {
			c := ServiceCheck{Kind: sv.Kind, Name: sv.Name, URL: sv.URL, OK: true}
			if err := sv.get(ctx, probePaths[sv.Kind]); err != nil {
				c.OK, c.Error = false, err.Error()
			}
			out[i] = c
		})
	}
	wg.Wait()
	return out, nil
}

func (sv Service) label() string {
	if sv.Name != "" {
		return serviceNames[sv.Kind] + " " + sv.Name
	}
	return serviceNames[sv.Kind]
}

// transport is the HTTP transport to the service: its CA, when it names one.
func (sv Service) transport() (*http.Transport, error) {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if sv.CA != "" {
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM([]byte(sv.CA)) {
			return nil, errors.New("the CA is not a PEM certificate")
		}
		tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	}
	return tr, nil
}

// get calls GET path on the service within serviceTimeout; an answer that
// isn't 2xx is an error that says which service gave it.
func (sv Service) get(ctx context.Context, path string) error {
	_, err := sv.fetch(ctx, path)
	return err
}

// fetch is get with the answer's body (at most 16 MB): what Prometheus'
// query API answers (metrics.go).
func (sv Service) fetch(ctx context.Context, path string) ([]byte, error) {
	return sv.send(ctx, http.MethodGet, path, nil)
}

// send calls method path on the service, body (when not nil) sent as JSON,
// and answers the answer's body (at most 16 MB), all of it within
// serviceTimeout (Kafka Connect, ksqlDB, Redpanda Admin: US-P111.7.1).
func (sv Service) send(ctx context.Context, method, path string, body any) ([]byte, error) {
	pctx, cancel := context.WithTimeout(ctx, serviceTimeout)
	defer cancel()
	timedOut := func() bool { return pctx.Err() != nil && ctx.Err() == nil }
	res, done, err := sv.open(pctx, method, path, body, "application/json", timedOut)
	if err != nil {
		return nil, err
	}
	defer done()
	b, err := io.ReadAll(io.LimitReader(res.Body, 16<<20))
	if err != nil {
		if timedOut() {
			return nil, sv.silent()
		}
		return nil, fmt.Errorf("%s: %w", sv.what(), err)
	}
	return b, nil
}

// call is send with the answer decoded into out (nil: dropped).
func (sv Service) call(ctx context.Context, method, path string, body, out any) error {
	b, err := sv.send(ctx, method, path, body)
	if err != nil || out == nil || len(bytes.TrimSpace(b)) == 0 {
		return err
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s: %w", sv.what(), err)
	}
	return nil
}

// stream is open for an answer that goes on (a push query, a download):
// serviceTimeout bounds the wait for its headers, ctx the rest. done closes it.
func (sv Service) stream(ctx context.Context, method, path string, body any, accept string) (*http.Response, func(), error) {
	sctx, cancel := context.WithCancel(ctx)
	var late atomic.Bool
	timer := time.AfterFunc(serviceTimeout, func() { late.Store(true); cancel() })
	res, done, err := sv.open(sctx, method, path, body, accept, late.Load)
	if !timer.Stop() && err == nil { // the time ran out as the headers came
		done()
		err = sv.silent()
	}
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return res, func() { done(); cancel() }, nil
}

func (sv Service) what() string { return sv.label() + " at " + sv.URL }

// silent is the error of a service that didn't answer in time (NFR-P111.3).
func (sv Service) silent() error {
	return fmt.Errorf("%s didn't answer in %s", sv.what(), serviceTimeout)
}

// answerError is a service's answer that isn't 2xx.
type answerError struct {
	status int
	msg    string
}

func (e *answerError) Error() string { return e.msg }

// answered reports whether err is the service answering status.
func answered(err error, status int) bool {
	var ae *answerError
	return errors.As(err, &ae) && ae.status == status
}

// open sends a request to the service and answers its 2xx response; done
// closes its body and the transport. timedOut tells a ctx that ran out of
// time from one the caller cancelled.
func (sv Service) open(ctx context.Context, method, path string, body any, accept string, timedOut func() bool) (*http.Response, func(), error) {
	what := sv.what()
	u, err := url.Parse(strings.TrimRight(sv.URL, "/") + path)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, nil, fmt.Errorf("%s: not an http:// or https:// URL", what)
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", what, err)
		}
		rd = bytes.NewReader(b)
	}
	tr, err := sv.transport()
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", what, err)
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), rd)
	if err != nil {
		tr.CloseIdleConnections()
		return nil, nil, fmt.Errorf("%s: %w", what, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", accept)
	switch strings.ToLower(sv.Auth) {
	case "", "none":
	case "basic":
		req.SetBasicAuth(sv.User, sv.Password)
	case "bearer":
		req.Header.Set("Authorization", "Bearer "+sv.Token)
	default:
		tr.CloseIdleConnections()
		return nil, nil, fmt.Errorf("%s: unknown auth=%s — basic or bearer", what, sv.Auth)
	}
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		tr.CloseIdleConnections()
		if timedOut() {
			return nil, nil, sv.silent()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL is in what already
		}
		return nil, nil, fmt.Errorf("%s: %w", what, err)
	}
	done := func() { res.Body.Close(); tr.CloseIdleConnections() }
	if res.StatusCode < 200 || res.StatusCode > 299 {
		b, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		done()
		msg := what + " answered " + res.Status
		if m := answerMessage(b); m != "" {
			msg += ": " + m
		}
		return nil, nil, &answerError{status: res.StatusCode, msg: msg}
	}
	return res, done, nil
}

// answerMessage is what an answer that isn't 2xx says: its JSON "message"
// (Kafka Connect, ksqlDB, Redpanda Admin), else its first 300 bytes.
func answerMessage(b []byte) string {
	var m struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(b, &m) == nil && strings.TrimSpace(m.Message) != "" {
		return strings.TrimSpace(m.Message)
	}
	if len(b) > 300 {
		b = b[:300]
	}
	return strings.TrimSpace(strings.ToValidUTF8(string(b), ""))
}

// serviceOf is the service of kind the parameters name; false: none.
func serviceOf(s Spec, kind string) (Service, bool, error) {
	svcs, err := s.Services()
	if err != nil {
		return Service{}, false, err
	}
	i := slices.IndexFunc(svcs, func(sv Service) bool { return sv.Kind == kind })
	if i < 0 {
		return Service{}, false, nil
	}
	return svcs[i], true, nil
}

// needService is serviceOf for a call that can't do without it: none is the error.
func needService(s Spec, kind string, none error) (Service, error) {
	sv, ok, err := serviceOf(s, kind)
	if err == nil && !ok {
		err = none
	}
	return sv, err
}
