package brokerc

import (
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/url"
	"strings"
	"testing"

	"github.com/fxamacker/cbor/v2"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sr"
	"github.com/twmb/franz-go/pkg/sr/srfake"
	"github.com/vmihailenco/msgpack/v5"
)

const orderAvro = `{"type":"record","name":"Order","namespace":"melaio","fields":[` +
	`{"name":"id","type":"long"},` +
	`{"name":"customer","type":{"type":"record","name":"Customer","fields":[{"name":"email","type":"string"},{"name":"card","type":["null","string"],"default":null}]}},` +
	`{"name":"amount","type":"double"}]}`

const orderProto = `syntax = "proto3";
package melaio;

message Order {
  int64 id = 1;
  Customer customer = 2;
  double amount = 3;
}

message Customer {
  string email = 1;
  string card = 2;
}
`

const orderJSONSchema = `{"type":"object","required":["id","customer"],"additionalProperties":false,"properties":{` +
	`"id":{"type":"integer"},"amount":{"type":"number"},` +
	`"customer":{"type":"object","required":["email"],"properties":{"email":{"type":"string"},"card":{"type":"string"}}}}}`

// order is the sample message; protoOrder is it as Protobuf's JSON writes it (int64 as a string).
const (
	order      = `{"id":7,"customer":{"email":"ann@example.com","card":"4111111111111111"},"amount":12.5}`
	protoOrder = `{"id":"7","customer":{"email":"ann@example.com","card":"4111111111111111"},"amount":12.5}`
)

// serdeFixture is a fake registry with Order in Avro, Protobuf and JSON
// Schema, a connection naming it (and orders.proto), and the sample order
// encoded with each schema.
type serdeFixture struct {
	spec                    Spec
	avro, proto, jsonSchema []byte
}

func newFixture(t *testing.T, extra url.Values) *serdeFixture {
	t.Helper()
	reg := srfake.New()
	t.Cleanup(reg.Close)
	q := url.Values{"sr.url": {reg.URL()}, "proto.1.name": {"orders.proto"}, "proto.1.text": {orderProto}}
	for k, v := range extra {
		q[k] = v
	}
	f := &serdeFixture{spec: Spec{Driver: Kafka, Host: "localhost:1", Params: q.Encode()}}
	cl, err := sr.NewClient(sr.URLs(reg.URL()))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for subject, s := range map[string]sr.Schema{
		"orders-value":       {Schema: orderAvro},
		"orders-proto-value": {Schema: orderProto, Type: sr.TypeProtobuf},
		"orders-json-value":  {Schema: orderJSONSchema, Type: sr.TypeJSON},
	} {
		if _, err := cl.CreateSchema(ctx, subject, s); err != nil {
			t.Fatalf("%s: %v", subject, err)
		}
	}
	enc := func(format, subject string) []byte {
		b, err := encode(ctx, f.spec, "the value", order, false, format, &SchemaPick{Subject: subject})
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		return b
	}
	f.avro, f.proto, f.jsonSchema = enc(FormatAvro, "orders-value"), enc(FormatProtobuf, "orders-proto-value"), enc(FormatJSONSchema, "orders-json-value")
	return f
}

func (f *serdeFixture) codec(t *testing.T, serde Serde) *codec {
	t.Helper()
	c, err := newCodec(f.spec, serde)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.close)
	return c
}

func sameJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("not JSON (%v): %s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Fatalf("got  %s\nwant %s", gb, wb)
	}
}

func be(n int, v uint64) []byte {
	return binary.BigEndian.AppendUint64(nil, v)[8-n:]
}

