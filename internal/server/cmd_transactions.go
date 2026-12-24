package server

import (
	"errors"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

type transaction struct {
	queued  []invocation
	invalid bool
}

func (s *Server) multi(c *client, _ []string) (resp.Value, error) {
	if c.transaction != nil {
		return nil, errors.New("MULTI calls can not be nested")
	}
	c.transaction = &transaction{}
	return resp.OK, nil
}

func (s *Server) exec(c *client, _ []string) (resp.Value, error) {
	transaction := c.transaction
	if transaction == nil {
		return nil, errors.New("EXEC without MULTI")
	}
	c.transaction = nil
	aborted := s.watchedKeysChanged(c)
	s.unwatchAll(c)
	if transaction.invalid {
		return nil, resp.Error("EXECABORT Transaction discarded because of previous errors.")
	}
	if aborted {
		return resp.NullArray, nil
	}

	c.executing = true
	defer func() { c.executing = false }()
	replies := make(resp.Array, len(transaction.queued))
	for i, call := range transaction.queued {
		replies[i] = s.invoke(c, call)
	}
	return replies, nil
}

func (s *Server) discard(c *client, _ []string) (resp.Value, error) {
	if c.transaction == nil {
		return nil, errors.New("DISCARD without MULTI")
	}
	c.transaction = nil
	s.unwatchAll(c)
	return resp.OK, nil
}

func (s *Server) watch(c *client, args []string) (resp.Value, error) {
	if c.transaction != nil {
		return nil, errors.New("WATCH inside MULTI is not allowed")
	}
	for _, key := range args {
		s.lookup(key)
		s.watchers.add(key, c)
		c.watchedKeys[key] = struct{}{}
	}
	return resp.OK, nil
}

func (s *Server) unwatch(c *client, _ []string) (resp.Value, error) {
	s.unwatchAll(c)
	return resp.OK, nil
}

func (s *Server) watchedKeysChanged(c *client) bool {
	for key := range c.watchedKeys {
		s.lookup(key)
	}
	return c.dirty
}

func (s *Server) unwatchAll(c *client) {
	for key := range c.watchedKeys {
		s.watchers.remove(key, c)
	}
	clear(c.watchedKeys)
	c.dirty = false
}
