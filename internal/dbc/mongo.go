package dbc

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MongoDB in the Database tool: databases are the tree's schemas and
// collections its tables. A page of documents shows as rows (top-level fields
// as columns, values written as mongosh writes them — ObjectId("…"),
// ISODate("…"), { … }); edits are saved by _id. Query tabs take mongosh
// commands (db.<collection>.find(…).sort(…), aggregate, insertOne, show, use…),
// parsed here and run as server commands — no mongosh needed.

// mongoDialer: a DialFunc as the driver's dialer.
type mongoDialer DialFunc

func (d mongoDialer) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	return d(ctx, network, addr)
}

func openMongo(ctx context.Context, s Spec) (*DB, error) {
	params, err := url.ParseQuery(strings.TrimPrefix(strings.TrimSpace(s.Params), "?"))
	if err != nil {
		return nil, fmt.Errorf("the connection parameters should be name=value pairs joined by &: %w", err)
	}
	scheme, host := "mongodb", s.Host
	if host == "" {
		host = "127.0.0.1"
	}
	if params.Get("srv") == "true" {
		params.Del("srv")
		scheme = "mongodb+srv"
	} else if !strings.Contains(host, ",") { // several hosts (a replica set) carry their own ports
		port := s.Port
		if port == 0 {
			port = DefaultPort(MongoDB)
		}
		host = net.JoinHostPort(host, strconv.Itoa(port))
	}
	if params.Get("serverSelectionTimeoutMS") == "" {
		params.Set("serverSelectionTimeoutMS", "15000")
	}
	if params.Get("appName") == "" {
		params.Set("appName", "Melaio")
	}
	// No database in the path: users sign in against admin unless authSource says otherwise.
	u := url.URL{Scheme: scheme, Host: host, Path: "/", RawQuery: params.Encode()}
	if s.User != "" {
		u.User = url.UserPassword(s.User, s.Password)
	}
	opts := options.Client().ApplyURI(u.String())
	if s.Dial != nil {
		opts.SetDialer(mongoDialer(s.Dial))
	}
	c, err := mongo.Connect(opts)
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := c.Ping(pctx, nil); err != nil {
		_ = c.Disconnect(context.Background())
		if pctx.Err() != nil && ctx.Err() == nil {
			return nil, errors.New("the database didn't answer in time")
		}
		return nil, err
	}
	db := s.Database
	if db == "" {
		db = "test"
	}
	return &DB{driver: MongoDB, mongo: c, mdb: db, mcur: map[string]string{}}, nil
}

// IsMongo: a MongoDB connection, whose databases are sessions' places rather than connections of their own.
func (d *DB) IsMongo() bool { return d.mongo != nil }

// kv makes a document from key, value pairs, in order.
func kv(pairs ...any) bson.D {
	d := make(bson.D, 0, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		d = append(d, bson.E{Key: pairs[i].(string), Value: pairs[i+1]})
	}
	return d
}

// sortDoc is a find command's sort: the columns, in order.
func sortDoc(sorts []Sort) bson.D {
	d := make(bson.D, 0, len(sorts))
	for _, s := range sorts {
		dir := 1
		if s.Desc {
			dir = -1
		}
		d = append(d, bson.E{Key: s.Col, Value: dir})
	}
	return d
}

func get(d bson.D, key string) any {
	v, _ := lookup(d, key)
	return v
}

func lookup(d bson.D, key string) (any, bool) {
	for _, e := range d {
		if e.Key == key {
			return e.Value, true
		}
	}
	return nil, false
}

func asA(v any) bson.A {
	a, _ := v.(bson.A)
	return a
}

func toInt(v any) int64 {
	switch x := v.(type) {
	case int32:
		return int64(x)
	case int64:
		return x
	case float64:
		return int64(x)
	}
	return 0
}

func docsOf(a bson.A) []bson.D {
	out := make([]bson.D, 0, len(a))
	for _, x := range a {
		if d, ok := x.(bson.D); ok {
			out = append(out, d)
		}
	}
	return out
}

// cmd runs a command on a database and gives its answer.
func (d *DB) cmd(ctx context.Context, db string, c bson.D) (bson.D, error) {
	var out bson.D
	err := d.mongo.Database(db).RunCommand(ctx, c).Decode(&out)
	return out, err
}

// cursor runs a command that answers with a cursor (find, aggregate, list…)
// and reads at most max documents (more: there were more).
func (d *DB) cursor(ctx context.Context, db string, c bson.D, max int) ([]bson.D, bool, error) {
	cur, err := d.mongo.Database(db).RunCommandCursor(ctx, c)
	if err != nil {
		return nil, false, err
	}
	defer cur.Close(context.Background())
	var out []bson.D
	for cur.Next(ctx) {
		if len(out) >= max {
			return out, true, nil
		}
		var doc bson.D
		if err := cur.Decode(&doc); err != nil {
			return out, false, err
		}
		out = append(out, doc)
	}
	return out, false, cur.Err()
}

// writeErr is the first error a write command reported (it answers ok even when a write failed).
func writeErr(r bson.D) error {
	if we := asA(get(r, "writeErrors")); len(we) > 0 {
		if e, ok := we[0].(bson.D); ok {
			return errors.New(str(get(e, "errmsg")))
		}
		return errors.New("the server refused the write")
	}
	if wc, ok := get(r, "writeConcernError").(bson.D); ok {
		return errors.New(str(get(wc, "errmsg")))
	}
	return nil
}

func (d *DB) mgInfo(ctx context.Context) (string, string) {
	r, err := d.cmd(ctx, "admin", kv("buildInfo", 1))
	if err != nil {
		return "", d.mdb
	}
	return str(get(r, "version")), d.mdb
}

func (d *DB) mgTree(ctx context.Context) ([]Schema, error) {
	var names []string
	if r, err := d.cmd(ctx, "admin", kv("listDatabases", 1, "nameOnly", true, "authorizedDatabases", true)); err == nil {
		for _, x := range docsOf(asA(get(r, "databases"))) {
			if n := str(get(x, "name")); n != "local" && n != "config" {
				names = append(names, n)
			}
		}
	}
	if !slices.Contains(names, d.mdb) { // a user may only see its own
		names = append(names, d.mdb)
	}
	sort.Strings(names)
	out := make([]Schema, 0, len(names))
	for _, n := range names {
		s := Schema{Name: n, Current: n == d.mdb, Objects: []Object{}}
		cols, _, err := d.cursor(ctx, n, kv("listCollections", 1, "nameOnly", true, "authorizedCollections", true), 100000)
		if err != nil {
			if n == d.mdb {
				return nil, err
			}
			continue
		}
		for _, c := range cols {
			name := str(get(c, "name"))
			if strings.HasPrefix(name, "system.") {
				continue
			}
			kind := "table"
			if str(get(c, "type")) == "view" {
				kind = "view"
			}
			s.Objects = append(s.Objects, Object{Name: name, Kind: kind})
		}
		sort.Slice(s.Objects, func(i, j int) bool { return s.Objects[i].Name < s.Objects[j].Name })
		out = append(out, s)
	}
	return out, nil
}

