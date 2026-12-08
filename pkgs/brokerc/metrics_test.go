package brokerc

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeProm is a Prometheus whose metrics are those named has (count() of
// them answers a sample); a range query answers one series. It keeps the
// queries it was asked.
func fakeProm(t *testing.T, has string, delay time.Duration) (*httptest.Server, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if delay > 0 {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(delay):
			}
		}
		q := r.URL.Query().Get("query")
		mu.Lock()
		queries = append(queries, r.URL.Path+" "+q+" step="+r.URL.Query().Get("step"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/query":
			if strings.Contains(q, has) {
				fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1700000000,"4"]}]}}`)
				return
			}
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
		case "/api/v1/query_range":
			label := strings.TrimPrefix(strings.SplitN(q, ")", 2)[0], "sum by (")
			name := "orders"
			if label == "instance" {
				name = "broker-1:9644"
			}
			fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{%q:%q},"values":[[1700000000,"1.5"],[1700000060,"NaN"],[1700000120,"2"]]}]}}`, label, name)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), queries...) }
}

func promSpec(u string) Spec {
	return Spec{Driver: Kafka, Params: url.Values{"prom.url": {u}}.Encode()}
}

// US-P111.5.1/AC7: bytes in/out and messages in by broker and by topic from
// Redpanda's metrics, 24 h for one topic; none without a Prometheus URL.
func TestKafkaMetrics(t *testing.T) {
	ctx := context.Background()
	srv, queries := fakeProm(t, "redpanda_kafka_request_bytes_total", 0)
	res, err := KafkaMetrics(ctx, promSpec(srv.URL), MetricsReq{Range: "24h", Topic: "orders"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Enabled || res.Source != "redpanda" || res.Step != 600 || len(res.Metrics) != 6 {
		t.Fatalf("%+v", res)
	}
	seen := map[string]bool{}
	for _, m := range res.Metrics {
		seen[m.Key+"/"+m.By] = true
		if len(m.Series) != 1 || len(m.Series[0].Points) != 2 || m.Series[0].Points[1] != [2]float64{1700000120, 2} {
			t.Fatalf("%s by %s: %+v (NaN left out)", m.Key, m.By, m.Series)
		}
		want := "orders"
		if m.By == "broker" {
			want = "broker-1:9644"
		}
		if m.Series[0].Name != want {
			t.Fatalf("%s by %s named %q", m.Key, m.By, m.Series[0].Name)
		}
	}
	if len(seen) != 6 {
		t.Fatalf("charts %v", seen)
	}
	all := strings.Join(queries(), "\n")
	for _, want := range []string{`redpanda_topic="orders"`, `redpanda_request="produce"`, `redpanda_request="consume"`, "redpanda_kafka_records_produced_total", "[2400s]", "step=600", "sum by (instance)", "sum by (redpanda_topic)"} {
		if !strings.Contains(all, want) {
			t.Errorf("no query has %s:\n%s", want, all)
		}
	}

	// The JMX exporter's names, the last hour, every topic but the all-topics series.
	jmx, jq := fakeProm(t, "kafka_server_brokertopicmetrics_bytesin_total", 0)
	res, err = KafkaMetrics(ctx, promSpec(jmx.URL), MetricsReq{})
	if err != nil || res.Source != "jmx" || res.Range != "1h" || res.Step != 60 || len(res.Metrics) != 6 {
		t.Fatalf("jmx: %v %+v", err, res)
	}
	if all := strings.Join(jq(), "\n"); !strings.Contains(all, `kafka_server_brokertopicmetrics_messagesin_total{topic!=""}`) || !strings.Contains(all, "[300s]") {
		t.Errorf("jmx queries:\n%s", all)
	}

	// A Prometheus without Kafka metrics: no charts, a note.
	none, _ := fakeProm(t, "nothing_matches_this", 0)
	if res, err = KafkaMetrics(ctx, promSpec(none.URL), MetricsReq{}); err != nil || !res.Enabled || len(res.Metrics) != 0 || res.Note == "" {
		t.Fatalf("no metrics: %v %+v", err, res)
	}

	// No Prometheus URL: the charts are hidden.
	if res, err = KafkaMetrics(ctx, Spec{Driver: Kafka}, MetricsReq{}); err != nil || res.Enabled || len(res.Metrics) != 0 {
		t.Fatalf("no URL: %v %+v", err, res)
	}
	if _, err = KafkaMetrics(ctx, promSpec(srv.URL), MetricsReq{Range: "7d"}); err == nil {
		t.Fatal("range 7d")
	}
}

// US-P111.5.1/AC7, NFR-P111.3: a Prometheus that doesn't answer is named, in time.
func TestKafkaMetricsTimeOut(t *testing.T) {
	old := serviceTimeout
	serviceTimeout = 300 * time.Millisecond
	t.Cleanup(func() { serviceTimeout = old })
	slow, _ := fakeProm(t, "redpanda", 2*time.Second)
	start := time.Now()
	_, err := KafkaMetrics(context.Background(), promSpec(slow.URL), MetricsReq{})
	if err == nil || !strings.Contains(err.Error(), "Prometheus at "+slow.URL+" didn't answer in 300ms") || time.Since(start) > 2*time.Second {
		t.Fatalf("%v after %s", err, time.Since(start))
	}
}
