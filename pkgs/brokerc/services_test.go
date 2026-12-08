package brokerc

import (
	"context"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

// US-P111.1.1/AC3: the services read from a connection's parameters.
func TestServicesFromParams(t *testing.T) {
	q := url.Values{
		"tls": {"true"}, "sasl": {"plain"},
		"sr.url": {"https://sr:8081"}, "sr.auth": {"basic"}, "sr.user": {"u"}, "sr.password": {"p"}, "sr.ca": {"PEM"},
		"connect.2.name": {"b"}, "connect.2.url": {"http://c2:8083"},
		"connect.1.name": {"a"}, "connect.1.url": {"http://c1:8083"}, "connect.1.auth": {"bearer"}, "connect.1.token": {"t1"},
		"connect.3.name": {"no url"},
		"ksql.url":       {"http://k:8088"},
		"rpadmin.url":    {"http://rp:9644"},
		"prom.url":       {"http://prom:9090"},
	}
	got, err := Spec{Driver: Kafka, Params: q.Encode()}.Services()
	if err != nil {
		t.Fatal(err)
	}
	want := []Service{
		{Kind: SchemaRegistry, URL: "https://sr:8081", Auth: "basic", User: "u", Password: "p", CA: "PEM"},
		{Kind: KafkaConnect, Name: "a", URL: "http://c1:8083", Auth: "bearer", Token: "t1"},
		{Kind: KafkaConnect, Name: "b", URL: "http://c2:8083"},
		{Kind: KsqlDB, URL: "http://k:8088"},
		{Kind: RedpandaAdmin, URL: "http://rp:9644"},
		{Kind: Prometheus, URL: "http://prom:9090"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("services:\n got %+v\nwant %+v", got, want)
	}
	if none, err := (Spec{Params: "sasl=plain"}).Services(); err != nil || len(none) != 0 {
		t.Fatalf("no service named: %v %v", none, err)
	}
}

// US-P111.1.1/AC3 (NFR-P111.4): a list shows each saved secret empty — one is
// saved — and saving that list's version back keeps it; a typed one replaces
// it, one left out goes, and none moves to another service's URL.
func TestRedactAndKeepSecrets(t *testing.T) {
	stored := url.Values{
		"sasl": {"aws_msk_iam"}, "aws.session": {"s1"},
		"sr.url": {"http://sr"}, "sr.user": {"u"}, "sr.password": {"p1"},
		"connect.1.url": {"http://c1"}, "connect.1.token": {"t1"},
	}.Encode()
	parse := func(p string) url.Values {
		t.Helper()
		q, err := url.ParseQuery(p)
		if err != nil {
			t.Fatal(err)
		}
		return q
	}
	shown := RedactParams(stored)
	for _, s := range []string{"s1", "p1", "t1"} {
		if strings.Contains(shown, s) {
			t.Fatalf("shown params hold %q: %s", s, shown)
		}
	}
	q := parse(shown)
	for _, k := range []string{"aws.session", "connect.1.token", "sr.password"} {
		if !q.Has(k) || q.Get(k) != "" {
			t.Fatalf("shown params: %s is %q, want it there and empty", k, q.Get(k))
		}
	}
	if q.Get("sr.user") != "u" {
		t.Fatalf("shown params lost the user: %s", shown)
	}

	kept := parse(KeepSecrets(shown, stored))
	if kept.Get("aws.session") != "s1" || kept.Get("sr.password") != "p1" || kept.Get("connect.1.token") != "t1" {
		t.Fatalf("saved back as shown: %v", kept)
	}

	q.Set("connect.1.token", "t2")
	q.Del("sr.password")
	edited := parse(KeepSecrets(q.Encode(), stored))
	if edited.Has("sr.password") || edited.Get("connect.1.token") != "t2" || edited.Get("aws.session") != "s1" {
		t.Fatalf("one typed anew, one left out: %v", edited)
	}

	moved := parse(KeepSecrets("sasl=aws_msk_iam&aws.session=&connect.1.url=http%3A%2F%2Fc2&connect.1.token=", stored))
	if moved.Has("connect.1.token") || moved.Get("aws.session") != "s1" {
		t.Fatalf("a secret followed another URL: %v", moved)
	}

	if p := RedactParams("tls=true&sasl=plain"); p != "tls=true&sasl=plain" {
		t.Fatalf("no secret: %q", p)
	}
}

// US-P111.1.1/AC4: Test connection of a Kafka connection answers for the
// brokers and each service apart: brokers down, the registry still says OK.
func TestKafkaTestReportsBrokersAndServicesApart(t *testing.T) {
	sr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("[]")) }))
	t.Cleanup(sr.Close)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := ln.Addr().String()
	ln.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	info, err := TestKafka(ctx, Spec{Driver: Kafka, Host: dead, Params: "sr.url=" + url.QueryEscape(sr.URL)})
	if err != nil {
		t.Fatal(err)
	}
	if info.BrokerError == "" || len(info.Services) != 1 || !info.Services[0].OK {
		t.Fatalf("brokers down, registry up: %+v", info)
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel2()
	if _, err := TestKafka(ctx2, Spec{Driver: Kafka, Host: dead}); err == nil {
		t.Fatal("no service named: the brokers' error is the call's")
	}
}

