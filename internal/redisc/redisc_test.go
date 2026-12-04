package redisc

import (
	"bufio"
	"reflect"
	"strings"
	"testing"
)

func TestSplitArgs(t *testing.T) {
	for in, want := range map[string][]string{
		`SET k v`:                {"SET", "k", "v"},
		`SET "a b" 'it\'s'`:      {"SET", "a b", "it's"},
		`SET k "line\nnext\x41"`: {"SET", "k", "line\nnextA"},
		`  GET   k  `:            {"GET", "k"},
	} {
		got, err := SplitArgs(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("SplitArgs(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := SplitArgs(`GET "k`); err == nil {
		t.Error("a quote left open should fail")
	}
}

func TestEscape(t *testing.T) {
	for _, s := range []string{"plain", "a\\b", "\x00\xff\xfeé"} {
		if got := Unescape(Escape(s)); got != s {
			t.Errorf("Unescape(Escape(%q)) = %q", s, got)
		}
	}
}

func TestReadValue(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("*3\r\n$3\r\nfoo\r\n:42\r\n*-1\r\n"))
	v, err := readValue(r)
	if err != nil || v.Kind != KArr || len(v.Arr) != 3 || v.Arr[0].Str != "foo" || v.Arr[1].Int != 42 || v.Arr[2].Kind != KNil {
		t.Fatalf("readValue = %+v, %v", v, err)
	}
}
