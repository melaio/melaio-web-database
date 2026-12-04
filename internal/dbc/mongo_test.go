package dbc

import (
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestShellValues(t *testing.T) {
	v, err := ParseValue(`{ name: 'Ann', age: { $gt: 30 }, tags: ["a", "b"], id: ObjectId("64b7f0c2a1b2c3d4e5f60718"), at: ISODate("2025-01-02T03:04:05Z"), big: NumberLong("9007199254740993"), f: 1.5, re: /^a/i }`)
	if err != nil {
		t.Fatal(err)
	}
	d := v.(bson.D)
	if get(d, "name") != "Ann" || get(get(d, "age").(bson.D), "$gt") != int32(30) {
		t.Errorf("parsed: %v", d)
	}
	if _, ok := get(d, "id").(bson.ObjectID); !ok {
		t.Errorf("id: %T", get(d, "id"))
	}
	if get(d, "big") != int64(9007199254740993) {
		t.Errorf("big: %v", get(d, "big"))
	}
	if r, ok := get(d, "re").(bson.Regex); !ok || r.Pattern != "^a" || r.Options != "i" {
		t.Errorf("re: %v", get(d, "re"))
	}
	// What a cell shows reads back to the same value.
	for _, x := range []any{get(d, "id"), get(d, "at"), get(d, "big"), get(d, "tags"), 1.5, int32(7), int64(7), d} {
		back, err := ParseValue(shellText(x))
		if err != nil || shellText(back) != shellText(x) {
			t.Errorf("round trip %s: %s %v", shellText(x), shellText(back), err)
		}
	}
	if got := cellValue(int64(5), "6"); got != int64(6) {
		t.Errorf("a long stays a long: %#v", got)
	}
	if got := cellValue("x", "42"); got != "42" {
		t.Errorf("text stays text: %#v", got)
	}
	if got := cellValue(1.5, "2"); got != float64(2) {
		t.Errorf("a double stays a double: %#v", got)
	}
	if got := cellValue(nil, "Ann"); got != "Ann" {
		t.Errorf("a word is text: %#v", got)
	}
}

func TestShellCommands(t *testing.T) {
	sts, err := parseShell("use shop\ndb.users.find({ age: { $gt: 30 } })\n  .sort({ name: 1 }).limit(5);\nshow collections\ndb.getCollection(\"my-coll\").countDocuments({})\ndb.runCommand({ ping: 1 }) // a comment")
	if err != nil {
		t.Fatal(err)
	}
	if len(sts) != 5 || sts[0].use != "shop" || sts[1].coll != "users" || len(sts[1].calls) != 3 || sts[1].calls[2].name != "limit" ||
		sts[2].show != "collections" || sts[3].coll != "my-coll" || sts[4].coll != "" || sts[4].calls[0].name != "runCommand" {
		t.Errorf("%+v", sts)
	}
	if _, err := parseShell("db.users.find({ a: })"); err == nil {
		t.Error("a broken command parsed")
	}
	if got := Split("select 'a\\';b'; select `x;`", ClickHouse); len(got) != 2 {
		t.Errorf("clickhouse split: %q", got)
	}
}
