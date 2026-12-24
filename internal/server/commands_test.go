package server

import (
	"testing"
	"time"
)

func TestCommands(t *testing.T) {
	scripts := map[string]string{
		"connection": `
			PING => +PONG
			PING hi => hi
			ECHO hi => hi
			ECHO => -ERR wrong number of arguments for 'echo' command
			SELECT 0 => +OK
			SELECT 1 => -ERR DB index is out of range
			CONFIG GET append* => [appendonly no appenddirname appendonlydir appendfilename appendonly.aof appendfsync everysec]`,
		"strings": `
			SET k v => +OK
			GET k => v
			TYPE k => +string
			GET missing => nil
			SET k v EX 0 => -ERR invalid expire time in 'set' command
			SET k v EX soon => -ERR value is not an integer or out of range
			SET k v LATER 1 => -ERR syntax error
			INCR k => -ERR value is not an integer or out of range
			INCR n => :1
			INCR n => :2
			SET n 9223372036854775807 => +OK
			INCR n => -ERR increment or decrement would overflow
			DEL k n missing => :2
			TYPE k => +none`,
		"keys": `
			SET apple 1 => +OK
			SET banana 1 => +OK
			KEYS a* => [apple]
			KEYS ?????? => [banana]
			KEYS z* => []`,
		"expiration": `
			TTL k => :-2
			EXPIRE k 10 => :0
			SET k v => +OK
			TTL k => :-1
			EXPIRE k 10 XX => :0
			EXPIRE k 10 GT => :0
			EXPIRE k 100 => :1
			TTL k => :100
			EXPIRE k 200 NX => :0
			EXPIRE k 50 GT => :0
			EXPIRE k 300 xx gt => :1
			EXPIRE k 400 LT => :0
			EXPIRE k 20 LT => :1
			TTL k => :20
			SET k v => +OK
			TTL k => :-1
			EXPIRE k 10 LT => :1
			EXPIRE k soon => -ERR value is not an integer or out of range
			EXPIRE k soon MAYBE => -ERR Unsupported option MAYBE
			EXPIRE k 10 NX GT => -ERR NX and XX, GT or LT options at the same time are not compatible
			EXPIRE k 10 GT LT => -ERR GT and LT options at the same time are not compatible
			EXPIRE k 9223372036854775 => -ERR invalid expire time in 'expire' command
			EXPIRE k -9223372036854775808 => -ERR invalid expire time in 'expire' command
			EXPIRE k 9000000000000000 => :1
			TTL k => :9000000000000000
			EXPIRE k -1 => :1
			TTL k => :-2
			RPUSH l a => :1
			EXPIRE l 100 => :1
			RPUSH l b => :2
			TTL l => :100
			EXPIRE l 0 => :1
			TYPE l => +none`,
		"bitmaps": `
			SETBIT b 7 1 => :0
			SETBIT b 7 1 => :1
			GETBIT b 7 => :1
			GETBIT b 1000 => :0
			SET s abc => +OK
			BITCOUNT s => :10
			BITCOUNT s 1 1 => :3
			BITCOUNT s 0 -100 => :3
			BITOP NOT inverted s => :3
			BITOP AND both s inverted => :3
			BITCOUNT both => :0
			BITOP XOR mask s inverted => :3
			BITCOUNT mask => :24
			BITOP OR mask missing => :0
			TYPE mask => +none`,
		"lists": `
			RPUSH l b c => :2
			LPUSH l a z => :4
			LRANGE l 0 -1 => [z a b c]
			LRANGE l -2 -1 => [b c]
			LRANGE l 0 -100 => []
			LRANGE l 5 10 => []
			LPOP l => z
			LPOP l 2 => [a b]
			LPOP l -1 => -ERR value is out of range, must be positive
			LLEN l => :1
			LPOP l 10 => [c]
			TYPE l => +none
			SET s v => +OK
			RPUSH s a => -WRONGTYPE Operation against a key holding the wrong kind of value`,
		"streams": `
			XADD x 0-0 f v => -ERR The ID specified in XADD must be greater than 0-0
			XADD x 1 f v => 1-0
			XADD x 1-* f v => 1-1
			XADD x 1-1 f v => -ERR The ID specified in XADD is equal or smaller than the target stream top item
			XADD x 2-5 g w => 2-5
			XRANGE x 1 1 => [[1-0 [f v]] [1-1 [f v]]]
			XRANGE x 1-1 + => [[1-1 [f v]] [2-5 [g w]]]
			XREAD STREAMS x 1-1 => [[x [[2-5 [g w]]]]]
			XREAD STREAMS x 2-5 => nil
			XREAD BLOCK 10 STREAMS x $ => nil`,
		"sorted sets": `
			ZADD z 2 b 1 a 2 aa => :3
			ZADD z 3 a 4 d => :1
			ZRANGE z 0 -1 => [aa b a d]
			ZRANGE z 0 -100 => []
			ZRANK z b => :1
			ZRANK z missing => nil
			ZADD z 1e30 big 1e-10 small 100000000000000000 exact inf top => :4
			ZSCORE z big => 1e+30
			ZSCORE z small => 1e-10
			ZSCORE z exact => 100000000000000000
			ZSCORE z top => inf
			ZREM z a a missing => :1
			ZCARD z => :7
			ZADD z nan q => -ERR value is not a valid float`,
		"geo": `
			GEOADD g 2.2944692 48.8584625 paris -0.0884948 51.506479 london => :2
			ZSCORE g paris => 3663832614298053
			GEODIST g paris missing => nil
			GEOADD g 181 0 nowhere => -ERR invalid longitude,latitude pair 181.000000,0.000000
			GEOSEARCH g FROMLONLAT 2 48 BYRADIUS 200 km => [paris]
			GEOSEARCH g FROMLONLAT 2 48 BYRADIUS 200 parsecs => -ERR unsupported unit provided. please use M, KM, FT, MI`,
	}
	for name, script := range scripts {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			newTestClient(t).run(script)
		})
	}
}