// US-P111.2.2/AC1: a sample message for every deserializer, each read as it was written.
func TestDecodeFormats(t *testing.T) {
	if len(ReadFormats) != 17 {
		t.Fatalf("%d formats: %v", len(ReadFormats), ReadFormats)
	}
	f := newFixture(t, nil)
	mp, err := msgpack.Marshal(map[string]any{"id": 7, "tags": []string{"a", "b"}})
	if err != nil {
		t.Fatal(err)
	}
	cb, err := cbor.Marshal(map[string]any{"id": 7, "ok": true})
	if err != nil {
		t.Fatal(err)
	}
	uuid := []byte{0x12, 0x3e, 0x45, 0x67, 0xe8, 0x9b, 0x12, 0xd3, 0xa4, 0x56, 0x42, 0x66, 0x14, 0x17, 0x40, 0x00}
	cases := []struct {
		format, typ string
		in          []byte
		want        string
		doc         bool // want is JSON
	}{
		{FormatAuto, "", f.avro, order, true},
		{FormatString, "", []byte("plain text"), "plain text", false},
		{FormatJSON, "", []byte(`{"a":[1,2]}`), `{"a":[1,2]}`, true},
		{FormatAvro, "", f.avro, order, true},
		{FormatProtobuf, "", f.proto, protoOrder, true},
		{FormatProtoFile, "melaio.Order", f.proto[6:], protoOrder, true}, // without the header: magic byte, id, index [0]
		{FormatJSONSchema, "", f.jsonSchema, order, true},
		{FormatMsgPack, "", mp, `{"id":7,"tags":["a","b"]}`, true},
		{FormatCBOR, "", cb, `{"id":7,"ok":true}`, true},
		{FormatHex, "", []byte{0xde, 0xad, 0x01}, "dead01", false},
		{FormatBase64, "", []byte("hi"), "aGk=", false},
		{FormatInt32, "", be(4, 0xfffffffb), "-5", false},
		{FormatInt64, "", be(8, 1<<40), "1099511627776", false},
		{FormatUInt32, "", be(4, 0xfffffffb), "4294967291", false},
		{FormatUInt64, "", be(8, math.MaxUint64), "18446744073709551615", false},
		{FormatDouble, "", be(8, math.Float64bits(2.5)), "2.5", false},
		{FormatUUID, "", uuid, "123e4567-e89b-12d3-a456-426614174000", false},
	}
	ctx := context.Background()
	seen := map[string]bool{}
	for _, tc := range cases {
		seen[tc.format] = true
		s := f.codec(t, Serde{}).decode(ctx, tc.in, tc.format, tc.typ)
		wantFormat := tc.format
		if tc.format == FormatAuto {
			wantFormat = FormatAvro
		}
		if s.err != "" || s.format != wantFormat {
			t.Fatalf("%s: %+v", tc.format, s)
		}
		if tc.doc {
			sameJSON(t, s.text, tc.want)
		} else if s.text != tc.want {
			t.Fatalf("%s: %q, want %q", tc.format, s.text, tc.want)
		}
	}
	for _, fm := range ReadFormats {
		if !seen[fm] {
			t.Errorf("no sample for %s", fm)
		}
	}
	// What doesn't fit the format chosen comes in hex, with why.
	if s := f.codec(t, Serde{}).decode(ctx, []byte{1, 2, 3}, FormatInt32, ""); s.format != FormatHex || s.text != "010203" || !strings.Contains(s.err, "int32 takes 4 bytes") {
		t.Fatalf("wrong size: %+v", s)
	}
}

// US-P111.2.2/AC2: Auto reads a message with the magic byte by its registry
// schema (subject and id with it), formats JSON, and shows the rest as text
// or, when it isn't UTF-8, in hex.
func TestDecodeAuto(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	c := f.codec(t, Serde{})
	for _, tc := range []struct {
		in                    []byte
		format, subject, want string
	}{
		{f.avro, FormatAvro, "orders-value", order},
		{f.proto, FormatProtobuf, "orders-proto-value", protoOrder},
		{f.jsonSchema, FormatJSONSchema, "orders-json-value", order},
	} {
		s := c.decode(ctx, tc.in, FormatAuto, "")
		if s.err != "" || s.format != tc.format || s.schema == nil || s.schema.Subject != tc.subject || s.schema.ID == 0 {
			t.Fatalf("%s: %+v", tc.format, s)
		}
		sameJSON(t, s.text, tc.want)
	}
	if s := c.decode(ctx, []byte(`{"a":1,"b":[true]}`), FormatAuto, ""); s.format != FormatJSON || !strings.Contains(s.text, "\n  \"a\": 1") {
		t.Fatalf("json: %+v", s)
	}
	if s := c.decode(ctx, []byte("hello"), FormatAuto, ""); s.format != FormatString || s.text != "hello" {
		t.Fatalf("text: %+v", s)
	}
	if s := c.decode(ctx, []byte{0xff, 0xfe, 0x01}, FormatAuto, ""); s.format != FormatHex || s.text != "fffe01" || s.err != "" {
		t.Fatalf("binary: %+v", s)
	}
	// Without a registry, the magic byte is only a byte.
	bare, err := newCodec(Spec{Driver: Kafka}, Serde{})
	if err != nil {
		t.Fatal(err)
	}
	defer bare.close()
	if s := bare.decode(ctx, f.avro, FormatAuto, ""); s.schema != nil || s.format == FormatAvro {
		t.Fatalf("no registry: %+v", s)
	}
}