// US-P111.1.1/AC4: Test connection says OK or why for each service on its
// own — answering, refusing the auth, down, too slow (NFR-P111.3), over TLS
// with the connection's CA.
func TestServicesAnswerOneByOne(t *testing.T) {
	old := serviceTimeout
	serviceTimeout = 500 * time.Millisecond
	t.Cleanup(func() { serviceTimeout = old })

	serve := func(path string, ok func(*http.Request) bool) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != path {
				http.NotFound(w, r)
				return
			}
			if !ok(r) {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte("{}"))
		}))
		t.Cleanup(s.Close)
		return s
	}
	basic := func(r *http.Request) bool { u, p, ok := r.BasicAuth(); return ok && u == "u" && p == "p" }
	bearer := func(r *http.Request) bool { return r.Header.Get("Authorization") == "Bearer tok" }
	sr := serve("/subjects", basic)
	connect := serve("/connectors", bearer)
	ksql := serve("/info", bearer)

	rp := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("[]")) }))
	t.Cleanup(rp.Close)
	ca := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rp.Certificate().Raw}))

	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(hang.Close)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dead := "http://" + ln.Addr().String()
	ln.Close()

	params := url.Values{
		"sr.url": {sr.URL}, "sr.auth": {"basic"}, "sr.user": {"u"}, "sr.password": {"p"},
		"connect.1.name": {"main"}, "connect.1.url": {connect.URL}, "connect.1.auth": {"bearer"}, "connect.1.token": {"tok"},
		"connect.2.name": {"down"}, "connect.2.url": {dead},
		"ksql.url": {ksql.URL}, "ksql.auth": {"bearer"}, "ksql.token": {"wrong"},
		"rpadmin.url": {rp.URL}, "rpadmin.ca": {ca},
		"prom.url": {hang.URL},
	}
	checks, err := TestServices(context.Background(), Spec{Driver: Kafka, Params: params.Encode()})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		kind, name string
		ok         bool
		err        string // the start of the error
	}{
		{SchemaRegistry, "", true, ""},
		{KafkaConnect, "main", true, ""},
		{KafkaConnect, "down", false, "Kafka Connect down at " + dead + ": "},
		{KsqlDB, "", false, "ksqlDB at " + ksql.URL + " answered 401 Unauthorized: Unauthorized"},
		{RedpandaAdmin, "", true, ""},
		{Prometheus, "", false, "Prometheus at " + hang.URL + " didn't answer in 500ms"},
	}
	if len(checks) != len(want) {
		t.Fatalf("%d checks: %+v", len(checks), checks)
	}
	for i, w := range want {
		c := checks[i]
		if c.Kind != w.kind || c.Name != w.name || c.OK != w.ok || (c.Error == "") != w.ok || !strings.HasPrefix(c.Error, w.err) {
			t.Errorf("check %d = %+v, want %+v", i, c, w)
		}
	}
}