// mgTable: a collection's fields (from a sample of 200 documents), its indexes, and the commands that make it.
func (d *DB) mgTable(ctx context.Context, db, coll string) (TableInfo, error) {
	t := TableInfo{Schema: db, Name: coll, Kind: "table"}
	spec, _, err := d.cursor(ctx, db, kv("listCollections", 1, "filter", kv("name", coll)), 1)
	if err != nil {
		return t, err
	}
	if len(spec) == 0 {
		return t, fmt.Errorf("%s isn't there anymore", coll)
	}
	if str(get(spec[0], "type")) == "view" {
		t.Kind = "view"
	}
	docs, _, err := d.cursor(ctx, db, kv("find", coll, "limit", int64(200)), 200)
	if err != nil {
		return t, err
	}
	t.Columns = sampleFields(docs)
	var idx []bson.D
	if t.Kind == "table" {
		if idx, _, err = d.cursor(ctx, db, kv("listIndexes", coll), 1000); err != nil {
			return t, err
		}
		for _, x := range idx {
			name := str(get(x, "name"))
			unique, _ := get(x, "unique").(bool)
			ix := Index{Name: name, Unique: unique || name == "_id_", Primary: name == "_id_"}
			keys, _ := get(x, "key").(bson.D)
			for _, k := range keys {
				c := k.Key
				if s, ok := k.Value.(string); ok {
					c += " (" + s + ")"
				} else if toInt(k.Value) < 0 {
					c += " (desc)"
				}
				ix.Columns = append(ix.Columns, c)
			}
			t.Indexes = append(t.Indexes, ix)
		}
	}
	t.DDL = mgDDL(coll, spec[0], idx)
	return t, nil
}

func sampleFields(docs []bson.D) []Column {
	type stat struct {
		n     int
		types []string
		null  bool
	}
	var order []string
	seen := map[string]*stat{}
	for _, doc := range docs {
		for _, e := range doc {
			s := seen[e.Key]
			if s == nil {
				s = &stat{}
				seen[e.Key] = s
				order = append(order, e.Key)
			}
			s.n++
			if e.Value == nil {
				s.null = true
			} else if t := bsonType(e.Value); !slices.Contains(s.types, t) {
				s.types = append(s.types, t)
			}
		}
	}
	sort.SliceStable(order, func(i, j int) bool { return order[i] == "_id" && order[j] != "_id" })
	cols := make([]Column, 0, len(order))
	for _, k := range order {
		s := seen[k]
		c := Column{Name: k, Type: strings.Join(s.types, " | "), Nullable: s.null || s.n < len(docs)}
		if c.Type == "" {
			c.Type = "null"
		}
		if s.n < len(docs) {
			c.Comment = fmt.Sprintf("in %d of %d sampled documents", s.n, len(docs))
		}
		cols = append(cols, c)
	}
	return cols
}

func bsonType(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case int32:
		return "int"
	case int64:
		return "long"
	case float64:
		return "double"
	case bool:
		return "bool"
	case bson.ObjectID:
		return "objectId"
	case bson.DateTime:
		return "date"
	case bson.Decimal128:
		return "decimal"
	case bson.D, bson.M:
		return "object"
	case bson.A:
		return "array"
	case bson.Binary:
		return "binData"
	case bson.Timestamp:
		return "timestamp"
	case bson.Regex:
		return "regex"
	}
	return fmt.Sprintf("%T", v)
}

func mgDDL(coll string, spec bson.D, idx []bson.D) string {
	opts, _ := get(spec, "options").(bson.D)
	if str(get(spec, "type")) == "view" {
		return fmt.Sprintf("db.createView(%s, %s, %s);", jsonStr(coll), jsonStr(str(get(opts, "viewOn"))), shellText(get(opts, "pipeline")))
	}
	var b strings.Builder
	if len(opts) > 0 {
		fmt.Fprintf(&b, "db.createCollection(%s, %s);", jsonStr(coll), shellText(opts))
	} else {
		fmt.Fprintf(&b, "db.createCollection(%s);", jsonStr(coll))
	}
	for _, x := range idx {
		if str(get(x, "name")) == "_id_" {
			continue
		}
		o := bson.D{}
		for _, e := range x {
			if e.Key != "v" && e.Key != "key" && e.Key != "ns" {
				o = append(o, e)
			}
		}
		fmt.Fprintf(&b, "\ndb.getCollection(%s).createIndex(%s, %s);", jsonStr(coll), shellText(get(x, "key")), shellText(o))
	}
	return b.String()
}

// parseFilter reads a filter typed above the grid ("" = every document).
func parseFilter(s string) (bson.D, error) {
	s = strings.TrimRight(strings.TrimSpace(s), ";")
	if s == "" {
		return bson.D{}, nil
	}
	v, err := ParseValue(s)
	if err != nil {
		return nil, err
	}
	f, ok := v.(bson.D)
	if !ok {
		return nil, errors.New("a filter is a document: { field: value }")
	}
	return f, nil
}

func (d *DB) mgRows(ctx context.Context, q RowsReq) (Result, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 200
	}
	limit = min(limit, MaxRows)
	filter, err := parseFilter(q.Where)
	if err != nil {
		return Result{}, err
	}
	c := kv("find", q.Table, "filter", filter, "skip", int64(max(q.Offset, 0)), "limit", int64(limit+1))
	if sorts := sortsOf(q.Order, q.Desc, q.Sorts); len(sorts) > 0 {
		c = append(c, bson.E{Key: "sort", Value: sortDoc(sorts)})
	}
	start := time.Now()
	docs, _, err := d.cursor(ctx, q.Schema, c, limit+1)
	if err != nil {
		return Result{}, err
	}
	var r Result
	if q.Docs {
		r = wholeDocs(docs, limit)
	} else {
		r = docsResult(docs, limit)
		r.Shell = nil // the grid only reads the rows
	}
	r.Statement = fmt.Sprintf("db.getCollection(%s).find(%s)", jsonStr(q.Table), shellText(filter))
	r.Ms = time.Since(start).Milliseconds()
	return r, nil
}

