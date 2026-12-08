package brokerc

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/bufbuild/protocompile"
	"github.com/bufbuild/protocompile/linker"
	"github.com/fxamacker/cbor/v2"
	"github.com/hamba/avro/v2"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sr"
	"github.com/vmihailenco/msgpack/v5"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// Reading and writing a Kafka message's key and value (US-P111.2.2): what
// Read and Tail decode them as (AC1–AC3) and what Publish encodes them as
// (AC4). The masking rules (mask.go, AC5) apply to what is decoded, here on
// the server, before a message leaves it.

// The formats a key or value is read as, or sent as.
const (
	FormatAuto       = "auto"
	FormatString     = "string"
	FormatJSON       = "json"
	FormatAvro       = "avro"          // Schema Registry
	FormatProtobuf   = "protobuf"      // Schema Registry
	FormatProtoFile  = "protobuf-file" // a .proto file of the connection
	FormatJSONSchema = "json-schema"   // Schema Registry
	FormatMsgPack    = "msgpack"
	FormatCBOR       = "cbor"
	FormatHex        = "hex"
	FormatBase64     = "base64"
	FormatInt32      = "int32" // big-endian, as Kafka's serializers write them
	FormatInt64      = "int64"
	FormatUInt32     = "uint32"
	FormatUInt64     = "uint64"
	FormatDouble     = "double"
	FormatUUID       = "uuid"
)

// ReadFormats is what Read and Tail read a key or value as (AC1).
var ReadFormats = []string{FormatAuto, FormatString, FormatJSON, FormatAvro, FormatProtobuf, FormatProtoFile, FormatJSONSchema,
	FormatMsgPack, FormatCBOR, FormatHex, FormatBase64, FormatInt32, FormatInt64, FormatUInt32, FormatUInt64, FormatDouble, FormatUUID}

// SendFormats is what Publish sends a key or value as (AC4).
var SendFormats = []string{FormatString, FormatJSON, FormatAvro, FormatProtobuf, FormatJSONSchema}

// Serde is how Read and Tail read keys and values ("": auto). With
// protobuf-file, KeyType and ValueType name the message (its full name).
type Serde struct {
	Key       string `json:"key,omitempty"`
	Value     string `json:"value,omitempty"`
	KeyType   string `json:"keyType,omitempty"`
	ValueType string `json:"valueType,omitempty"`
}

// SchemaUse is the registry schema a key or value was written with.
type SchemaUse struct {
	ID      int    `json:"id"`
	Subject string `json:"subject,omitempty"`
	Version int    `json:"version,omitempty"`
}

// SchemaPick is the registry schema Publish sends with: a subject's version
// (0: the newest) and, for Protobuf, the message (full name; "": the first).
type SchemaPick struct {
	Subject string `json:"subject"`
	Version int    `json:"version,omitempty"`
	Message string `json:"message,omitempty"`
}

func formatOf(t sr.SchemaType) string {
	switch t {
	case sr.TypeProtobuf:
		return FormatProtobuf
	case sr.TypeJSON:
		return FormatJSONSchema
	}
	return FormatAvro
}

// ---------- registry schemas ----------

// srSchema is a registry schema made ready to read and write with.
type srSchema struct {
	use     SchemaUse
	typ     sr.SchemaType
	avro    avro.Schema
	proto   linker.File
	json    *jsonschema.Schema
	err     error
	missing bool      // the registry has no such id (AC3): it isn't asked again
	at      time.Time // when it was looked up: another failure is asked again after a minute
}

type refDoc struct{ name, text string }

// refs fetches the schemas refs name, and those they name, each before what names it.
func (r *registry) refs(ctx context.Context, refs []sr.SchemaReference, seen map[string]bool, out *[]refDoc) error {
	for _, x := range refs {
		if seen[x.Name] {
			continue
		}
		seen[x.Name] = true
		ss, err := r.cl.SchemaByVersion(ctx, x.Subject, x.Version)
		if err != nil {
			return fmt.Errorf("reference %s (%s v%d): %w", x.Name, x.Subject, x.Version, r.fail(err))
		}
		if err := r.refs(ctx, ss.References, seen, out); err != nil {
			return err
		}
		*out = append(*out, refDoc{x.Name, ss.Schema.Schema})
	}
	return nil
}

