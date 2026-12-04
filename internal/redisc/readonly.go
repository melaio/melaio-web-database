package redisc

import "strings"

// What a read-only connection runs: the commands that only read, and the
// subcommands that only read of those that also write (CONFIG GET, not SET).
// An allowlist — a command it doesn't know is refused.

var reads = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
		GET MGET GETRANGE SUBSTR STRLEN LCS EXISTS TYPE TTL PTTL EXPIRETIME PEXPIRETIME KEYS SCAN RANDOMKEY DUMP OBJECT DBSIZE
		HGET HMGET HGETALL HKEYS HVALS HLEN HEXISTS HSTRLEN HSCAN HRANDFIELD
		LRANGE LLEN LINDEX LPOS
		SMEMBERS SISMEMBER SMISMEMBER SCARD SSCAN SRANDMEMBER SINTER SUNION SDIFF SINTERCARD
		ZRANGE ZRANGEBYSCORE ZREVRANGE ZREVRANGEBYSCORE ZRANGEBYLEX ZREVRANGEBYLEX ZCARD ZCOUNT ZLEXCOUNT ZSCORE ZMSCORE
		ZRANK ZREVRANK ZSCAN ZRANDMEMBER ZINTER ZUNION ZDIFF ZINTERCARD
		XRANGE XREVRANGE XLEN XINFO XPENDING XREAD
		GETBIT BITCOUNT BITPOS BITFIELD_RO PFCOUNT
		GEOPOS GEODIST GEOHASH GEORADIUS_RO GEORADIUSBYMEMBER_RO GEOSEARCH
		SORT_RO EVAL_RO EVALSHA_RO FCALL_RO
		INFO PING ECHO TIME LASTSAVE ROLE SELECT COMMAND
		MULTI EXEC DISCARD WATCH UNWATCH
		JSON.GET JSON.MGET JSON.TYPE JSON.STRLEN JSON.ARRLEN JSON.ARRINDEX JSON.OBJKEYS JSON.OBJLEN JSON.RESP
		FT.SEARCH FT.AGGREGATE FT.INFO FT._LIST FT.EXPLAIN FT.PROFILE
		TS.GET TS.MGET TS.RANGE TS.REVRANGE TS.MRANGE TS.MREVRANGE TS.INFO TS.QUERYINDEX
		BF.EXISTS BF.MEXISTS BF.INFO CF.EXISTS CF.MEXISTS CF.COUNT CF.INFO`) {
		m[w] = true
	}
	return m
}()

var readSubs = map[string]map[string]bool{
	"CONFIG":   {"GET": true},
	"CLIENT":   {"LIST": true, "INFO": true, "ID": true, "GETNAME": true},
	"SLOWLOG":  {"GET": true, "LEN": true},
	"MEMORY":   {"USAGE": true, "STATS": true, "DOCTOR": true},
	"CLUSTER":  {"INFO": true, "NODES": true, "SLOTS": true, "SHARDS": true, "KEYSLOT": true, "COUNTKEYSINSLOT": true, "MYID": true},
	"LATENCY":  {"LATEST": true, "HISTORY": true, "DOCTOR": true},
	"SCRIPT":   {"EXISTS": true},
	"FUNCTION": {"LIST": true, "STATS": true, "DUMP": true},
	"ACL":      {"WHOAMI": true, "CAT": true},
}

// ReadOnly says why a read-only connection won't run a command ("" = it only reads).
func ReadOnly(args []string) string {
	if len(args) == 0 {
		return ""
	}
	name := strings.ToUpper(args[0])
	if reads[name] {
		return ""
	}
	if subs := readSubs[name]; subs != nil && len(args) > 1 && subs[strings.ToUpper(args[1])] {
		return ""
	}
	return name + ": this connection is read only — turn Read only off on its Advanced page to change data"
}