func (d *DB) mgCount(ctx context.Context, q RowsReq) (int64, error) {
	filter, err := parseFilter(q.Where)
	if err != nil {
		return 0, err
	}
	r, err := d.cmd(ctx, q.Schema, kv("count", q.Table, "query", filter))
	return toInt(get(r, "n")), err
}

// docsResult lays documents out as rows: their top-level fields as columns, in the order first seen.
func docsResult(docs []bson.D, limit int) Result {
	r := Result{Columns: []ResultCol{}, Rows: [][]any{}, Query: true}
	if len(docs) > limit {
		docs, r.More = docs[:limit], true
	}
	at := map[string]int{}
	for _, doc := range docs {
		for _, e := range doc {
			if _, ok := at[e.Key]; !ok {
				at[e.Key] = len(r.Columns)
				r.Columns = append(r.Columns, ResultCol{Name: e.Key})
			}
		}
	}
	r.Shell = make([]string, 0, len(docs))
	for _, doc := range docs {
		row := make([]any, len(r.Columns))
		for _, e := range doc {
			i := at[e.Key]
			row[i] = mongoCell(e.Value)
			if r.Columns[i].Type == "" && e.Value != nil {
				r.Columns[i].Type = bsonType(e.Value)
			}
		}
		r.Rows = append(r.Rows, row)
		r.Shell = append(r.Shell, shellText(doc))
	}
	return r
}

// wholeDocs: each document as one cell, as mongosh writes it — its fields in
// order, the missing ones left out (the Documents view).
func wholeDocs(docs []bson.D, limit int) Result {
	r := Result{Columns: []ResultCol{{Name: "document", Type: "object"}}, Rows: [][]any{}, Query: true}
	if len(docs) > limit {
		docs, r.More = docs[:limit], true
	}
	for _, doc := range docs {
		r.Rows = append(r.Rows, []any{shellText(doc)})
	}
	return r
}

func valueResult(name string, v any) Result {
	return Result{Columns: []ResultCol{{Name: name, Type: bsonType(v)}}, Rows: [][]any{{mongoCell(v)}}, Query: true, Shell: []string{shellText(v)}}
}

// mongoCell is a value as a cell shows it: text, numbers and booleans as
// they are; everything else as mongosh writes it.
func mongoCell(v any) any {
	switch x := v.(type) {
	case nil, string, bool:
		return x
	case int32:
		return int64(x)
	case int64:
		if x > maxSafe || x < -maxSafe {
			return shellText(x)
		}
		return x
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return shellText(x)
		}
		return x
	}
	return shellText(v)
}

// shellText writes a value as mongosh does; ParseValue reads it back.
func shellText(v any) string {
	var b strings.Builder
	writeShell(&b, v)
	return b.String()
}

func writeShell(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case string:
		b.WriteString(jsonStr(x))
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int32:
		b.WriteString(strconv.FormatInt(int64(x), 10))
	case int64:
		switch {
		case x > maxSafe || x < -maxSafe:
			fmt.Fprintf(b, "NumberLong(%q)", strconv.FormatInt(x, 10))
		case x >= math.MinInt32 && x <= math.MaxInt32:
			fmt.Fprintf(b, "NumberLong(%d)", x) // a small long stays a long
		default:
			b.WriteString(strconv.FormatInt(x, 10))
		}
	case float64:
		switch {
		case math.IsNaN(x):
			b.WriteString("NaN")
		case math.IsInf(x, 1):
			b.WriteString("Infinity")
		case math.IsInf(x, -1):
			b.WriteString("-Infinity")
		case x == math.Trunc(x) && math.Abs(x) < 1e15:
			b.WriteString(strconv.FormatFloat(x, 'f', 1, 64)) // 5.0: still a double
		default:
			b.WriteString(strconv.FormatFloat(x, 'g', -1, 64))
		}
	case bson.ObjectID:
		fmt.Fprintf(b, "ObjectId(%q)", x.Hex())
	case bson.DateTime:
		fmt.Fprintf(b, "ISODate(%q)", x.Time().UTC().Format("2006-01-02T15:04:05.000Z"))
	case bson.Decimal128:
		fmt.Fprintf(b, "NumberDecimal(%q)", x.String())
	case bson.Binary:
		if x.Subtype == 4 && len(x.Data) == 16 {
			h := hex.EncodeToString(x.Data)
			fmt.Fprintf(b, "UUID(%q)", h[:8]+"-"+h[8:12]+"-"+h[12:16]+"-"+h[16:20]+"-"+h[20:])
		} else {
			fmt.Fprintf(b, "BinData(%d, %q)", x.Subtype, base64.StdEncoding.EncodeToString(x.Data))
		}
	case bson.Timestamp:
		fmt.Fprintf(b, "Timestamp(%d, %d)", x.T, x.I)
	case bson.Regex:
		b.WriteString("/" + x.Pattern + "/" + x.Options)
	case bson.D:
		if len(x) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{ ")
		for i, e := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(jsonStr(e.Key) + ": ")
			writeShell(b, e.Value)
		}
		b.WriteString(" }")
	case bson.M:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		d := make(bson.D, 0, len(keys))
		for _, k := range keys {
			d = append(d, bson.E{Key: k, Value: x[k]})
		}
		writeShell(b, d)
	case bson.A:
		b.WriteString("[")
		for i, e := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			writeShell(b, e)
		}
		b.WriteString("]")
	default:
		b.WriteString(jsonStr(fmt.Sprint(v)))
	}
}

func jsonStr(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

var shellCallRe = regexp.MustCompile(`^(ObjectId|ISODate|NumberLong|NumberInt|NumberDecimal|BinData|UUID|Timestamp)\(`)

// keyValue turns a key from the grid back into the value it was (an
// ObjectId("…") cell into an ObjectId).
func keyValue(v any) any {
	switch x := v.(type) {
	case string:
		if shellCallRe.MatchString(x) || strings.HasPrefix(x, "{") || strings.HasPrefix(x, "[") {
			if p, err := ParseValue(x); err == nil {
				return p
			}
		}
		return x
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return int64(x)
		}
	}
	return v
}

