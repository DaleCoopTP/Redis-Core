package server

import (
	"testing"
	"time"
)

func TestTransactions(t *testing.T) {
	client := newTestClient(t)
	client.run(`
		EXEC => -ERR EXEC without MULTI
		SET s text => +OK
		MULTI => +OK
		MULTI => -ERR MULTI calls can not be nested
		SET a 1 => +QUEUED
		INCR s => +QUEUED
		INCR a => +QUEUED
		BLPOP missing 0 => +QUEUED
		EXEC => [+OK -ERR value is not an integer or out of range :2 nil]
		MULTI => +OK
		SET a 100 => +QUEUED
		NOSUCH => -ERR unknown command 'NOSUCH'
		EXEC => -EXECABORT Transaction discarded because of previous errors.
		MULTI => +OK
		DISCARD => +OK
		GET a => 2`)
}

func TestWatch(t *testing.T) {
	address, _ := startServer(t, defaultConfig(t))
	client, other := dial(t, address), dial(t, address)

	client.expect("+OK", "WATCH", "k")
	other.expect("+OK", "SET", "k", "1")
	client.run(`
		MULTI => +OK
		SET k 2 => +QUEUED
		EXEC => nil
		GET k => 1
		WATCH k => +OK
		UNWATCH => +OK`)
	other.expect(":2", "INCR", "k")
	client.run(`
		MULTI => +OK
		GET k => +QUEUED
		EXEC => [2]`)

	other.expect("+OK", "SET", "temporary", "1", "PX", "50")
	client.expect("+OK", "WATCH", "temporary")
	time.Sleep(80 * time.Millisecond)
	client.run(`
		MULTI => +OK
		PING => +QUEUED
		EXEC => nil`)
}

func blockedClient(t *testing.T, address string, args ...string) *testClient {
	t.Helper()
	client := dial(t, address)
	client.send(args...)
	time.Sleep(50 * time.Millisecond)
	return client
}

func TestBlockingPop(t *testing.T) {
	address, _ := startServer(t, defaultConfig(t))
	first := blockedClient(t, address, "BLPOP", "other", "q", "0")
	second := blockedClient(t, address, "BLPOP", "q", "0")
	gone := blockedClient(t, address, "BLPOP", "q", "0")
	if err := gone.conn.Close(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)

	producer := dial(t, address)
	producer.expect(":3", "RPUSH", "q", "1", "2", "3")
	first.expectNext("[q 1]")
	second.expectNext("[q 2]")
	producer.run(`
		LRANGE q 0 -1 => [3]
		DEL q => :1
		BLPOP q 0.05 => nil`)
}

func TestBlockedClientsAreServedAfterTransaction(t *testing.T) {
	address, _ := startServer(t, defaultConfig(t))
	blocked := blockedClient(t, address, "BLPOP", "q", "0")
	producer := dial(t, address)
	producer.run(`
		MULTI => +OK
		RPUSH q 1 2 => +QUEUED
		LPOP q => +QUEUED
		EXEC => [:2 1]`)
	blocked.expectNext("[q 2]")
}

func TestBlockingStreamRead(t *testing.T) {
	address, _ := startServer(t, defaultConfig(t))
	producer := dial(t, address)
	producer.expect("1-0", "XADD", "x", "1-0", "f", "old")
	first := blockedClient(t, address, "XREAD", "BLOCK", "0", "STREAMS", "x", "$")
	second := blockedClient(t, address, "XREAD", "BLOCK", "0", "STREAMS", "x", "1-0")
	producer.expect("2-0", "XADD", "x", "2-0", "f", "new")
	first.expectNext("[[x [[2-0 [f new]]]]]")
	second.expectNext("[[x [[2-0 [f new]]]]]")
}

func TestPubSub(t *testing.T) {
	address, _ := startServer(t, defaultConfig(t))
	subscriber, publisher := dial(t, address), dial(t, address)

	subscriber.expect("[subscribe news :1]", "SUBSCRIBE", "news", "sport")
	subscriber.expectNext("[subscribe sport :2]")
	subscriber.expect("[psubscribe n?ws :3]", "PSUBSCRIBE", "n?ws")
	subscriber.expect("-ERR Can't execute 'get': only (P|S)SUBSCRIBE / (P|S)UNSUBSCRIBE / PING / QUIT / RESET are allowed in this context", "GET", "k")
	subscriber.expect("[pong ]", "PING")

	publisher.expect(":2", "PUBLISH", "news", "hello")
	subscriber.expectNext("[message news hello]")
	subscriber.expectNext("[pmessage n?ws news hello]")

	subscriber.expect("[punsubscribe n?ws :2]", "PUNSUBSCRIBE")
	subscriber.expect("[unsubscribe news :1]", "UNSUBSCRIBE")
	subscriber.expectNext("[unsubscribe sport :0]")
	subscriber.expect("nil", "GET", "k")
	publisher.expect(":0", "PUBLISH", "news", "hello")
}
