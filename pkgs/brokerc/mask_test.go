package brokerc

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
)

// maskParams masks, on the topic orders: the customer's email (***), the
// card (first and last digit kept), the amount (removed) and the whole key.
func maskParams() url.Values {
	return url.Values{
		"mask.1.topic": {"^orders$"}, "mask.1.path": {"customer.email"},
		"mask.2.topic": {"^orders$"}, "mask.2.path": {"customer.card"}, "mask.2.how": {MaskEnds},
		"mask.3.topic": {"^orders$"}, "mask.3.path": {"amount"}, "mask.3.how": {MaskRemove},
		"mask.4.topic": {"^orders$"}, "mask.4.on": {"key"},
	}
}

var secrets = []string{"ann@example.com", "4111111111111111", "12.5", "user-42"}

// noSecrets fails when v, as the API sends it, holds a secret: as it is, in hex or in base64.
func noSecrets(t *testing.T, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	for _, s := range secrets {
		for _, form := range []string{s, hex.EncodeToString([]byte(s)), base64.StdEncoding.EncodeToString([]byte(s))} {
			if strings.Contains(string(b), form) {
				t.Fatalf("%q comes out: %s", s, b)
			}
		}
	}
}

// US-P111.2.2/AC5: the rules a connection keeps read back as saved, its other
// parameters stay; a rule or a file that can't be read changes nothing.
func TestSerdeConfigParams(t *testing.T) {
	ctx := context.Background()
	params := url.Values{"sr.url": {"http://registry:8081"}, "sasl": {"plain"}, "mask.9.path": {"old"}}.Encode()
	in := SerdeConfig{
		Masks:  []MaskRule{{Topic: "^orders$", Path: "customer.email"}, {How: MaskRemove, On: "key"}},
		Protos: []ProtoFile{{Name: "orders.proto", Text: orderProto}},
	}
	p, err := WithSerdeConfig(ctx, params, in)
	if err != nil {
		t.Fatal(err)
	}
	q, _ := url.ParseQuery(p)
	if q.Get("sr.url") != "http://registry:8081" || q.Get("sasl") != "plain" || q.Has("mask.9.path") {
		t.Fatalf("other parameters: %s", p)
	}
	got, err := SerdeConfigOf(ctx, p)
	if err != nil {
		t.Fatal(err)
	}
	want := []MaskRule{{Topic: "^orders$", Path: "customer.email", How: MaskStars}, {How: MaskRemove, On: "key"}}
	if !reflect.DeepEqual(got.Masks, want) || !reflect.DeepEqual(got.Protos, in.Protos) {
		t.Fatalf("%+v", got)
	}
	if !slices.Contains(got.Types, "melaio.Order") || !slices.Contains(got.Types, "melaio.Customer") || got.TypesError != "" {
		t.Fatalf("types: %v %s", got.Types, got.TypesError)
	}
	for _, bad := range []SerdeConfig{
		{Masks: []MaskRule{{Topic: "("}}},
		{Masks: []MaskRule{{How: "blur"}}},
		{Masks: []MaskRule{{On: "headers"}}},
		{Masks: []MaskRule{{Path: "a..b"}}},
		{Protos: []ProtoFile{{Name: "x.proto", Text: "message {"}}},
		{Protos: []ProtoFile{{Name: "x", Text: orderProto}}},
	} {
		if _, err := WithSerdeConfig(ctx, params, bad); err == nil {
			t.Errorf("%+v was saved", bad)
		}
	}
}

// US-P111.2.2/AC5: each way of masking, on the topics its rule names only;
// whatever format the reader picks, the original never comes out.
func TestMaskValues(t *testing.T) {
	f := newFixture(t, maskParams())
	ctx := context.Background()
	rec := func(topic string, v []byte) *kgo.Record {
		return &kgo.Record{Topic: topic, Key: []byte("user-42"), Value: v}
	}
	m := f.codec(t, Serde{}).message(ctx, rec("orders", []byte(order)))
	var doc map[string]any
	if err := json.Unmarshal([]byte(m.Value), &doc); err != nil {
		t.Fatal(err)
	}
	cust, _ := doc["customer"].(map[string]any)
	if _, ok := doc["amount"]; ok || cust["email"] != "***" || cust["card"] != "4***1" || doc["id"] != float64(7) || m.Key != "***" || !m.Masked {
		t.Fatalf("%+v", m)
	}
	if o := f.codec(t, Serde{}).message(ctx, rec("other", []byte(order))); o.Masked || o.Key != "user-42" || !strings.Contains(o.Value, "ann@example.com") {
		t.Fatalf("other topic: %+v", o)
	}
	for _, serde := range []Serde{{}, {Key: FormatHex, Value: FormatHex}, {Value: FormatBase64}, {Value: FormatString}} {
		for _, v := range [][]byte{[]byte(order), f.avro, f.proto, f.jsonSchema} {
			m := f.codec(t, serde).message(ctx, rec("orders", v))
			if !m.Masked {
				t.Fatalf("%+v: %+v", serde, m)
			}
			noSecrets(t, m)
		}
	}
}

// US-P111.2.2/AC5: Read and Live (Tail) answer masked; another topic doesn't.
func TestMaskedReadAndTail(t *testing.T) {
	k := fakeKafka(t, maskParams().Encode(), "orders", "other")
	ctx := context.Background()
	send := func(topic string) {
		t.Helper()
		if _, err := k.Publish(ctx, PublishReq{Topic: topic, Partition: -1, Key: "user-42", Value: order}); err != nil {
			t.Fatal(err)
		}
	}
	send("orders")
	send("other")
	for _, serde := range []Serde{{}, {Key: FormatHex, Value: FormatHex}, {Value: FormatString}} {
		res, err := k.Read(ctx, ReadReq{Topic: "orders", Partition: -1, From: "start", Serde: serde})
		if err != nil || len(res.Messages) != 1 || !res.Messages[0].Masked {
			t.Fatalf("%+v: %+v %v", serde, res, err)
		}
		noSecrets(t, res)
	}
	other, err := k.Read(ctx, ReadReq{Topic: "other", Partition: -1, From: "start"})
	if err != nil || len(other.Messages) != 1 || other.Messages[0].Masked || !strings.Contains(other.Messages[0].Value, "ann@example.com") {
		t.Fatalf("other: %+v %v", other, err)
	}
	tl, err := k.Tail(ctx, []string{"orders"}, -1, Serde{})
	if err != nil {
		t.Fatal(err)
	}
	defer tl.Close()
	var heard []Message
	for deadline := time.Now().Add(20 * time.Second); len(heard) == 0 && time.Now().Before(deadline); {
		send("orders")
		time.Sleep(300 * time.Millisecond)
		heard, _, _ = tl.Since(0)
	}
	if len(heard) == 0 {
		t.Fatal("the tail heard nothing")
	}
	for _, m := range heard {
		if !m.Masked {
			t.Fatalf("tail: %+v", m)
		}
	}
	noSecrets(t, heard)
}