// compile readies schema id s, with what it references.
func (r *registry) compile(ctx context.Context, id int, s sr.Schema) *srSchema {
	out := &srSchema{use: SchemaUse{ID: id}, typ: s.Type, at: time.Now()}
	var docs []refDoc
	if out.err = r.refs(ctx, s.References, map[string]bool{}, &docs); out.err != nil {
		return out
	}
	switch s.Type {
	case sr.TypeAvro:
		cache := &avro.SchemaCache{}
		for _, d := range docs {
			if _, err := avro.ParseWithCache(d.text, "", cache); err != nil {
				out.err = fmt.Errorf("reference %s: %w", d.name, err)
				return out
			}
		}
		out.avro, out.err = avro.ParseWithCache(s.Schema, "", cache)
	case sr.TypeProtobuf:
		srcs := map[string]string{}
		for _, d := range docs {
			srcs[d.name] = d.text
		}
		main := fmt.Sprintf("melaio-schema-%d.proto", id)
		srcs[main] = s.Schema
		var fs linker.Files
		if fs, out.err = compileProto(ctx, srcs, main); out.err == nil {
			out.proto = fs[0]
		}
	case sr.TypeJSON:
		out.json, out.err = compileJSONSchema(s.Schema, docs)
	default:
		out.err = fmt.Errorf("schema type %s isn't supported", s.Type)
	}
	return out
}

func compileProto(ctx context.Context, srcs map[string]string, names ...string) (linker.Files, error) {
	c := protocompile.Compiler{Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{Accessor: protocompile.SourceAccessorFromMap(srcs)})}
	return c.Compile(ctx, names...)
}

// compileFiles compiles the connection's .proto files (Protobuf (file .proto)).
func compileFiles(ctx context.Context, files []ProtoFile) (linker.Files, error) {
	if len(files) == 0 {
		return nil, errors.New("this connection has no .proto file: add one in its serde settings")
	}
	srcs := make(map[string]string, len(files))
	names := make([]string, len(files))
	for i, f := range files {
		srcs[f.Name], names[i] = f.Text, f.Name
	}
	return compileProto(ctx, srcs, names...)
}

const jsonSchemaBase = "mem:///melaio/"

func compileJSONSchema(text string, refs []refDoc) (*jsonschema.Schema, error) {
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{}) // a $ref reaches the registry's references only: no file, no network
	add := func(name, text string) error {
		doc, err := jsonschema.UnmarshalJSON(strings.NewReader(text))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		return c.AddResource(schemaURL(name), doc)
	}
	for _, d := range refs {
		if err := add(d.name, d.text); err != nil {
			return nil, err
		}
	}
	if err := add("melaio-schema.json", text); err != nil {
		return nil, err
	}
	return c.Compile(schemaURL("melaio-schema.json"))
}

func schemaURL(name string) string {
	if strings.Contains(name, "://") {
		return name
	}
	return jsonSchemaBase + strings.TrimPrefix(name, "/")
}

// protoAt is the message Confluent's message indexes point at ([0]: the first).
func protoAt(fd protoreflect.FileDescriptor, idx []int) (protoreflect.MessageDescriptor, error) {
	if len(idx) == 0 {
		idx = []int{0}
	}
	msgs := fd.Messages()
	var md protoreflect.MessageDescriptor
	for _, i := range idx {
		if i < 0 || i >= msgs.Len() {
			return nil, fmt.Errorf("the schema has no message at index %v", idx)
		}
		md = msgs.Get(i)
		msgs = md.Messages()
	}
	return md, nil
}

