package server

import (
	"github.com/codecrafters-io/redis-starter-go/internal/glob"
	"github.com/codecrafters-io/redis-starter-go/internal/resp"
)

func (s *Server) del(_ *client, args []string) (resp.Value, error) {
	var deleted []string
	for _, key := range args {
		if _, exists := s.lookup(key); exists {
			s.removeKey(key)
			deleted = append(deleted, key)
		}
	}
	if len(deleted) != 0 {
		s.propagate(append([]string{"DEL"}, deleted...)...)
	}
	return resp.Integer(len(deleted)), nil
}

func (s *Server) keys(_ *client, args []string) (resp.Value, error) {
	var found []string
	for key := range s.keyspace.All() {
		if !glob.Match(args[0], key) {
			continue
		}
		if _, exists := s.lookup(key); exists {
			found = append(found, key)
		}
	}
	return resp.BulkStrings(found...), nil
}

func (s *Server) typeOf(_ *client, args []string) (resp.Value, error) {
	value, exists := s.lookup(args[0])
	if !exists {
		return resp.SimpleString("none"), nil
	}
	return resp.SimpleString(value.TypeName()), nil
}