// cellValue turns what was typed in a cell into the value to save: a field
// that held text keeps text; anything else is read as mongosh reads it (text
// when it isn't a value), and a number keeps the kind the field had.
func cellValue(old any, v any) any {
	s, ok := v.(string)
	if !ok {
		if f, isNum := v.(float64); isNum {
			return sameNumber(old, f)
		}
		return v
	}
	if _, wasText := old.(string); wasText {
		return s
	}
	p, err := ParseValue(s)
	if err != nil {
		return s
	}
	switch x := p.(type) {
	case int32:
		return sameInt(old, int64(x))
	case int64:
		return sameInt(old, x)
	case float64:
		return sameNumber(old, x)
	}
	return p
}

func sameInt(old any, n int64) any {
	switch old.(type) {
	case float64:
		return float64(n)
	case int64:
		return n
	}
	if n >= math.MinInt32 && n <= math.MaxInt32 {
		return int32(n)
	}
	return n
}

func sameNumber(old any, f float64) any {
	if f != math.Trunc(f) || math.Abs(f) >= 1<<53 {
		return f
	}
	if _, wasDouble := old.(float64); wasDouble {
		return f
	}
	return sameInt(old, int64(f))
}

// mgApply saves the grid's edits by _id. Every document they touch is read
// first, so a change that can't be made stops them all; MongoDB has no
// transactions on a single server, so a write that fails midway leaves the
// ones before it saved (the error says so).
func (d *DB) mgApply(ctx context.Context, req EditReq) (int64, error) {
	if len(req.Edits) == 0 {
		return 0, nil
	}
	coll := d.mongo.Database(req.Schema).Collection(req.Table)
	fail := func(i int, op string, err error) error {
		return fmt.Errorf("change %d of %d (%s): %w", i+1, len(req.Edits), op, err)
	}
	olds := make([]bson.D, len(req.Edits))
	for i, e := range req.Edits {
		if e.Op == "insert" {
			continue
		}
		id, ok := e.Key["_id"]
		if !ok {
			return 0, fail(i, e.Op, errors.New("the document has no _id to find it by"))
		}
		var doc bson.D
		err := coll.FindOne(ctx, kv("_id", keyValue(id))).Decode(&doc)
		if errors.Is(err, mongo.ErrNoDocuments) {
			return 0, fail(i, e.Op, errors.New("the document isn't there anymore — refresh and try again — nothing was saved"))
		}
		if err != nil {
			return 0, fail(i, e.Op, err)
		}
		olds[i] = doc
	}
	var n int64
	for i, e := range req.Edits {
		var c bson.D
		switch e.Op {
		case "insert":
			doc := bson.D{}
			for _, k := range sortedKeys(e.Values) {
				doc = append(doc, bson.E{Key: k, Value: cellValue(nil, e.Values[k])})
			}
			c = kv("insert", req.Table, "documents", bson.A{doc})
		case "update":
			set := bson.D{}
			for _, k := range sortedKeys(e.Values) {
				if k == "_id" {
					return n, fail(i, e.Op, errors.New("_id can't be changed"))
				}
				old, _ := lookup(olds[i], k)
				set = append(set, bson.E{Key: k, Value: cellValue(old, e.Values[k])})
			}
			if len(set) == 0 {
				return n, fail(i, e.Op, errors.New("nothing changed"))
			}
			c = kv("update", req.Table, "updates", bson.A{kv("q", kv("_id", get(olds[i], "_id")), "u", kv("$set", set))})
		case "delete":
			c = kv("delete", req.Table, "deletes", bson.A{kv("q", kv("_id", get(olds[i], "_id")), "limit", 1)})
		default:
			return n, fail(i, e.Op, fmt.Errorf("unknown change %q", e.Op))
		}
		r, err := d.cmd(ctx, req.Schema, c)
		if err == nil {
			err = writeErr(r)
		}
		if err != nil {
			if i > 0 {
				err = fmt.Errorf("%w — the changes before it were saved", err)
			}
			return n, fail(i, e.Op, err)
		}
		n += toInt(get(r, "n"))
	}
	return n, nil
}

// ---------------------------------------------------------------- mongosh commands

type mcall struct {
	name string
	args []any
}

// mstmt is one command: show …, use …, db.<method>(…) or db.<collection>.<method>(…).<method>(…)…
type mstmt struct {
	text  string
	show  string
	use   string
	coll  string
	calls []mcall
}

func (d *DB) mgExec(ctx context.Context, session, schema, text string, limit int) ([]Result, error) {
	stmts, err := parseShell(text)
	if err != nil {
		return []Result{{Statement: strings.TrimSpace(text), Columns: []ResultCol{}, Rows: [][]any{}, Error: err.Error()}}, nil
	}
	if len(stmts) == 0 {
		return nil, errors.New("nothing to run")
	}
	if limit <= 0 {
		limit = 1000
	}
	limit = min(limit, MaxRows)
	d.mu.Lock()
	db := d.mcur[session]
	if db == "" {
		db = d.mdb
	}
	if schema != "" && d.used[session] != schema { // another database picked for the tab
		db = schema
		if d.used == nil {
			d.used = map[string]string{}
		}
		d.used[session] = schema
	}
	d.mcur[session] = db
	d.mu.Unlock()
	out := make([]Result, 0, len(stmts))
	for _, st := range stmts {
		start := time.Now()
		r, err := d.mgRun(ctx, &db, st, limit)
		r.Statement, r.Ms = st.text, time.Since(start).Milliseconds()
		if r.Columns == nil {
			r.Columns = []ResultCol{}
		}
		if r.Rows == nil {
			r.Rows = [][]any{}
		}
		if err != nil {
			r.Error = err.Error()
			out = append(out, r)
			break
		}
		out = append(out, r)
	}
	d.mu.Lock()
	if d.mcur != nil {
		d.mcur[session] = db
	}
	d.mu.Unlock()
	return out, nil
}

func (d *DB) mgRun(ctx context.Context, db *string, st mstmt, limit int) (Result, error) {
	switch {
	case st.use != "":
		*db = st.use
		return Result{Affected: -1}, nil
	case st.show == "dbs":
		r, err := d.cmd(ctx, "admin", kv("listDatabases", 1))
		if err != nil {
			return Result{}, err
		}
		return docsResult(docsOf(asA(get(r, "databases"))), limit), nil
	case st.show == "collections":
		docs, _, err := d.cursor(ctx, *db, kv("listCollections", 1, "nameOnly", true, "authorizedCollections", true), limit+1)
		if err != nil {
			return Result{}, err
		}
		return docsResult(docs, limit), nil
	case st.coll == "":
		return d.mgDBCall(ctx, *db, st.calls, limit)
	}
	return d.mgCollCall(ctx, *db, st.coll, st.calls, limit)
}

