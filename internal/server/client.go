package server

import (
	"net"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

type client struct {
	conn     net.Conn
	output   *outbox
	gone     <-chan struct{}
	internal bool

	authenticated bool
	quitting      bool
	transaction   *transaction
	executing     bool
	waiter        *waiter

	watchedKeys map[string]struct{}
	dirty       bool

	channels map[string]struct{}
	patterns map[string]struct{}

	replica         *replicaLink
	lastWriteOffset int64
}

func newClient(conn net.Conn, gone <-chan struct{}) *client {
	return &client{
		conn:        conn,
		output:      newOutbox(conn),
		gone:        gone,
		watchedKeys: make(map[string]struct{}),
		channels:    make(map[string]struct{}),
		patterns:    make(map[string]struct{}),
	}
}

func newInternalClient() *client {
	return &client{internal: true, authenticated: true}
}

func (c *client) send(value resp.Value) {
	if c.output != nil && value != nil {
		c.output.enqueue(resp.Encode(value))
	}
}

func (c *client) isGone() bool {
	select {
	case <-c.gone:
		return true
	default:
		return false
	}
}

func (c *client) subscriptionCount() int {
	return len(c.channels) + len(c.patterns)
}
