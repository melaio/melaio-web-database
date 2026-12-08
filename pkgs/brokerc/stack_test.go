package brokerc

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"
)

// US-P111.1.1/AC7 (and AC4, AC5 live): the Kafka smoke test on the stack of
// scripts/kafka-stack.yml —
//
//	docker compose -f scripts/kafka-stack.yml up -d --wait
//	KAFKA_STACK=1 go test ./pkgs/brokerc -run TestKafkaStack -v
func TestKafkaStack(t *testing.T) {
	if os.Getenv("KAFKA_STACK") == "" {
		t.Skip("set KAFKA_STACK=1 with scripts/kafka-stack.yml up")
	}
	t.Run("kafka", func(t *testing.T) { smoke(t, Spec{Driver: Kafka, Host: "localhost:19092"}) })
	t.Run("redpanda", func(t *testing.T) { smoke(t, Spec{Driver: Kafka, Host: "localhost:29092"}) })
	t.Run("oauthbearer", func(t *testing.T) {
		smoke(t, Spec{Driver: Kafka, Host: "localhost:19094", Password: unsecuredJWT("melaio"), Params: "sasl=oauthbearer"})
	})
	services := url.Values{
		"sr.url":         {"http://localhost:18081"},
		"connect.1.name": {"main"},
		"connect.1.url":  {"http://localhost:18083"},
		"ksql.url":       {"http://localhost:18088"},
		"rpadmin.url":    {"http://localhost:29644"},
		"prom.url":       {"http://localhost:19090"},
	}.Encode()
	t.Run("services", func(t *testing.T) {
		checks, err := TestServices(context.Background(), Spec{Driver: Kafka, Params: services})
		if err != nil || len(checks) != 5 {
			t.Fatalf("%v %+v", err, checks)
		}
		for _, c := range checks {
			if !c.OK {
				t.Errorf("%s: %s", c.Kind, c.Error)
			}
		}
	})
	// US-P111.1.1/AC4: Test connection — the brokers and every service.
	t.Run("test connection", func(t *testing.T) {
		info, err := TestKafka(context.Background(), Spec{Driver: Kafka, Host: "localhost:19092", Params: services})
		if err != nil || info.BrokerError != "" || len(info.Nodes) == 0 || len(info.Services) != 5 {
			t.Fatalf("%v %+v", err, info)
		}
		for _, c := range info.Services {
			if !c.OK {
				t.Errorf("%s: %s", c.Kind, c.Error)
			}
		}
	})
	// US-P111.5.1/AC7: throughput charts from the stack's Prometheus, which
	// scrapes Redpanda's /public_metrics.
	t.Run("metrics", func(t *testing.T) {
		res, err := KafkaMetrics(context.Background(), Spec{Driver: Kafka, Params: services}, MetricsReq{Range: "1h"})
		if err != nil || !res.Enabled || res.Source != "redpanda" || len(res.Metrics) != 6 {
			t.Fatalf("%v %+v", err, res)
		}
	})
}

// smoke opens the cluster, makes a topic, publishes to it, reads it back and
// lists the groups.
func smoke(t *testing.T, s Spec) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	k, err := OpenKafka(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if _, err := k.Info(ctx); err != nil {
		t.Fatal(err)
	}
	topic := fmt.Sprintf("melaio-smoke-%d", time.Now().UnixNano())
	if err := k.CreateTopic(ctx, CreateTopicReq{Name: topic, Partitions: 1, Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = k.DeleteTopic(context.Background(), topic) }()
	if _, err := k.Publish(ctx, PublishReq{Topic: topic, Partition: 0, Key: "k", Value: "hello"}); err != nil {
		t.Fatal(err)
	}
	res, err := k.Read(ctx, ReadReq{Topic: topic, Partition: 0, From: "start", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Messages) != 1 || res.Messages[0].Value != "hello" {
		t.Fatalf("read back %+v", res.Messages)
	}
	if _, err := k.Groups(ctx); err != nil {
		t.Fatal(err)
	}
}

// unsecuredJWT is a token Kafka's default OAUTHBEARER validator (unsecured
// JWS) takes: alg none, a subject, an expiry.
func unsecuredJWT(sub string) string {
	enc := base64.RawURLEncoding
	now := time.Now().Unix()
	head := enc.EncodeToString([]byte(`{"alg":"none"}`))
	body := enc.EncodeToString(fmt.Appendf(nil, `{"sub":%q,"iat":%d,"exp":%d}`, sub, now, now+3600))
	return head + "." + body + "."
}