func argAt(args []any, i int) any {
	if i < len(args) {
		return args[i]
	}
	return nil
}

// explainMode reads explain's argument as mongosh does: a verbosity, or true
// for every plan's statistics.
func explainMode(a any) string {
	switch v := a.(type) {
	case string:
		if v != "" {
			return v
		}
	case bool:
		if v {
			return "allPlansExecution"
		}
	}
	return "queryPlanner"
}

// mgExplain runs a command under explain and answers with the plan as one
// JSON cell (relaxed Extended JSON) — what the Explain tool reads.
func (d *DB) mgExplain(ctx context.Context, db string, c bson.D, verbosity string) (Result, error) {
	r, err := d.cmd(ctx, db, kv("explain", c, "verbosity", verbosity))
	if err != nil {
		return Result{}, err
	}
	b, err := bson.MarshalExtJSON(r, false, false)
	if err != nil {
		return Result{}, err
	}
	return Result{Columns: []ResultCol{{Name: "explain", Type: "json"}}, Rows: [][]any{{string(b)}}, Query: true}, nil
}

func (d *DB) mgDBCall(ctx context.Context, db string, calls []mcall, limit int) (Result, error) {
	m := calls[0]
	a := argAt(m.args, 0)
	one := func(r bson.D, err error) (Result, error) {
		if err != nil {
			return Result{}, err
		}
		return docsResult([]bson.D{r}, 1), nil
	}
	done := func(_ bson.D, err error) (Result, error) { return Result{Affected: -1}, err }
	switch m.name {
	case "runCommand", "adminCommand":
		c, ok := a.(bson.D)
		if s, isText := a.(string); isText {
			c, ok = kv(s, 1), true
		}
		if !ok {
			return Result{}, fmt.Errorf("%s takes a command document: { ping: 1 }", m.name)
		}
		on := db
		if m.name == "adminCommand" {
			on = "admin"
		}
		return one(d.cmd(ctx, on, c))
	case "getCollectionNames":
		docs, _, err := d.cursor(ctx, db, kv("listCollections", 1, "nameOnly", true, "authorizedCollections", true), limit+1)
		if err != nil {
			return Result{}, err
		}
		return docsResult(docs, limit), nil
	case "getCollectionInfos":
		docs, _, err := d.cursor(ctx, db, kv("listCollections", 1), limit+1)
		if err != nil {
			return Result{}, err
		}
		return docsResult(docs, limit), nil
	case "createCollection":
		name, _ := a.(string)
		if name == "" {
			return Result{}, errors.New("createCollection takes a name: createCollection(\"orders\")")
		}
		c := kv("create", name)
		if o, ok := argAt(m.args, 1).(bson.D); ok {
			c = append(c, o...)
		}
		return done(d.cmd(ctx, db, c))
	case "createView":
		name, _ := a.(string)
		source, _ := argAt(m.args, 1).(string)
		pipe, _ := argAt(m.args, 2).(bson.A)
		if name == "" || source == "" {
			return Result{}, errors.New("createView takes a name, a source collection and a pipeline")
		}
		if pipe == nil {
			pipe = bson.A{}
		}
		return done(d.cmd(ctx, db, kv("create", name, "viewOn", source, "pipeline", pipe)))
	case "dropDatabase":
		return done(d.cmd(ctx, db, kv("dropDatabase", 1)))
	case "stats":
		return one(d.cmd(ctx, db, kv("dbStats", 1)))
	case "getName":
		return valueResult("name", db), nil
	}
	return Result{}, fmt.Errorf("db.%s(…) isn't supported here — runCommand, adminCommand, getCollectionNames, getCollectionInfos, createCollection, createView, dropDatabase, stats", m.name)
}

