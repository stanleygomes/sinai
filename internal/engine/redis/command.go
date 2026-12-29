package redis

import (
	"slices"
	"strconv"
	"strings"

	"github.com/stanleygomes/sinai/internal/domain"
)

func bad(format string, args ...any) error { return domain.Errorf(domain.Invalid, format, args...) }

// split cuts a line into arguments as redis-cli does: "..." takes escapes,
// '...' does not.
func split(line string) ([]string, error) {
	var out []string
	for i := 0; i < len(line); {
		if line[i] <= ' ' {
			i++
			continue
		}
		if q := line[i]; q == '"' || q == '\'' {
			arg, end, err := quoted(line, i+1, q)
			if err != nil {
				return nil, err
			}
			out, i = append(out, arg), end
			continue
		}
		start := i
		for i < len(line) && line[i] > ' ' {
			i++
		}
		out = append(out, line[start:i])
	}
	return out, nil
}

func quoted(line string, i int, q byte) (string, int, error) {
	var b strings.Builder
	for ; i < len(line); i++ {
		switch c := line[i]; {
		case c == q:
			if i+1 < len(line) && line[i+1] > ' ' {
				return "", 0, bad("a closing quote must be followed by a space")
			}
			return b.String(), i + 1, nil
		case c == '\\' && i+1 < len(line) && (q == '"' || line[i+1] == '\''):
			i++
			if line[i] == 'x' && q == '"' && i+2 < len(line) {
				n, err := strconv.ParseUint(line[i+1:i+3], 16, 8)
				if err != nil {
					return "", 0, bad("invalid escape in a text")
				}
				b.WriteByte(byte(n))
				i += 2
				continue
			}
			if plain, ok := map[byte]byte{'n': '\n', 'r': '\r', 't': '\t', 'b': '\b', 'a': '\a'}[line[i]]; ok && q == '"' {
				b.WriteByte(plain)
				continue
			}
			b.WriteByte(line[i])
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, bad("a quote never ends")
}

func set(names string) map[string]bool {
	out := map[string]bool{}
	for _, n := range strings.Fields(names) {
		out[n] = true
	}
	return out
}

var (
	reads = set(`GET MGET STRLEN GETRANGE SUBSTR EXISTS TYPE TTL PTTL EXPIRETIME PEXPIRETIME SCAN RANDOMKEY
		HGET HGETALL HMGET HKEYS HVALS HLEN HEXISTS HSTRLEN HSCAN HRANDFIELD
		LRANGE LLEN LINDEX LPOS SMEMBERS SISMEMBER SMISMEMBER SCARD SSCAN SRANDMEMBER SINTER SUNION SDIFF SINTERCARD
		ZRANGE ZRANGEBYSCORE ZRANGEBYLEX ZREVRANGE ZREVRANGEBYSCORE ZREVRANGEBYLEX ZSCORE ZMSCORE ZCARD ZCOUNT
		ZLEXCOUNT ZRANK ZREVRANK ZSCAN ZRANDMEMBER ZINTER ZUNION ZDIFF XRANGE XREVRANGE XLEN
		GETBIT BITCOUNT BITPOS PFCOUNT GEOPOS GEODIST GEOHASH GEOSEARCH PING ECHO DBSIZE TIME LASTSAVE INFO`)
	inserts = set(`SETNX HSETNX MSETNX LPUSH RPUSH LPUSHX RPUSHX SADD XADD`)
	changes = set(`SET MSET SETEX PSETEX GETSET GETDEL GETEX APPEND SETRANGE INCR INCRBY INCRBYFLOAT DECR DECRBY
		DEL UNLINK EXPIRE PEXPIRE EXPIREAT PEXPIREAT PERSIST RENAMENX COPY HSET HMSET HDEL HINCRBY HINCRBYFLOAT
		LSET LREM LTRIM LPOP RPOP LINSERT LMOVE SREM SPOP SMOVE ZADD ZREM ZINCRBY ZPOPMIN ZPOPMAX
		ZREMRANGEBYRANK ZREMRANGEBYSCORE ZREMRANGEBYLEX XDEL XTRIM SETBIT PFADD GEOADD PUBLISH RENAME`)
	// These touch the login, the connection or the settings, or show secrets.
	refused = set(`AUTH HELLO ACL CONFIG CLIENT SELECT SWAPDB RESET QUIT MULTI EXEC DISCARD WATCH UNWATCH MONITOR
		SUBSCRIBE PSUBSCRIBE SSUBSCRIBE SYNC PSYNC REPLCONF DEBUG KEYS READONLY READWRITE ASKING`)
)

func classOf(args []string) (domain.Class, string) {
	name := strings.ToUpper(args[0])
	switch {
	case reads[name]:
		return domain.ClassRead, ""
	case inserts[name]:
		return domain.ClassInsert, ""
	case changes[name]:
		return domain.ClassChange, ""
	case name == "FLUSHDB" || name == "FLUSHALL":
		return domain.ClassDestructive, "it deletes every key"
	case name == "KEYS":
		return domain.ClassForbidden, "KEYS stops the whole server: use SCAN 0 MATCH pattern COUNT 100"
	case refused[name]:
		return domain.ClassForbidden, "it touches the login, the session or the settings of the server"
	}
	return domain.ClassUnknown, "not a command Sinai knows"
}

// classify takes one command per line.
func classify(text string) []domain.Statement {
	var out []domain.Statement
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		args, err := split(line)
		if err != nil {
			out = append(out, domain.Statement{Text: line, Class: domain.ClassForbidden, Reason: err.Error()})
			continue
		}
		class, reason := classOf(args)
		out = append(out, domain.Statement{Text: line, Class: class, Reason: reason})
	}
	return out
}

// quote writes an argument so that split gives it back.
func quote(s string) string {
	if s != "" && !slices.ContainsFunc([]byte(s), func(c byte) bool { return c <= ' ' || c == '"' || c == '\'' || c == '\\' || c >= 0x7f }) {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, c := range []byte(s) {
		switch {
		case c == '"' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < ' ' || c >= 0x7f:
			b.WriteString(`\x` + strconv.FormatUint(uint64(c)|0x100, 16)[1:])
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}