// protoFind is the message named name ("": the first) and its indexes.
func protoFind(fd protoreflect.FileDescriptor, name string) ([]int, protoreflect.MessageDescriptor, error) {
	if name == "" {
		md, err := protoAt(fd, nil)
		return []int{0}, md, err
	}
	var walk func(msgs protoreflect.MessageDescriptors, at []int) ([]int, protoreflect.MessageDescriptor)
	walk = func(msgs protoreflect.MessageDescriptors, at []int) ([]int, protoreflect.MessageDescriptor) {
		for i := range msgs.Len() {
			md := msgs.Get(i)
			idx := append(slices.Clone(at), i)
			if string(md.FullName()) == name || string(md.Name()) == name {
				return idx, md
			}
			if in, inner := walk(md.Messages(), idx); inner != nil {
				return in, inner
			}
		}
		return nil, nil
	}
	idx, md := walk(fd.Messages(), nil)
	if md == nil {
		return nil, nil, fmt.Errorf("the schema has no message %s", name)
	}
	return idx, md, nil
}

func protoJSON(md protoreflect.MessageDescriptor, b []byte) ([]byte, error) {
	m := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(b, m); err != nil {
		return nil, err
	}
	return protojson.Marshal(m)
}

// ---------- reading ----------

// codec reads the messages of one Read or Tail as its Serde says, then masks
// them (AC5); it keeps the registry schemas it looked up.
type codec struct {
	serde  Serde
	reg    *registry // nil: the connection names no registry
	regErr error     // why the registry it names can't be used
	masks  []maskRule
	protos []ProtoFile

	mu        sync.Mutex
	ids       map[int]*srSchema
	files     linker.Files
	filesErr  error
	filesDone bool
}

func newCodec(s Spec, serde Serde) (*codec, error) {
	for _, f := range []string{serde.Key, serde.Value} {
		if f != "" && !slices.Contains(ReadFormats, f) {
			return nil, fmt.Errorf("unknown format %q", f)
		}
	}
	cfg, err := serdeConfigOf(s.Params)
	if err != nil {
		return nil, err
	}
	masks, err := cfg.rules() // a rule that can't be read stops the read: it never shows what it should hide
	if err != nil {
		return nil, err
	}
	c := &codec{serde: serde, masks: masks, protos: cfg.Protos, ids: map[int]*srSchema{}}
	c.reg, c.regErr = openRegistry(s)
	return c, nil
}

func (c *codec) close() {
	if c.reg != nil {
		c.reg.close()
	}
}

func (c *codec) schemaByID(ctx context.Context, id int) *srSchema {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s, ok := c.ids[id]; ok && (s.err == nil || s.missing || time.Since(s.at) < time.Minute) {
		return s
	}
	sch, err := c.reg.cl.SchemaByID(ctx, id)
	if err != nil {
		s := &srSchema{use: SchemaUse{ID: id}, at: time.Now(), err: c.reg.fail(err)}
		if notFound(err) {
			s.err, s.missing = fmt.Errorf("schema id %d isn't in the registry", id), true
		}
		c.ids[id] = s
		return s
	}
	s := c.reg.compile(ctx, id, sch)
	if vs, err := c.reg.cl.SchemaVersionsByID(ctx, id); err == nil && len(vs) > 0 {
		s.use.Subject, s.use.Version = vs[0].Subject, vs[0].Version
	}
	c.ids[id] = s
	return s
}