func (d *DB) mgCollCall(ctx context.Context, db, coll string, calls []mcall, limit int) (Result, error) {
	if len(calls) == 0 {
		return Result{}, fmt.Errorf("call a method on the collection, e.g. db.%s.find({})", coll)
	}
	// explain(…) last — or first, as mongosh also takes it (db.c.explain("executionStats").find(…)):
	// the plan instead of the documents.
	explain := ""
	if n := len(calls); n > 1 && calls[n-1].name == "explain" {
		explain, calls = explainMode(argAt(calls[n-1].args, 0)), calls[:n-1]
	} else if n > 1 && calls[0].name == "explain" {
		explain, calls = explainMode(argAt(calls[0].args, 0)), calls[1:]
	}
	m := calls[0]
	if explain != "" && m.name != "find" && m.name != "findOne" && m.name != "aggregate" {
		return Result{}, fmt.Errorf("explain() works with find and aggregate, not %s", m.name)
	}
	doc := func(i int) (bson.D, error) {
		switch v := argAt(m.args, i).(type) {
		case nil:
			return bson.D{}, nil
		case bson.D:
			return v, nil
		}
		return nil, fmt.Errorf("%s: argument %d should be a document { … }", m.name, i+1)
	}
	run := func(c bson.D) (bson.D, error) {
		r, err := d.cmd(ctx, db, c)
		if err == nil {
			err = writeErr(r)
		}
		return r, err
	}
	count := func(c bson.D) (Result, error) {
		r, err := run(c)
		if err != nil {
			return Result{}, err
		}
		return valueResult("count", get(r, "n")), nil
	}
	switch m.name {
	case "find", "findOne":
		filter, err := doc(0)
		if err != nil {
			return Result{}, err
		}
		c := kv("find", coll, "filter", filter)
		if p := argAt(m.args, 1); p != nil {
			c = append(c, bson.E{Key: "projection", Value: p})
		}
		want := 0
		if m.name == "findOne" {
			want = 1
		}
		for _, x := range calls[1:] {
			a := argAt(x.args, 0)
			switch x.name {
			case "sort", "projection", "project", "hint", "collation":
				key := x.name
				if key == "project" {
					key = "projection"
				}
				c = append(c, bson.E{Key: key, Value: a})
			case "limit":
				want = int(num(a))
			case "skip":
				c = append(c, bson.E{Key: "skip", Value: num(a)})
			case "count", "itcount", "size":
				return count(kv("count", coll, "query", filter))
			case "pretty", "toArray", "batchSize", "maxTimeMS":
			default:
				return Result{}, fmt.Errorf("%s(…) after find isn't supported here — sort, limit, skip, projection, count, explain", x.name)
			}
		}
		if explain != "" {
			if want > 0 {
				c = append(c, bson.E{Key: "limit", Value: int64(want)})
			}
			return d.mgExplain(ctx, db, c, explain)
		}
		if want > 0 && want <= limit {
			c = append(c, bson.E{Key: "limit", Value: int64(want)})
		} else {
			c = append(c, bson.E{Key: "limit", Value: int64(limit + 1)})
		}
		docs, _, err := d.cursor(ctx, db, c, limit+1)
		if err != nil {
			return Result{}, err
		}
		return docsResult(docs, limit), nil
	case "aggregate":
		pipe, ok := argAt(m.args, 0).(bson.A)
		if !ok {
			return Result{}, errors.New("aggregate takes a pipeline: [{ $match: { … } }, …]")
		}
		c := kv("aggregate", coll, "pipeline", pipe, "cursor", bson.D{})
		if explain != "" {
			return d.mgExplain(ctx, db, c, explain)
		}
		docs, _, err := d.cursor(ctx, db, c, limit+1)
		if err != nil {
			return Result{}, err
		}
		return docsResult(docs, limit), nil
	case "countDocuments", "count":
		filter, err := doc(0)
		if err != nil {
			return Result{}, err
		}
		return count(kv("count", coll, "query", filter))
	case "estimatedDocumentCount":
		return count(kv("count", coll))
	case "distinct":
		field, _ := argAt(m.args, 0).(string)
		if field == "" {
			return Result{}, errors.New("distinct takes a field name: distinct(\"status\")")
		}
		filter, err := doc(1)
		if err != nil {
			return Result{}, err
		}
		r, err := run(kv("distinct", coll, "key", field, "query", filter))
		if err != nil {
			return Result{}, err
		}
		res := Result{Columns: []ResultCol{{Name: field}}, Rows: [][]any{}, Query: true}
		for i, v := range asA(get(r, "values")) {
			if i >= limit {
				res.More = true
				break
			}
			res.Rows = append(res.Rows, []any{mongoCell(v)})
		}
		res.Shell = []string{shellText(asA(get(r, "values"))[:len(res.Rows)])}
		return res, nil
	case "insertOne", "insertMany":
		var docs bson.A
		if m.name == "insertOne" {
			one, err := doc(0)
			if err != nil {
				return Result{}, err
			}
			docs = bson.A{one}
		} else if docs, _ = argAt(m.args, 0).(bson.A); docs == nil {
			return Result{}, errors.New("insertMany takes an array of documents: [{ … }, …]")
		}
		for i, x := range docs {
			one, ok := x.(bson.D)
			if !ok {
				return Result{}, fmt.Errorf("document %d isn't a document { … }", i+1)
			}
			if _, has := lookup(one, "_id"); !has { // as mongosh does
				docs[i] = append(bson.D{{Key: "_id", Value: bson.NewObjectID()}}, one...)
			}
		}
		r, err := run(kv("insert", coll, "documents", docs))
		if err != nil {
			return Result{}, err
		}
		return Result{Affected: toInt(get(r, "n"))}, nil
	case "updateOne", "updateMany", "replaceOne":
		filter, err := doc(0)
		if err != nil {
			return Result{}, err
		}
		upd := argAt(m.args, 1)
		if upd == nil {
			return Result{}, fmt.Errorf("%s takes a filter and an update: %s({ _id: … }, { $set: { … } })", m.name, m.name)
		}
		opts, err := doc(2)
		if err != nil {
			return Result{}, err
		}
		u := kv("q", filter, "u", upd, "multi", m.name == "updateMany")
		if up, _ := get(opts, "upsert").(bool); up {
			u = append(u, bson.E{Key: "upsert", Value: true})
		}
		r, err := run(kv("update", coll, "updates", bson.A{u}))
		if err != nil {
			return Result{}, err
		}
		return Result{Affected: toInt(get(r, "nModified")) + int64(len(asA(get(r, "upserted"))))}, nil
	case "deleteOne", "deleteMany", "remove":
		filter, err := doc(0)
		if err != nil {
			return Result{}, err
		}
		lim := 0
		if m.name == "deleteOne" {
			lim = 1
		}
		r, err := run(kv("delete", coll, "deletes", bson.A{kv("q", filter, "limit", lim)}))
		if err != nil {
			return Result{}, err
		}
		return Result{Affected: toInt(get(r, "n"))}, nil
	case "createIndex":
		keys, err := doc(0)
		if err != nil || len(keys) == 0 {
			return Result{}, errors.New("createIndex takes the keys: createIndex({ email: 1 }, { unique: true })")
		}
		opts, err := doc(1)
		if err != nil {
			return Result{}, err
		}
		name, _ := get(opts, "name").(string)
		if name == "" {
			parts := make([]string, 0, len(keys))
			for _, k := range keys {
				parts = append(parts, k.Key+"_"+fmt.Sprint(k.Value))
			}
			name = strings.Join(parts, "_")
		}
		ix := kv("key", keys, "name", name)
		for _, o := range opts {
			if o.Key != "name" {
				ix = append(ix, o)
			}
		}
		if _, err := run(kv("createIndexes", coll, "indexes", bson.A{ix})); err != nil {
			return Result{}, err
		}
		return valueResult("name", name), nil
	case "dropIndex":
		if _, err := run(kv("dropIndexes", coll, "index", argAt(m.args, 0))); err != nil {
			return Result{}, err
		}
		return Result{Affected: -1}, nil
	case "getIndexes":
		docs, _, err := d.cursor(ctx, db, kv("listIndexes", coll), limit+1)
		if err != nil {
			return Result{}, err
		}
		return docsResult(docs, limit), nil
	case "drop":
		if _, err := run(kv("drop", coll)); err != nil {
			return Result{}, err
		}
		return Result{Affected: -1}, nil
	case "stats":
		r, err := run(kv("collStats", coll))
		if err != nil {
			return Result{}, err
		}
		return docsResult([]bson.D{r}, 1), nil
	}
	return Result{}, fmt.Errorf("%s(…) isn't supported here — find, findOne, aggregate, countDocuments, distinct, insertOne, insertMany, updateOne, updateMany, replaceOne, deleteOne, deleteMany, createIndex, dropIndex, getIndexes, drop, stats", m.name)
}

// ---------------------------------------------------------------- the mongosh parser

// sp reads mongosh: values (JavaScript literals with ObjectId("…"),
// ISODate("…"), NumberLong(…), /regex/…) and commands.
type sp struct {
	s string
	i int
}