func TestExpiration(t *testing.T) {
	client := newTestClient(t)
	client.run(`
		SET k 5 PX 100 => +OK
		INCR k => :6
		GET k => 6`)
	time.Sleep(150 * time.Millisecond)
	client.run(`
		GET k => nil
		KEYS * => []
		INCR k => :1`)
	time.Sleep(150 * time.Millisecond)
	client.expect("1", "GET", "k")

	client.run(`
		SET short v => +OK
		EXPIRE short 1 => :1
		GET short => v`)
	time.Sleep(1050 * time.Millisecond)
	client.run(`
		GET short => nil
		TTL short => :-2`)
}

func TestProtocolErrorClosesOnlyThatConnection(t *testing.T) {
	address, _ := startServer(t, defaultConfig(t))
	broken, healthy := dial(t, address), dial(t, address)
	if _, err := broken.conn.Write([]byte("*99999999999\r\n")); err != nil {
		t.Fatal(err)
	}
	broken.expectNext("-ERR Protocol error: invalid multibulk length")
	if _, err := broken.reader.ReadByte(); err == nil {
		t.Error("connection stayed open after a protocol error")
	}
	healthy.expect("+PONG", "PING")
}

func TestAuthentication(t *testing.T) {
	cfg := defaultConfig(t)
	cfg.Password = "first"
	address, _ := startServer(t, cfg)
	client := dial(t, address)
	client.run(`
		GET k => -NOAUTH Authentication required.
		AUTH wrong => -WRONGPASS invalid username-password pair or user is disabled.
		AUTH default first => +OK
		ACL WHOAMI => default
		ACL SETUSER default >second => +OK
		ACL SETUSER default bogus => -ERR Error in ACL SETUSER modifier 'bogus': Syntax error`)
	dial(t, address).expect("+OK", "AUTH", "second")
	client.expect("+OK", "ACL", "SETUSER", "default", "nopass")
	dial(t, address).expect("+PONG", "PING")
}