// fileMessage is the message name of the connection's .proto files.
func (c *codec) fileMessage(ctx context.Context, name string) (protoreflect.MessageDescriptor, error) {
	if name == "" {
		return nil, errors.New("choose the message type for this topic")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.filesDone {
		c.files, c.filesErr = compileFiles(ctx, c.protos)
		c.filesDone = true
	}
	if c.filesErr != nil {
		return nil, c.filesErr
	}
	for _, f := range c.files {
		if md, ok := f.FindDescriptorByName(protoreflect.FullName(name)).(protoreflect.MessageDescriptor); ok {
			return md, nil
		}
	}
	return nil, fmt.Errorf("the connection's .proto files have no message %s", name)
}

// side is a message's key or value as read.
type side struct {
	none   bool // a key the message hasn't
	text   string
	bin    bool // text is escaped (String of what isn't UTF-8)
	format string
	schema *SchemaUse
	err    string
	doc    any // the JSON document text shows (nil: text isn't one)
}

// failed is b shown in hex, with why it couldn't be read as asked (AC3).
func failed(b []byte, err error) side {
	return side{text: hex.EncodeToString(b), format: FormatHex, err: err.Error()}
}

// docSide is b read as the JSON js: formatted, and kept for the masking rules.
func docSide(b []byte, format string, js []byte, err error) side {
	if err == nil {
		var doc any
		if doc, err = parseDoc(js); err == nil {
			return side{text: render(doc), format: format, doc: doc}
		}
	}
	return failed(b, err)
}

func parseDoc(js []byte) (any, error) {
	d := json.NewDecoder(bytes.NewReader(js))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errors.New("more than one JSON value")
	}
	return v, nil
}