// ParseValue reads one value as mongosh writes it.
func ParseValue(s string) (any, error) {
	p := &sp{s: s}
	v, err := p.value()
	if err != nil {
		return nil, err
	}
	p.ws()
	if p.i < len(p.s) {
		return nil, p.fail("unexpected text after the value")
	}
	return v, nil
}

// parseShell reads the commands of a query tab.
func parseShell(src string) ([]mstmt, error) {
	p := &sp{s: src}
	var out []mstmt
	for {
		p.ws()
		for p.peek() == ';' {
			p.i++
			p.ws()
		}
		if p.i >= len(p.s) {
			return out, nil
		}
		start := p.i
		st, err := p.statement()
		if err != nil {
			return nil, err
		}
		st.text = strings.TrimSpace(p.s[start:p.i])
		out = append(out, st)
	}
}

func (p *sp) ws() {
	for p.i < len(p.s) {
		switch c := p.s[p.i]; {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			p.i++
		case strings.HasPrefix(p.s[p.i:], "//"):
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
		case strings.HasPrefix(p.s[p.i:], "/*"):
			if j := strings.Index(p.s[p.i+2:], "*/"); j >= 0 {
				p.i += j + 4
			} else {
				p.i = len(p.s)
			}
		default:
			return
		}
	}
}

func (p *sp) peek() byte {
	if p.i < len(p.s) {
		return p.s[p.i]
	}
	return 0
}

func (p *sp) eat(c byte) bool {
	p.ws()
	if p.peek() == c {
		p.i++
		return true
	}
	return false
}

func (p *sp) fail(msg string) error {
	line := 1 + strings.Count(p.s[:min(p.i, len(p.s))], "\n")
	near := p.s[min(p.i, len(p.s)):]
	if i := strings.IndexByte(near, '\n'); i >= 0 {
		near = near[:i]
	}
	if len(near) > 24 {
		near = near[:24] + "…"
	}
	if near == "" {
		return fmt.Errorf("line %d: %s", line, msg)
	}
	return fmt.Errorf("line %d: %s, near %q", line, msg, near)
}

func (p *sp) ident() string {
	p.ws()
	j := p.i
	for j < len(p.s) {
		c := p.s[j]
		if c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (j > p.i && c >= '0' && c <= '9') {
			j++
			continue
		}
		break
	}
	id := p.s[p.i:j]
	p.i = j
	return id
}

// word reads up to the next space or ; (a database name after use).
func (p *sp) word() string {
	p.ws()
	j := p.i
	for j < len(p.s) && !strings.ContainsRune(" \t\r\n;", rune(p.s[j])) {
		j++
	}
	w := p.s[p.i:j]
	p.i = j
	return strings.Trim(w, `"'`)
}

func (p *sp) statement() (mstmt, error) {
	var st mstmt
	switch word := p.ident(); word {
	case "show":
		switch p.ident() {
		case "dbs", "databases":
			st.show = "dbs"
		case "collections", "tables":
			st.show = "collections"
		default:
			return st, p.fail("show dbs or show collections")
		}
		return st, nil
	case "use":
		if st.use = p.word(); st.use == "" {
			return st, p.fail("use <database>")
		}
		return st, nil
	case "db":
	case "":
		return st, p.fail("expected db.<collection>.<method>(…), show or use")
	default:
		return st, p.fail(word + " isn't something Melaio can run — write db.<collection>.<method>(…)")
	}
	if !p.eat('.') {
		return st, p.fail("expected . after db")
	}
	name := p.ident()
	if name == "" {
		return st, p.fail("expected a collection or a method after db.")
	}
	p.ws()
	if p.peek() == '(' {
		p.i++
		args, err := p.args()
		if err != nil {
			return st, err
		}
		if name != "getCollection" {
			st.calls = append(st.calls, mcall{name, args})
			return st, p.chain(&st)
		}
		if st.coll, _ = argAt(args, 0).(string); st.coll == "" {
			return st, p.fail("getCollection takes the collection's name")
		}
	} else {
		st.coll = name
		for { // db.a.b.find(): a collection name with dots
			p.ws()
			save := p.i
			if !p.eat('.') {
				return st, p.fail("expected .<method>(…) after the collection")
			}
			id := p.ident()
			p.ws()
			if p.peek() == '(' {
				p.i = save
				break
			}
			st.coll += "." + id
		}
	}
	return st, p.chain(&st)
}

// chain reads .method(args) calls until the command ends.
func (p *sp) chain(st *mstmt) error {
	for {
		save := p.i
		p.ws()
		if p.peek() != '.' {
			p.i = save
			return nil
		}
		p.i++
		name := p.ident()
		if name == "" {
			return p.fail("expected a method name")
		}
		if !p.eat('(') {
			return p.fail("expected ( after " + name)
		}
		args, err := p.args()
		if err != nil {
			return err
		}
		st.calls = append(st.calls, mcall{name, args})
	}
}

