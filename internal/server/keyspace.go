package server

import (
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

func (s *Server) lookup(key string) (store.Value, bool) {
	value, exists := s.keyspace.Get(key)
	if !exists || s.keepExpired || !s.keyspace.Expired(key, time.Now()) {
		return value, exists
	}
	if !s.config.IsReplica() {
		s.deleteKey(key)
	}
	return nil, false
}

func lookupAs[T store.Value](s *Server, key string) (value T, exists bool, err error) {
	stored, exists := s.lookup(key)
	if !exists {
		return value, false, nil
	}
	value, ok := stored.(T)
	if !ok {
		return value, false, errWrongType
	}
	return value, true, nil
}

func (s *Server) setKey(key string, value store.Value) {
	s.keyspace.Set(key, value)
	s.markChanged(key)
}

func (s *Server) removeKey(key string) {
	s.keyspace.Delete(key)
	s.markChanged(key)
}

func (s *Server) deleteKey(key string) {
	s.removeKey(key)
	s.propagate("DEL", key)
}

func (s *Server) markChanged(key string) {
	for watcher := range s.watchers[key] {
		watcher.dirty = true
	}
}

func (s *Server) removeExpired(now time.Time) {
	if s.config.IsReplica() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, key := range s.keyspace.ExpiredKeys(now) {
		s.deleteKey(key)
	}
	if err := s.commitEffects(nil, false); err != nil {
		s.fail(err)
	}
}