func render(doc any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	if e.Encode(doc) != nil {
		return fmt.Sprint(doc)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// decode reads b as format (typ: the protobuf-file message).
func (c *codec) decode(ctx context.Context, b []byte, format, typ string) side {
	switch format {
	case "", FormatAuto: // AC2
		if c.reg != nil && len(b) >= 5 && b[0] == 0 {
			return c.fromRegistry(ctx, b, "")
		}
		if t := bytes.TrimSpace(b); len(t) > 0 && (t[0] == '{' || t[0] == '[') && json.Valid(t) {
			return docSide(b, FormatJSON, b, nil)
		}
		if utf8.Valid(b) {
			return side{text: string(b), format: FormatString}
		}
		return side{text: hex.EncodeToString(b), format: FormatHex}
	case FormatString:
		t, bin := shown(b)
		return side{text: t, bin: bin, format: FormatString}
	case FormatJSON:
		return docSide(b, FormatJSON, b, nil)
	case FormatAvro, FormatProtobuf, FormatJSONSchema:
		return c.fromRegistry(ctx, b, format)
	case FormatProtoFile:
		md, err := c.fileMessage(ctx, typ)
		var js []byte
		if err == nil {
			js, err = protoJSON(md, b)
		}
		return docSide(b, FormatProtoFile, js, err)
	case FormatMsgPack:
		js, err := msgpackJSON(b)
		return docSide(b, FormatMsgPack, js, err)
	case FormatCBOR:
		js, err := cborJSON(b)
		return docSide(b, FormatCBOR, js, err)
	case FormatHex:
		return side{text: hex.EncodeToString(b), format: FormatHex}
	case FormatBase64:
		return side{text: base64.StdEncoding.EncodeToString(b), format: FormatBase64}
	}
	text, err := number(b, format)
	if err != nil {
		return failed(b, err)
	}
	return side{text: text, format: format}
}

// fromRegistry reads b by its schema id (want "": whatever type the schema is).
func (c *codec) fromRegistry(ctx context.Context, b []byte, want string) side {
	if c.reg == nil {
		err := c.regErr
		if err == nil {
			err = ErrNoRegistry
		}
		return failed(b, err)
	}
	var h sr.ConfluentHeader
	id, rest, err := h.DecodeID(b)
	if err != nil {
		return failed(b, errors.New("no Schema Registry header (magic byte 0 and the schema id)"))
	}
	s := c.schemaByID(ctx, id)
	use := s.use
	got := formatOf(s.typ)
	var js []byte
	switch {
	case s.err != nil:
		err = s.err
	case want != "" && want != got:
		err = fmt.Errorf("schema id %d is a %s schema", id, s.typ)
	case s.typ == sr.TypeAvro:
		var v any
		if err = avro.Unmarshal(s.avro, rest, &v); err == nil {
			js, err = json.Marshal(jsonable(avroPlain(s.avro, v)))
		}
	case s.typ == sr.TypeProtobuf:
		var idx []int
		if idx, rest, err = h.DecodeIndex(rest, 64); err == nil {
			var md protoreflect.MessageDescriptor
			if md, err = protoAt(s.proto, idx); err == nil {
				js, err = protoJSON(md, rest)
			}
		}
	default:
		js = rest
	}
	d := docSide(b, got, js, err)
	d.schema = &use
	return d
}

// number is b as the big-endian number, or the UUID, format names.
func number(b []byte, format string) (string, error) {
	if format == FormatUUID && len(b) == 36 && utf8.Valid(b) {
		return string(b), nil // as Kafka's UUIDSerializer writes it
	}
	size := map[string]int{FormatInt32: 4, FormatUInt32: 4, FormatInt64: 8, FormatUInt64: 8, FormatDouble: 8, FormatUUID: 16}[format]
	if size == 0 || len(b) != size {
		return "", fmt.Errorf("%s takes %d bytes, this has %d", format, size, len(b))
	}
	switch format {
	case FormatInt32:
		return strconv.FormatInt(int64(int32(binary.BigEndian.Uint32(b))), 10), nil
	case FormatUInt32:
		return strconv.FormatUint(uint64(binary.BigEndian.Uint32(b)), 10), nil
	case FormatInt64:
		return strconv.FormatInt(int64(binary.BigEndian.Uint64(b)), 10), nil
	case FormatUInt64:
		return strconv.FormatUint(binary.BigEndian.Uint64(b), 10), nil
	case FormatDouble:
		return strconv.FormatFloat(math.Float64frombits(binary.BigEndian.Uint64(b)), 'g', -1, 64), nil
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

func msgpackJSON(b []byte) ([]byte, error) {
	r := bytes.NewReader(b)
	var v any
	if err := msgpack.NewDecoder(r).Decode(&v); err != nil {
		return nil, err
	}
	if r.Len() > 0 {
		return nil, fmt.Errorf("%d bytes after the MessagePack value", r.Len())
	}
	return json.Marshal(jsonable(v))
}

var cborDec, _ = cbor.DecOptions{DefaultMapType: reflect.TypeOf(map[string]any(nil))}.DecMode()

func cborJSON(b []byte) ([]byte, error) {
	var v any
	if err := cborDec.Unmarshal(b, &v); err != nil {
		return nil, err
	}
	return json.Marshal(jsonable(v))
}

// jsonable is a decoded value as JSON can write it: fixed bytes as bytes
// (base64), decimals and durations as text, maps keyed by text.
func jsonable(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case map[string]any:
		for k, e := range x {
			x[k] = jsonable(e)
		}
		return x
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			out[fmt.Sprint(k)] = jsonable(e)
		}
		return out
	case []any:
		for i, e := range x {
			x[i] = jsonable(e)
		}
		return x
	case *big.Rat:
		s := x.FloatString(18)
		if strings.Contains(s, ".") {
			s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		}
		return s
	case time.Duration:
		return x.String()
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Array && rv.Type().Elem().Kind() == reflect.Uint8 {
		b := make([]byte, rv.Len())
		reflect.Copy(reflect.ValueOf(b), rv)
		return b
	}
	return v
}

// message is r as the UI gets it: key and value read, then masked (AC5).
func (c *codec) message(ctx context.Context, r *kgo.Record) Message {
	m := Message{At: r.Timestamp.UnixMilli(), Topic: r.Topic, Partition: r.Partition, Offset: r.Offset, Size: len(r.Value)}
	key := side{none: true}
	if r.Key != nil {
		key = c.decode(ctx, r.Key, c.serde.Key, c.serde.KeyType)
	}
	val := c.decode(ctx, r.Value, c.serde.Value, c.serde.ValueType)
	m.Masked = c.mask(r.Topic, &key, &val)
	if !key.none {
		m.Key, m.KeyBin, m.KeyFormat, m.KeySchema, m.KeyError = key.text, key.bin, key.format, key.schema, key.err
	}
	m.Value, m.Cut = cutText(val.text)
	m.ValueBin, m.ValueFormat, m.ValueSchema, m.ValueError = val.bin, val.format, val.schema, val.err
	for _, h := range r.Headers {
		v, bin := shown(h.Value)
		m.Headers = append(m.Headers, Header{Key: h.Key, Value: v, Bin: bin})
	}
	return m
}

// cutText is s cut to maxValue bytes, at a rune's start.
func cutText(s string) (string, bool) {
	if len(s) <= maxValue {
		return s, false
	}
	n := maxValue
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n], true
}

// ---------- writing ----------

// encode is text sent as format (AC4), or why it doesn't fit, before anything
// is sent; what ("the key", "the value") says which in the errors.
func encode(ctx context.Context, s Spec, what, text string, escaped bool, format string, pick *SchemaPick) ([]byte, error) {
	switch format {
	case "", FormatString:
		return bytesOf(text, escaped), nil
	case FormatJSON:
		if !json.Valid([]byte(text)) {
			return nil, fmt.Errorf("%s isn't JSON", what)
		}
		return []byte(text), nil
	case FormatAvro, FormatProtobuf, FormatJSONSchema:
	default:
		return nil, fmt.Errorf("%s can't be sent as %s — %s", what, format, strings.Join(SendFormats, ", "))
	}
	if pick == nil || strings.TrimSpace(pick.Subject) == "" {
		return nil, fmt.Errorf("choose the subject to send %s with", what)
	}
	r, err := needRegistry(s)
	if err != nil {
		return nil, err
	}
	defer r.close()
	ver := pick.Version
	if ver <= 0 {
		ver = -1
	}
	ss, err := r.cl.SchemaByVersion(ctx, pick.Subject, ver)
	if err != nil {
		return nil, r.fail(err)
	}
	schema := fmt.Sprintf("%s v%d", ss.Subject, ss.Version)
	if got := formatOf(ss.Type); got != format {
		return nil, fmt.Errorf("%s is a %s schema, not %s", schema, ss.Type, format)
	}
	sch := r.compile(ctx, ss.ID, ss.Schema)
	if sch.err != nil {
		return nil, fmt.Errorf("%s: %w", schema, sch.err)
	}
	var idx []int
	var payload []byte
	switch format {
	case FormatAvro:
		var doc any
		if doc, err = parseDoc([]byte(text)); err == nil {
			var v any
			if v, err = avroValue(sch.avro, doc, ""); err == nil {
				payload, err = avro.Marshal(sch.avro, v)
			}
		}
	case FormatProtobuf:
		var md protoreflect.MessageDescriptor
		if idx, md, err = protoFind(sch.proto, pick.Message); err == nil {
			m := dynamicpb.NewMessage(md)
			if err = protojson.Unmarshal([]byte(text), m); err == nil {
				payload, err = proto.Marshal(m)
			}
		}
	default:
		var inst any
		if inst, err = jsonschema.UnmarshalJSON(strings.NewReader(text)); err == nil {
			if err = sch.json.Validate(inst); err == nil {
				payload = []byte(text)
			}
		}
	}
	if err != nil {
		return nil, fmt.Errorf("%s doesn't fit %s: %w", what, schema, err)
	}
	var h sr.ConfluentHeader
	b, _ := h.AppendEncode(nil, ss.ID, idx)
	return append(b, payload...), nil
}

// avroValue is the JSON value v as hamba/avro writes schema s: numbers in
// the schema's own types, a union as {branch: value}, bytes from base64,
// times from RFC 3339 or numbers — or where v doesn't fit s.
func avroValue(s avro.Schema, v any, at string) (any, error) {
	if ref, ok := s.(*avro.RefSchema); ok {
		s = ref.Schema()
	}
	bad := func() error { return fmt.Errorf("%s: want %s, got %s", whereOf(at), avroName(s), jsonKind(v)) }
	switch s := s.(type) {
	case *avro.NullSchema:
		if v == nil {
			return nil, nil
		}
	case *avro.RecordSchema:
		m, ok := v.(map[string]any)
		if !ok {
			return nil, bad()
		}
		out := make(map[string]any, len(m))
		for _, f := range s.Fields() {
			x, ok := m[f.Name()]
			if !ok {
				if f.HasDefault() {
					continue // hamba/avro writes the default
				}
				return nil, fmt.Errorf("%s: missing field %s", whereOf(at), f.Name())
			}
			cv, err := avroValue(f.Type(), x, at+"."+f.Name())
			if err != nil {
				return nil, err
			}
			out[f.Name()] = cv
		}
		for k := range m {
			if !slices.ContainsFunc(s.Fields(), func(f *avro.Field) bool { return f.Name() == k }) {
				return nil, fmt.Errorf("%s: %s has no field %s", whereOf(at), s.FullName(), k)
			}
		}
		return out, nil
	case *avro.EnumSchema:
		if str, ok := v.(string); ok && slices.Contains(s.Symbols(), str) {
			return str, nil
		}
	case *avro.ArraySchema:
		xs, ok := v.([]any)
		if !ok {
			return nil, bad()
		}
		out := make([]any, len(xs))
		for i, x := range xs {
			cv, err := avroValue(s.Items(), x, at+"."+strconv.Itoa(i))
			if err != nil {
				return nil, err
			}
			out[i] = cv
		}
		return out, nil
	case *avro.MapSchema:
		m, ok := v.(map[string]any)
		if !ok {
			return nil, bad()
		}
		out := make(map[string]any, len(m))
		for k, x := range m {
			cv, err := avroValue(s.Values(), x, at+"."+k)
			if err != nil {
				return nil, err
			}
			out[k] = cv
		}
		return out, nil
	case *avro.UnionSchema:
		if m, ok := v.(map[string]any); ok && len(m) == 1 { // Avro's own JSON: {"branch": value}
			for name, x := range m {
				if b, _ := s.Types().Get(name); b != nil {
					cv, err := avroValue(b, x, at)
					if err != nil {
						return nil, err
					}
					return map[string]any{name: cv}, nil
				}
			}
		}
		for _, b := range s.Types() { // the bare value: the first branch it fits
			if cv, err := avroValue(b, v, at); err == nil {
				return map[string]any{avroName(b): cv}, nil
			}
		}
	case *avro.FixedSchema:
		if _, ok := s.Logical().(*avro.DecimalLogicalSchema); ok {
			if r, ok := ratOf(v); ok {
				return r, nil
			}
			return nil, bad()
		}
		if b, ok := bytesFrom(v); ok && len(b) == s.Size() {
			arr := reflect.New(reflect.ArrayOf(s.Size(), reflect.TypeOf(byte(0)))).Elem()
			reflect.Copy(arr, reflect.ValueOf(b))
			return arr.Interface(), nil
		}
	case *avro.PrimitiveSchema:
		return avroPrimitive(s, v, bad)
	default:
		return nil, fmt.Errorf("%s: Avro %s isn't supported", whereOf(at), s.Type())
	}
	return nil, bad()
}

func avroPrimitive(s *avro.PrimitiveSchema, v any, bad func() error) (any, error) {
	var lt avro.LogicalType
	if l := s.Logical(); l != nil {
		lt = l.Type()
	}
	switch s.Type() {
	case avro.Boolean:
		if b, ok := v.(bool); ok {
			return b, nil
		}
	case avro.String:
		if str, ok := v.(string); ok {
			return str, nil
		}
	case avro.Bytes:
		if lt == avro.Decimal {
			if r, ok := ratOf(v); ok {
				return r, nil
			}
		} else if b, ok := bytesFrom(v); ok {
			return b, nil
		}
	case avro.Int:
		switch lt {
		case avro.Date:
			if t, ok := timeOf(v, 24*time.Hour); ok {
				return t, nil
			}
		case avro.TimeMillis:
			if d, ok := durationOf(v, time.Millisecond); ok {
				return d, nil
			}
		default:
			if n, ok := intOf(v); ok && n >= math.MinInt32 && n <= math.MaxInt32 {
				return int32(n), nil
			}
		}
	case avro.Long:
		switch lt {
		case avro.TimestampMillis, avro.LocalTimestampMillis:
			if t, ok := timeOf(v, time.Millisecond); ok {
				return t, nil
			}
		case avro.TimestampMicros, avro.LocalTimestampMicros:
			if t, ok := timeOf(v, time.Microsecond); ok {
				return t, nil
			}
		case avro.TimeMicros:
			if d, ok := durationOf(v, time.Microsecond); ok {
				return d, nil
			}
		default:
			if n, ok := intOf(v); ok {
				return n, nil
			}
		}
	case avro.Float:
		if f, ok := floatOf(v); ok {
			return float32(f), nil
		}
	case avro.Double:
		if f, ok := floatOf(v); ok {
			return f, nil
		}
	}
	return nil, bad()
}

// avroPlain unwraps what hamba/avro decodes a nullable union to ({"string": x}
// for ["null","string"]) so a value reads back as it was sent; other unions
// keep Avro's {branch: value}, which Publish takes too.
func avroPlain(s avro.Schema, v any) any {
	if ref, ok := s.(*avro.RefSchema); ok {
		s = ref.Schema()
	}
	switch s := s.(type) {
	case *avro.RecordSchema:
		if m, ok := v.(map[string]any); ok {
			for _, f := range s.Fields() {
				if x, ok := m[f.Name()]; ok {
					m[f.Name()] = avroPlain(f.Type(), x)
				}
			}
		}
	case *avro.ArraySchema:
		if xs, ok := v.([]any); ok {
			for i, x := range xs {
				xs[i] = avroPlain(s.Items(), x)
			}
		}
	case *avro.MapSchema:
		if m, ok := v.(map[string]any); ok {
			for k, x := range m {
				m[k] = avroPlain(s.Values(), x)
			}
		}
	case *avro.UnionSchema:
		if m, ok := v.(map[string]any); ok && len(m) == 1 {
			for name, x := range m {
				b, _ := s.Types().Get(name)
				if b == nil {
					return v
				}
				x = avroPlain(b, x)
				if s.Nullable() {
					return x
				}
				m[name] = x
			}
		}
	}
	return v
}

// avroName is the name a union knows its branch s by.
func avroName(s avro.Schema) string {
	if ref, ok := s.(*avro.RefSchema); ok {
		s = ref.Schema()
	}
	if n, ok := s.(avro.NamedSchema); ok {
		return n.FullName()
	}
	name := string(s.Type())
	if l, ok := s.(avro.LogicalTypeSchema); ok && l.Logical() != nil {
		name += "." + string(l.Logical().Type())
	}
	return name
}

func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case json.Number:
		return "a number"
	case string:
		return "a string"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

func whereOf(at string) string {
	if at == "" {
		return "the root"
	}
	return strings.TrimPrefix(at, ".")
}

func intOf(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return i, err == nil
}

func floatOf(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

func timeOf(v any, unit time.Duration) (time.Time, bool) {
	switch x := v.(type) {
	case string:
		t, err := time.Parse(time.RFC3339Nano, x)
		if err != nil {
			t, err = time.Parse(time.DateOnly, x)
		}
		return t, err == nil
	case json.Number:
		n, err := x.Int64()
		return time.Unix(0, 0).UTC().Add(time.Duration(n) * unit), err == nil
	}
	return time.Time{}, false
}

func durationOf(v any, unit time.Duration) (time.Duration, bool) {
	switch x := v.(type) {
	case string:
		d, err := time.ParseDuration(x)
		return d, err == nil
	case json.Number:
		n, err := x.Int64()
		return time.Duration(n) * unit, err == nil
	}
	return 0, false
}

func ratOf(v any) (*big.Rat, bool) {
	var str string
	switch x := v.(type) {
	case string:
		str = x
	case json.Number:
		str = x.String()
	default:
		return nil, false
	}
	return new(big.Rat).SetString(str)
}

func bytesFrom(v any) ([]byte, bool) {
	str, ok := v.(string)
	if !ok {
		return nil, false
	}
	b, err := base64.StdEncoding.DecodeString(str)
	return b, err == nil
}
