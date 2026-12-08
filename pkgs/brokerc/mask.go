package brokerc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// What a Kafka connection keeps for reading its messages (US-P111.2.2), in
// its parameters next to its services:
//
//	mask.N.topic  a regular expression the topic must match ("": every topic)
//	mask.N.path   the field, dot-separated, * for any key or element ("": the whole key or value)
//	mask.N.how    stars (***, the default), remove, or ends (the first and last characters kept)
//	mask.N.on     value (the default) or key
//	proto.N.name  a .proto file Protobuf (file .proto) reads with; proto.N.text its source
//
// The masking rules apply on the server to every Read and Tail, and to what
// is built on them (Export): what they hide never leaves it (AC5).

const (
	MaskStars  = "stars"
	MaskRemove = "remove"
	MaskEnds   = "ends"
)

// MaskRule is a masking rule as saved.
type MaskRule struct {
	Topic string `json:"topic"`
	Path  string `json:"path"`
	How   string `json:"how"`
	On    string `json:"on"`
}

// ProtoFile is a .proto file of the connection.
type ProtoFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// SerdeConfig is a connection's masking rules and .proto files. Types lists
// the messages the files define (TypesError: why they don't compile).
type SerdeConfig struct {
	Masks      []MaskRule  `json:"masks"`
	Protos     []ProtoFile `json:"protos"`
	Types      []string    `json:"types"`
	TypesError string      `json:"typesError,omitempty"`
}

// numbered is the N of every prefix.N.<field>, in order.
func numbered(q url.Values, prefix string) []int {
	seen := map[int]bool{}
	for k := range q {
		rest, ok := strings.CutPrefix(k, prefix+".")
		if !ok {
			continue
		}
		n, _, ok := strings.Cut(rest, ".")
		if i, err := strconv.Atoi(n); ok && err == nil {
			seen[i] = true
		}
	}
	ns := make([]int, 0, len(seen))
	for n := range seen {
		ns = append(ns, n)
	}
	sort.Ints(ns)
	return ns
}

func serdeConfigOf(params string) (SerdeConfig, error) {
	q, err := url.ParseQuery(params)
	if err != nil {
		return SerdeConfig{}, fmt.Errorf("the connection parameters: %w", err)
	}
	c := SerdeConfig{Masks: []MaskRule{}, Protos: []ProtoFile{}, Types: []string{}}
	for _, n := range numbered(q, "mask") {
		p := "mask." + strconv.Itoa(n) + "."
		c.Masks = append(c.Masks, MaskRule{Topic: q.Get(p + "topic"), Path: q.Get(p + "path"), How: q.Get(p + "how"), On: q.Get(p + "on")})
	}
	for _, n := range numbered(q, "proto") {
		p := "proto." + strconv.Itoa(n) + "."
		c.Protos = append(c.Protos, ProtoFile{Name: q.Get(p + "name"), Text: q.Get(p + "text")})
	}
	return c, nil
}

// SerdeConfigOf is the masking rules and .proto files a connection's
// parameters hold, with the messages the files define.
func SerdeConfigOf(ctx context.Context, params string) (SerdeConfig, error) {
	c, err := serdeConfigOf(params)
	if err != nil || len(c.Protos) == 0 {
		return c, err
	}
	fs, err := compileFiles(ctx, c.Protos)
	if err != nil {
		c.TypesError = err.Error()
		return c, nil
	}
	for _, f := range fs {
		c.Types = append(c.Types, messageNames(f.Messages())...)
	}
	return c, nil
}

func messageNames(msgs protoreflect.MessageDescriptors) []string {
	var out []string
	for i := range msgs.Len() {
		md := msgs.Get(i)
		if md.IsMapEntry() {
			continue
		}
		out = append(out, string(md.FullName()))
		out = append(out, messageNames(md.Messages())...)
	}
	return out
}

