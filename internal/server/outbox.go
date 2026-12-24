package server

import (
	"log/slog"
	"net"
	"sync"
	"time"
)

const (
	outboxFlushTimeout = time.Second
	maxPendingOutput   = 256 * 1024 * 1024
)

type outbox struct {
	conn    net.Conn
	wake    chan struct{}
	closing chan struct{}
	done    chan struct{}

	mu      sync.Mutex
	pending []byte
}

func newOutbox(conn net.Conn) *outbox {
	o := &outbox{
		conn:    conn,
		wake:    make(chan struct{}, 1),
		closing: make(chan struct{}),
		done:    make(chan struct{}),
	}
	go o.run()
	return o
}

func (o *outbox) enqueue(data []byte) {
	if !o.append(data) {
		slog.Warn("Closing a connection that reads too slowly", "address", o.conn.RemoteAddr())
		o.conn.Close()
		return
	}
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

func (o *outbox) append(data []byte) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.pending) != 0 && len(o.pending)+len(data) > maxPendingOutput {
		o.pending = nil
		return false
	}
	o.pending = append(o.pending, data...)
	return true
}

func (o *outbox) flush() error {
	o.mu.Lock()
	pending := o.pending
	o.pending = nil
	o.mu.Unlock()
	if len(pending) == 0 {
		return nil
	}
	_, err := o.conn.Write(pending)
	return err
}

func (o *outbox) run() {
	defer close(o.done)
	for {
		select {
		case <-o.closing:
			_ = o.flush()
			return
		case <-o.wake:
			if err := o.flush(); err != nil {
				o.conn.Close()
				return
			}
		}
	}
}

func (o *outbox) close() {
	_ = o.conn.SetWriteDeadline(time.Now().Add(outboxFlushTimeout))
	close(o.closing)
	<-o.done
	o.conn.Close()
}