// US-P111.2.2/AC3: a schema id the registry hasn't comes in hex with the
// error; the messages around it are read as usual.
func TestDecodeUnknownSchemaID(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	c := f.codec(t, Serde{})
	bad := append([]byte{0, 0, 0, 0x27, 0x0f}, f.avro[5:]...) // schema id 9999
	var got []Message
	for i, v := range [][]byte{f.avro, bad, f.proto, bad} {
		got = append(got, c.message(ctx, &kgo.Record{Topic: "orders", Offset: int64(i), Value: v}))
	}
	for _, i := range []int{1, 3} {
		m := got[i]
		if m.ValueFormat != FormatHex || m.Value != hex.EncodeToString(bad) || m.ValueSchema == nil || m.ValueSchema.ID != 9999 ||
			!strings.Contains(m.ValueError, "schema id 9999 isn't in the registry") {
			t.Fatalf("message %d: %+v", i, m)
		}
	}
	if got[0].ValueFormat != FormatAvro || got[0].ValueError != "" || got[2].ValueFormat != FormatProtobuf || got[2].ValueError != "" {
		t.Fatalf("the others: %+v / %+v", got[0], got[2])
	}
	sameJSON(t, got[0].Value, order)
	sameJSON(t, got[2].Value, protoOrder)
}

// US-P111.2.2/AC4: a value that doesn't fit its schema is refused before
// anything is sent, with where it doesn't fit.
func TestEncodeChecks(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	for _, tc := range []struct {
		format, subject, message, text, want string
	}{
		{FormatAvro, "orders-value", "", `{"id":"7","customer":{"email":"a"},"amount":1}`, "id: want long, got a string"},
		{FormatAvro, "orders-value", "", `{"id":7,"amount":1}`, "missing field customer"},
		{FormatAvro, "orders-value", "", `{"id":7,"customer":{"email":"a"},"amount":1,"x":1}`, "has no field x"},
		{FormatProtobuf, "orders-proto-value", "", `{"id":7,"nope":1}`, "nope"},
		{FormatProtobuf, "orders-proto-value", "melaio.Nope", order, "has no message melaio.Nope"},
		{FormatJSONSchema, "orders-json-value", "", `{"id":7,"customer":{}}`, "email"},
		{FormatJSON, "", "", `{bad`, "the value isn't JSON"},
		{FormatAvro, "orders-proto-value", "", order, "is a PROTOBUF schema"},
		{FormatAvro, "", "", order, "choose the subject"},
	} {
		var pick *SchemaPick
		if tc.subject != "" {
			pick = &SchemaPick{Subject: tc.subject, Message: tc.message}
		}
		if _, err := encode(ctx, f.spec, "the value", tc.text, false, tc.format, pick); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s %s: %v, want %q", tc.format, tc.text, err, tc.want)
		}
	}
}

// fakeKafka is a connection to an in-process cluster (kfake) with these topics.
func fakeKafka(t *testing.T, params string, topics ...string) *KafkaConn {
	t.Helper()
	c, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, topics...))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	k, err := OpenKafka(context.Background(), Spec{Driver: Kafka, Host: strings.Join(c.ListenAddrs(), ","), Params: params})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Close)
	return k
}

