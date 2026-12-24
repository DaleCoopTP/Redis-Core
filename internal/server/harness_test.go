package server

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DaleCoopTP/Redis-Core/internal/config"
	"github.com/DaleCoopTP/Redis-Core/internal/resp"
)

const replyTimeout = 5 * time.Second

func defaultConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Parse([]string{"--dir", t.TempDir()}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func startServer(t *testing.T, cfg config.Config) (address string, stop func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return serve(t, cfg, listener)
}

func serve(t *testing.T, cfg config.Config, listener net.Listener) (address string, stop func()) {
	t.Helper()
	server, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan error, 1)
	go func() { finished <- server.Serve(ctx, listener) }()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		if err := <-finished; err != nil {
			t.Errorf("server stopped with an error: %v", err)
		}
	}
	t.Cleanup(stop)
	return listener.Addr().String(), stop
}

type testClient struct {
	t      *testing.T
	conn   net.Conn
	reader *bufio.Reader
}

func dial(t *testing.T, address string) *testClient {
	t.Helper()
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &testClient{t: t, conn: conn, reader: bufio.NewReader(conn)}
}

func newTestClient(t *testing.T) *testClient {
	t.Helper()
	address, _ := startServer(t, defaultConfig(t))
	return dial(t, address)
}

func (c *testClient) send(args ...string) {
	c.t.Helper()
	if _, err := c.conn.Write(resp.AppendCommand(nil, args...)); err != nil {
		c.t.Fatal(err)
	}
}

func (c *testClient) receive() string {
	c.t.Helper()
	if err := c.conn.SetReadDeadline(time.Now().Add(replyTimeout)); err != nil {
		c.t.Fatal(err)
	}
	reply, err := readReply(c.reader)
	if err != nil {
		c.t.Fatalf("read reply: %v", err)
	}
	return reply
}

func readReply(reader *bufio.Reader) (string, error) {
	line, err := reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	line = strings.TrimSuffix(line, "\r\n")
	if line == "$-1" || line == "*-1" {
		return "nil", nil
	}
	switch line[0] {
	case '$':
		size, err := strconv.Atoi(line[1:])
		if err != nil {
			return "", err
		}
		payload := make([]byte, size+2)
		_, err = io.ReadFull(reader, payload)
		return string(payload[:size]), err
	case '*':
		count, err := strconv.Atoi(line[1:])
		if err != nil {
			return "", err
		}
		items := make([]string, count)
		for i := range items {
			if items[i], err = readReply(reader); err != nil {
				return "", err
			}
		}
		return "[" + strings.Join(items, " ") + "]", nil
	default:
		return line, nil
	}
}

func (c *testClient) do(args ...string) string {
	c.t.Helper()
	c.send(args...)
	return c.receive()
}

func (c *testClient) expect(want string, args ...string) {
	c.t.Helper()
	if got := c.do(args...); got != want {
		c.t.Errorf("%q: got %q, want %q", args, got, want)
	}
}

func (c *testClient) expectTTL(key string, set int) {
	c.t.Helper()
	reply := c.do("TTL", key)
	seconds, err := strconv.Atoi(strings.TrimPrefix(reply, ":"))
	if err != nil || seconds > set || seconds < set-int(2*replyTimeout.Seconds()) {
		c.t.Errorf("TTL %s: got %q, want about %d", key, reply, set)
	}
}

func (c *testClient) expectNext(want string) {
	c.t.Helper()
	if got := c.receive(); got != want {
		c.t.Errorf("got %q, want %q", got, want)
	}
}

func (c *testClient) run(script string) {
	c.t.Helper()
	for line := range strings.Lines(strings.TrimSpace(script)) {
		command, want, found := strings.Cut(line, "=>")
		if !found {
			c.t.Fatalf("no expected reply in %q", line)
		}
		c.expect(strings.TrimSpace(want), strings.Fields(command)...)
	}
}

func eventually(t *testing.T, description string, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(replyTimeout)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", description)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func replicaOf(t *testing.T, address string) config.Config {
	t.Helper()
	cfg := defaultConfig(t)
	cfg.MasterAddress = address
	return cfg
}

func waitForReplicas(t *testing.T, master *testClient, count int) {
	t.Helper()
	eventually(t, fmt.Sprintf("%d replicas are connected", count), func() bool {
		return strings.Contains(master.do("INFO", "replication"), fmt.Sprintf("connected_slaves:%d\r\n", count))
	})
}