// WithSerdeConfig is params with its masking rules and .proto files
// replaced by c's, everything else as it was. A rule that can't be read or a
// file that doesn't compile is an error, and nothing changes.
func WithSerdeConfig(ctx context.Context, params string, c SerdeConfig) (string, error) {
	q, err := url.ParseQuery(params)
	if err != nil {
		return "", fmt.Errorf("the connection parameters: %w", err)
	}
	if _, err := c.rules(); err != nil {
		return "", err
	}
	files := make([]ProtoFile, len(c.Protos))
	for i, f := range c.Protos {
		f.Name = strings.TrimSpace(f.Name)
		if !strings.HasSuffix(f.Name, ".proto") || len(f.Name) == len(".proto") {
			return "", fmt.Errorf("file %d: name it like orders.proto", i+1)
		}
		if slices.ContainsFunc(files[:i], func(o ProtoFile) bool { return o.Name == f.Name }) {
			return "", fmt.Errorf("two files are named %s", f.Name)
		}
		files[i] = f
	}
	if len(files) > 0 {
		if _, err := compileFiles(ctx, files); err != nil {
			return "", err
		}
	}
	for k := range q {
		if strings.HasPrefix(k, "mask.") || strings.HasPrefix(k, "proto.") {
			delete(q, k)
		}
	}
	for i, r := range c.Masks {
		p := "mask." + strconv.Itoa(i+1) + "."
		how := r.How
		if how == "" {
			how = MaskStars
		}
		q.Set(p+"how", how) // always there: a rule with every other field empty still masks
		for k, v := range map[string]string{"topic": r.Topic, "path": r.Path, "on": r.On} {
			if v = strings.TrimSpace(v); v != "" {
				q.Set(p+k, v)
			}
		}
	}
	for i, f := range files {
		p := "proto." + strconv.Itoa(i+1) + "."
		q.Set(p+"name", f.Name)
		q.Set(p+"text", f.Text)
	}
	return q.Encode(), nil
}

// maskRule is a MaskRule ready to apply.
type maskRule struct {
	topic *regexp.Regexp // nil: every topic
	path  []string       // nil: the whole key or value
	how   string
	key   bool
}

func (c SerdeConfig) rules() ([]maskRule, error) {
	out := make([]maskRule, 0, len(c.Masks))
	for i, m := range c.Masks {
		n := i + 1
		r := maskRule{how: m.How}
		switch m.How {
		case "":
			r.how = MaskStars
		case MaskStars, MaskRemove, MaskEnds:
		default:
			return nil, fmt.Errorf("masking rule %d: how=%s? stars, remove or ends", n, m.How)
		}
		switch m.On {
		case "", "value":
		case "key":
			r.key = true
		default:
			return nil, fmt.Errorf("masking rule %d: on=%s? value or key", n, m.On)
		}
		if t := strings.TrimSpace(m.Topic); t != "" {
			re, err := regexp.Compile(t)
			if err != nil {
				return nil, fmt.Errorf("masking rule %d: the topic pattern: %w", n, err)
			}
			r.topic = re
		}
		if p := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(m.Path), "$"), "."); p != "" {
			r.path = strings.Split(p, ".")
			if slices.Contains(r.path, "") {
				return nil, fmt.Errorf("masking rule %d: the path %q has an empty part", n, m.Path)
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// mask hides what c's rules for topic name in key and value; it says whether one applied.
func (c *codec) mask(topic string, key, value *side) bool {
	hit := false
	for _, r := range c.masks {
		if r.topic != nil && !r.topic.MatchString(topic) {
			continue
		}
		s := value
		if r.key {
			s = key
		}
		if s.none {
			continue
		}
		s.mask(r)
		hit = true
	}
	return hit
}

func (s *side) mask(r maskRule) {
	if s.doc == nil && s.format == FormatString && !s.bin {
		if d, err := parseDoc([]byte(s.text)); err == nil {
			s.doc = d // JSON read as String: its fields can be found
		}
	}
	switch s.doc.(type) {
	case map[string]any, []any:
		if r.path != nil {
			s.doc = maskAt(s.doc, r.path, r.how)
			s.text = render(s.doc)
			return
		}
	}
	// The whole key or value; also when a field is named but this isn't a JSON
	// document to find it in (Hex, String of Avro…): then nothing of it is shown.
	how := r.how
	if r.path != nil && how == MaskEnds {
		how = MaskStars
	}
	s.text, s.doc, s.bin, s.err = hidden(s.text, how), nil, false, ""
}

// maskAt masks what path names in v; an array whose step isn't an index or *
// has each element masked.
func maskAt(v any, path []string, how string) any {
	head, last := path[0], len(path) == 1
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			if head != "*" && head != k {
				continue
			}
			switch {
			case !last:
				x[k] = maskAt(e, path[1:], how)
			case how == MaskRemove:
				delete(x, k)
			default:
				x[k] = hidden(textOf(e), how)
			}
		}
	case []any:
		if _, err := strconv.Atoi(head); err != nil && head != "*" {
			for i, e := range x {
				x[i] = maskAt(e, path, how)
			}
			return x
		}
		out := make([]any, 0, len(x))
		for i, e := range x {
			switch {
			case head != "*" && head != strconv.Itoa(i):
				out = append(out, e)
			case !last:
				out = append(out, maskAt(e, path[1:], how))
			case how != MaskRemove:
				out = append(out, hidden(textOf(e), how))
			}
		}
		return out
	}
	return v
}

func hidden(s, how string) string {
	switch how {
	case MaskRemove:
		return ""
	case MaskEnds:
		if r := []rune(s); len(r) > 2 {
			return string(r[0]) + "***" + string(r[len(r)-1])
		}
	}
	return "***"
}

func textOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}