// args reads call arguments after "(" up to ")".
func (p *sp) args() ([]any, error) {
	var out []any
	for {
		p.ws()
		if p.peek() == ')' {
			p.i++
			return out, nil
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		if p.eat(',') {
			continue
		}
		if p.eat(')') {
			return out, nil
		}
		return nil, p.fail("expected , or )")
	}
}

func (p *sp) value() (any, error) {
	p.ws()
	switch c := p.peek(); {
	case c == '{':
		return p.object()
	case c == '[':
		return p.array()
	case c == '"' || c == '\'':
		return p.str()
	case c == '/':
		return p.regex()
	case c == '-' || c == '+' || c == '.' || (c >= '0' && c <= '9'):
		return p.number()
	case c == 0:
		return nil, p.fail("a value is missing")
	}
	id := p.ident()
	switch id {
	case "":
		return nil, p.fail("not a value")
	case "true":
		return true, nil
	case "false":
		return false, nil
	case "null", "undefined":
		return nil, nil
	case "NaN":
		return math.NaN(), nil
	case "Infinity":
		return math.Inf(1), nil
	case "new": // new Date(…), new ObjectId(…)
		return p.value()
	}
	if !p.eat('(') {
		return nil, p.fail(id + " isn't a value Melaio knows")
	}
	args, err := p.args()
	if err != nil {
		return nil, err
	}
	return p.call(id, args)
}

func (p *sp) str() (any, error) {
	q := p.s[p.i]
	p.i++
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == q:
			p.i++
			return b.String(), nil
		case c == '\\' && p.i+1 < len(p.s):
			p.i++
			switch e := p.s[p.i]; e {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
				b.WriteByte('\r')
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'u':
				if p.i+4 < len(p.s) {
					if n, err := strconv.ParseUint(p.s[p.i+1:p.i+5], 16, 32); err == nil {
						b.WriteRune(rune(n))
						p.i += 4
						break
					}
				}
				b.WriteByte('u')
			default:
				b.WriteByte(e)
			}
			p.i++
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	return nil, p.fail("a string isn't closed")
}

var numRe = regexp.MustCompile(`^[-+]?(?:Infinity|\d+\.?\d*(?:[eE][-+]?\d+)?|\.\d+(?:[eE][-+]?\d+)?)`)

// number: an integer is an int (a long when it doesn't fit), anything else a double — as mongosh does.
func (p *sp) number() (any, error) {
	m := numRe.FindString(p.s[p.i:])
	if m == "" {
		return nil, p.fail("not a number")
	}
	p.i += len(m)
	if strings.HasSuffix(m, "Infinity") {
		if m[0] == '-' {
			return math.Inf(-1), nil
		}
		return math.Inf(1), nil
	}
	if !strings.ContainsAny(m, ".eE") {
		if n, err := strconv.ParseInt(m, 10, 64); err == nil {
			if n >= math.MinInt32 && n <= math.MaxInt32 {
				return int32(n), nil
			}
			return n, nil
		}
	}
	f, err := strconv.ParseFloat(m, 64)
	if err != nil {
		return nil, p.fail("not a number")
	}
	return f, nil
}

func (p *sp) object() (any, error) {
	p.i++ // {
	d := bson.D{}
	for {
		p.ws()
		if p.peek() == '}' {
			p.i++
			return d, nil
		}
		var key string
		switch c := p.peek(); {
		case c == '"' || c == '\'':
			k, err := p.str()
			if err != nil {
				return nil, err
			}
			key = k.(string)
		case c >= '0' && c <= '9':
			key = numRe.FindString(p.s[p.i:])
			p.i += len(key)
		default:
			if key = p.ident(); key == "" {
				return nil, p.fail("a field name is missing")
			}
		}
		if !p.eat(':') {
			return nil, p.fail("expected : after " + strconv.Quote(key))
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		d = append(d, bson.E{Key: key, Value: v})
		if p.eat(',') {
			continue
		}
		if p.eat('}') {
			return d, nil
		}
		return nil, p.fail("expected , or }")
	}
}

func (p *sp) array() (any, error) {
	p.i++ // [
	a := bson.A{}
	for {
		p.ws()
		if p.peek() == ']' {
			p.i++
			return a, nil
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		a = append(a, v)
		if p.eat(',') {
			continue
		}
		if p.eat(']') {
			return a, nil
		}
		return nil, p.fail("expected , or ]")
	}
}

func (p *sp) regex() (any, error) {
	j := p.i + 1
	for j < len(p.s) && p.s[j] != '/' && p.s[j] != '\n' {
		if p.s[j] == '\\' {
			j++
		}
		j++
	}
	if j >= len(p.s) || p.s[j] != '/' {
		return nil, p.fail("a regular expression isn't closed")
	}
	pat := p.s[p.i+1 : j]
	k := j + 1
	for k < len(p.s) && strings.IndexByte("imsxgu", p.s[k]) >= 0 {
		k++
	}
	opts := strings.NewReplacer("g", "", "u", "").Replace(p.s[j+1 : k])
	p.i = k
	return bson.Regex{Pattern: pat, Options: opts}, nil
}

func numArg(v any) (float64, bool) {
	switch x := v.(type) {
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

var timeLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02T15:04", "2006-01-02"}

// call reads ObjectId("…"), ISODate("…"), NumberLong(…) and the like.
func (p *sp) call(name string, args []any) (any, error) {
	text := func(i int) string {
		if s, ok := argAt(args, i).(string); ok {
			return s
		}
		if v := argAt(args, i); v != nil {
			return fmt.Sprint(v)
		}
		return ""
	}
	bad := func(what string) (any, error) { return nil, p.fail(name + " needs " + what) }
	switch name {
	case "ObjectId", "ObjectID":
		if len(args) == 0 {
			return bson.NewObjectID(), nil
		}
		id, err := bson.ObjectIDFromHex(text(0))
		if err != nil {
			return bad("24 hex characters")
		}
		return id, nil
	case "ISODate", "Date":
		if len(args) == 0 {
			return bson.NewDateTimeFromTime(time.Now()), nil
		}
		if ms, ok := numArg(args[0]); ok {
			return bson.NewDateTimeFromTime(time.UnixMilli(int64(ms))), nil
		}
		for _, l := range timeLayouts {
			if t, err := time.Parse(l, text(0)); err == nil {
				return bson.NewDateTimeFromTime(t), nil
			}
		}
		return bad("a date like \"2025-01-31T09:30:00Z\"")
	case "NumberLong", "Long":
		n, err := strconv.ParseInt(strings.TrimSpace(text(0)), 10, 64)
		if err != nil {
			return bad("a whole number")
		}
		return n, nil
	case "NumberInt", "Int32":
		n, err := strconv.ParseInt(strings.TrimSpace(text(0)), 10, 32)
		if err != nil {
			return bad("a whole number that fits 32 bits")
		}
		return int32(n), nil
	case "Double":
		f, err := strconv.ParseFloat(strings.TrimSpace(text(0)), 64)
		if err != nil {
			return bad("a number")
		}
		return f, nil
	case "NumberDecimal", "Decimal128":
		d, err := bson.ParseDecimal128(strings.TrimSpace(text(0)))
		if err != nil {
			return bad("a decimal number")
		}
		return d, nil
	case "UUID":
		b, err := hex.DecodeString(strings.ReplaceAll(text(0), "-", ""))
		if err != nil || len(b) != 16 {
			return bad("32 hex characters")
		}
		return bson.Binary{Subtype: 4, Data: b}, nil
	case "BinData":
		sub, _ := numArg(argAt(args, 0))
		b, err := base64.StdEncoding.DecodeString(text(1))
		if err != nil {
			return bad("a subtype and base64 data")
		}
		return bson.Binary{Subtype: byte(sub), Data: b}, nil
	case "Timestamp":
		t, ok1 := numArg(argAt(args, 0))
		i, ok2 := numArg(argAt(args, 1))
		if !ok1 || !ok2 {
			return bad("seconds and an increment")
		}
		return bson.Timestamp{T: uint32(t), I: uint32(i)}, nil
	case "RegExp":
		return bson.Regex{Pattern: text(0), Options: text(1)}, nil
	}
	return nil, p.fail(name + "(…) isn't a value Melaio knows")
}