// US-P111.2.2/AC4: what Publish sends with a schema reads back as the value
// sent; a value that doesn't fit is never sent.
func TestPublishReadBack(t *testing.T) {
	f := newFixture(t, nil)
	k := fakeKafka(t, f.spec.Params, "orders")
	ctx := context.Background()
	sent := []struct{ format, subject, want string }{
		{FormatAvro, "orders-value", order},
		{FormatProtobuf, "orders-proto-value", protoOrder},
		{FormatJSONSchema, "orders-json-value", order},
	}
	for _, s := range sent {
		m, err := k.Publish(ctx, PublishReq{Topic: "orders", Partition: -1, Key: "k1", Value: order, ValueFormat: s.format, ValueSchema: &SchemaPick{Subject: s.subject}})
		if err != nil {
			t.Fatalf("%s: %v", s.format, err)
		}
		if m.ValueFormat != s.format || m.ValueSchema == nil || m.ValueSchema.Subject != s.subject || m.Key != "k1" {
			t.Fatalf("%s: %+v", s.format, m)
		}
		sameJSON(t, m.Value, s.want)
	}
	if _, err := k.Publish(ctx, PublishReq{Topic: "orders", Partition: -1, Value: `{"id":"x"}`, ValueFormat: FormatAvro, ValueSchema: &SchemaPick{Subject: "orders-value"}}); err == nil {
		t.Fatal("a value that doesn't fit was sent")
	}
	res, err := k.Read(ctx, ReadReq{Topic: "orders", Partition: -1, From: "start"})
	if err != nil || len(res.Messages) != len(sent) {
		t.Fatalf("%+v %v", res, err)
	}
	for i, m := range res.Messages {
		if m.ValueFormat != sent[i].format || m.ValueSchema == nil || m.ValueSchema.Subject != sent[i].subject {
			t.Fatalf("read %d: %+v", i, m)
		}
		sameJSON(t, m.Value, sent[i].want)
	}
}

// US-P111.2.2/AC4: Publish sends with the subject's version it is given,
// the latest when none is.
func TestPublishPinnedVersion(t *testing.T) {
	f := newFixture(t, nil)
	ctx := context.Background()
	q, err := url.ParseQuery(f.spec.Params)
	if err != nil {
		t.Fatal(err)
	}
	cl, err := sr.NewClient(sr.URLs(q.Get("sr.url")))
	if err != nil {
		t.Fatal(err)
	}
	v2 := strings.Replace(orderAvro, `{"name":"amount","type":"double"}]}`, `{"name":"amount","type":"double"},{"name":"note","type":"string","default":""}]}`, 1)
	if ss, err := cl.CreateSchema(ctx, "orders-value", sr.Schema{Schema: v2}); err != nil || ss.Version != 2 {
		t.Fatalf("v2: %+v %v", ss, err)
	}
	k := fakeKafka(t, f.spec.Params, "orders")
	withNote := `{"id":7,"customer":{"email":"ann@example.com","card":"4111111111111111"},"amount":12.5,"note":"rush"}`
	send := func(value string, version int) (Message, error) {
		return k.Publish(ctx, PublishReq{Topic: "orders", Partition: -1, Value: value, ValueFormat: FormatAvro,
			ValueSchema: &SchemaPick{Subject: "orders-value", Version: version}})
	}
	if _, err := send(withNote, 1); err == nil || !strings.Contains(err.Error(), "has no field note") {
		t.Fatalf("v1 took a field it hasn't: %v", err)
	}
	for _, c := range []struct {
		value          string
		version, wantV int
	}{
		{withNote, 2, 2},
		{withNote, 0, 2}, // the latest
		{order, 1, 1},
	} {
		m, err := send(c.value, c.version)
		if err != nil {
			t.Fatalf("version %d: %v", c.version, err)
		}
		if m.ValueSchema == nil || m.ValueSchema.Subject != "orders-value" || m.ValueSchema.Version != c.wantV {
			t.Fatalf("version %d: %+v", c.version, m.ValueSchema)
		}
		sameJSON(t, m.Value, c.value)
	}
}
