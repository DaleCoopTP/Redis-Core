package server

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

type topic interface {
	isTopic()
}

type (
	keyFilled           string
	replicaAcknowledged struct{}
)

func (keyFilled) isTopic()           {}
func (replicaAcknowledged) isTopic() {}

type waiter struct {
	client  *client
	topics  []topic
	timeout time.Duration
	attempt func() (reply resp.Value, ready bool)
	expire  func() resp.Value
	served  chan struct{}
}

type waitQueue struct {
	byTopic map[topic][]*waiter
	ready   []topic
}

func newWaitQueue() waitQueue {
	return waitQueue{byTopic: make(map[topic][]*waiter)}
}

func (q *waitQueue) add(w *waiter) {
	for _, topic := range w.topics {
		if !slices.Contains(q.byTopic[topic], w) {
			q.byTopic[topic] = append(q.byTopic[topic], w)
		}
	}
}

func (q *waitQueue) remove(w *waiter) {
	for _, topic := range w.topics {
		remaining := slices.DeleteFunc(q.byTopic[topic], func(other *waiter) bool { return other == w })
		if len(remaining) == 0 {
			delete(q.byTopic, topic)
		} else {
			q.byTopic[topic] = remaining
		}
	}
}

func (q *waitQueue) signal(t topic) {
	if len(q.byTopic[t]) != 0 && !slices.Contains(q.ready, t) {
		q.ready = append(q.ready, t)
	}
}

func (q *waitQueue) signalAll() {
	q.ready = slices.Collect(maps.Keys(q.byTopic))
}

func keyTopics(keys []string) []topic {
	topics := make([]topic, len(keys))
	for i, key := range keys {
		topics[i] = keyFilled(key)
	}
	return topics
}

func (s *Server) block(w *waiter) resp.Value {
	if w.client.executing || w.client.internal {
		return w.expire()
	}
	w.served = make(chan struct{})
	s.waiters.add(w)
	w.client.waiter = w
	return nil
}

func (s *Server) serveWaiters() {
	for len(s.waiters.ready) != 0 {
		topic := s.waiters.ready[0]
		s.waiters.ready = s.waiters.ready[1:]
		for _, w := range slices.Clone(s.waiters.byTopic[topic]) {
			s.serveWaiter(w)
		}
	}
}

func (s *Server) serveWaiter(w *waiter) {
	if w.client.isGone() {
		return
	}
	reply, ready := w.attempt()
	if err := s.commitEffects(w.client, false); err != nil {
		s.fail(err)
		return
	}
	if !ready {
		return
	}
	s.waiters.remove(w)
	w.client.send(reply)
	close(w.served)
}

func (s *Server) awaitUnblock(ctx context.Context, c *client) {
	w := c.waiter
	if w == nil {
		return
	}
	c.waiter = nil

	var expired <-chan time.Time
	if w.timeout > 0 {
		timer := time.NewTimer(w.timeout)
		defer timer.Stop()
		expired = timer.C
	}
	select {
	case <-w.served:
		return
	case <-expired:
	case <-ctx.Done():
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-w.served:
	default:
		s.waiters.remove(w)
		if ctx.Err() == nil {
			c.send(w.expire())
		}
	}
}
