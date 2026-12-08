package brokerc

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Throughput charts from the Prometheus a Kafka connection names (prom.url,
// US-P111.5.1/AC7): bytes in and out and messages in, by broker and by topic,
// over the last hour or day. The brokers are scraped by the JMX exporter
// (Apache Kafka) or from Redpanda's /public_metrics: whichever metrics the
// Prometheus has are used.

// MetricsReq: Range 1h or 24h; Topic, only that topic.
type MetricsReq struct {
	Range string `json:"range"`
	Topic string `json:"topic,omitempty"`
}

// MetricSeries is one line of a chart: Name the broker (Prometheus' instance)
// or the topic; Points [unix seconds, value per second].
type MetricSeries struct {
	Name   string       `json:"name"`
	Points [][2]float64 `json:"points"`
}

// Metric is one chart. Key: bytesIn, bytesOut or messagesIn; By: broker or topic.
type Metric struct {
	Key    string         `json:"key"`
	By     string         `json:"by"`
	Series []MetricSeries `json:"series"`
}

// MetricsRes: Enabled, the connection names a Prometheus (the charts show only
// then); Source, which metrics it has (jmx or redpanda); Note, why there are no
// charts though it answers.
type MetricsRes struct {
	Enabled bool     `json:"enabled"`
	Source  string   `json:"source,omitempty"`
	Range   string   `json:"range,omitempty"`
	Step    int      `json:"step,omitempty"`
	Metrics []Metric `json:"metrics"`
	Note    string   `json:"note,omitempty"`
}

// promSel is a metric and the labels it's matched on.
type promSel struct{ name, match string }

// with is the selector with more label matchers.
func (s promSel) with(more ...string) string {
	var all []string
	for _, m := range append([]string{s.match}, more...) {
		if m != "" {
			all = append(all, m)
		}
	}
	return s.name + "{" + strings.Join(all, ",") + "}"
}

// metricFlavour is how one exporter names the counters; topic is the label
// naming the topic.
type metricFlavour struct {
	source, topic string
	sel           map[string]promSel
}

var metricKeys = []string{"bytesIn", "bytesOut", "messagesIn"}

var flavours = []metricFlavour{
	{"jmx", "topic", map[string]promSel{ // the JMX exporter's example config for Kafka
		"bytesIn":    {"kafka_server_brokertopicmetrics_bytesin_total", ""},
		"bytesOut":   {"kafka_server_brokertopicmetrics_bytesout_total", ""},
		"messagesIn": {"kafka_server_brokertopicmetrics_messagesin_total", ""},
	}},
	{"jmx", "topic", map[string]promSel{ // Confluent's JMX exporter config
		"bytesIn":    {"kafka_server_brokertopicmetrics_bytesinpersec_count", ""},
		"bytesOut":   {"kafka_server_brokertopicmetrics_bytesoutpersec_count", ""},
		"messagesIn": {"kafka_server_brokertopicmetrics_messagesinpersec_count", ""},
	}},
	{"redpanda", "redpanda_topic", map[string]promSel{
		"bytesIn":    {"redpanda_kafka_request_bytes_total", `redpanda_request="produce"`},
		"bytesOut":   {"redpanda_kafka_request_bytes_total", `redpanda_request="consume"`},
		"messagesIn": {"redpanda_kafka_records_produced_total", ""},
	}},
}

type promSeries struct {
	Metric map[string]string `json:"metric"`
	Values [][]any           `json:"values"`
}

// promQuery calls one of Prometheus' query APIs (within serviceTimeout).
func (sv Service) promQuery(ctx context.Context, path string, q url.Values) ([]promSeries, error) {
	b, err := sv.fetch(ctx, path+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	var r struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		Data   struct {
			Result []promSeries `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("%s at %s: %w", sv.label(), sv.URL, err)
	}
	if r.Status != "success" {
		return nil, fmt.Errorf("%s at %s: %s", sv.label(), sv.URL, r.Error)
	}
	return r.Data.Result, nil
}

// points reads a range query's values, leaving out the ones that aren't numbers.
func points(vs [][]any) [][2]float64 {
	out := make([][2]float64, 0, len(vs))
	for _, v := range vs {
		if len(v) != 2 {
			continue
		}
		ts, ok1 := v[0].(float64)
		s, ok2 := v[1].(string)
		if !ok1 || !ok2 {
			continue
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			continue
		}
		out = append(out, [2]float64{ts, f})
	}
	return out
}

// KafkaMetrics is the throughput charts of a Kafka connection: none, and not
// Enabled, when it names no Prometheus.
func KafkaMetrics(ctx context.Context, s Spec, q MetricsReq) (MetricsRes, error) {
	res := MetricsRes{Metrics: []Metric{}}
	svs, err := s.Services()
	if err != nil {
		return res, err
	}
	var prom *Service
	for i := range svs {
		if svs[i].Kind == Prometheus {
			prom = &svs[i]
		}
	}
	if prom == nil {
		return res, nil
	}
	res.Enabled = true
	span, step := time.Hour, 60
	switch q.Range {
	case "", "1h":
		q.Range = "1h"
	case "24h":
		span, step = 24*time.Hour, 600
	default:
		return res, fmt.Errorf("range %q: 1h or 24h", q.Range)
	}
	res.Range, res.Step = q.Range, step

	var fl *metricFlavour
	for i := range flavours {
		r, err := prom.promQuery(ctx, "/api/v1/query", url.Values{"query": {"count(" + flavours[i].sel["bytesIn"].with() + ")"}})
		if err != nil {
			return res, err
		}
		if len(r) > 0 {
			fl = &flavours[i]
			break
		}
	}
	if fl == nil {
		res.Note = "Prometheus has no Kafka throughput metrics: scrape the brokers with the JMX exporter, or Redpanda's /public_metrics"
		return res, nil
	}
	res.Source = fl.source

	end := time.Now().Truncate(time.Duration(step) * time.Second)
	start := end.Add(-span)
	window := fmt.Sprintf("%ds", max(4*step, 300))
	match := fl.topic + `!=""` // the JMX exporter also has an all-topics series without the label
	if t := strings.TrimSpace(q.Topic); t != "" {
		match = fl.topic + "=" + strconv.Quote(t)
	}
	for _, key := range metricKeys {
		for _, by := range []string{"broker", "topic"} {
			label := "instance"
			if by == "topic" {
				label = fl.topic
			}
			expr := fmt.Sprintf("sum by (%s) (rate(%s[%s]))", label, fl.sel[key].with(match), window)
			r, err := prom.promQuery(ctx, "/api/v1/query_range", url.Values{
				"query": {expr},
				"start": {strconv.FormatInt(start.Unix(), 10)},
				"end":   {strconv.FormatInt(end.Unix(), 10)},
				"step":  {strconv.Itoa(step)},
			})
			if err != nil {
				return res, err
			}
			m := Metric{Key: key, By: by, Series: []MetricSeries{}}
			for _, s := range r {
				m.Series = append(m.Series, MetricSeries{Name: s.Metric[label], Points: points(s.Values)})
			}
			sort.Slice(m.Series, func(i, j int) bool { return m.Series[i].Name < m.Series[j].Name })
			res.Metrics = append(res.Metrics, m)
		}
	}
	return res, nil
}
