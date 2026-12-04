package redisc

import "testing"

func TestReadOnly(t *testing.T) {
	for _, a := range [][]string{{"get", "k"}, {"HGETALL", "h"}, {"config", "get", "maxmemory"}, {"XREAD", "STREAMS", "s", "0"}, {"MULTI"}} {
		if why := ReadOnly(a); why != "" {
			t.Errorf("%v refused: %s", a, why)
		}
	}
	for _, a := range [][]string{{"SET", "k", "v"}, {"del", "k"}, {"CONFIG", "SET", "x", "y"}, {"XREADGROUP", "GROUP", "g", "c"}, {"FLUSHALL"}, {"EVAL", "return 1", "0"}} {
		if ReadOnly(a) == "" {
			t.Errorf("%v would run on a read-only connection", a)
		}
	}
}
