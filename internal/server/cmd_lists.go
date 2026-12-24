package server

import (
	"errors"
	"strconv"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

func (s *Server) rpush(_ *client, args []string) (resp.Value, error) {
	return s.push("RPUSH", args[0], args[1:], (*store.List).PushBack)
}

func (s *Server) lpush(_ *client, args []string) (resp.Value, error) {
	return s.push("LPUSH", args[0], args[1:], (*store.List).PushFront)
}

func (s *Server) push(name, key string, items []string, add func(*store.List, string)) (resp.Value, error) {
	list, exists, err := lookupAs[*store.List](s, key)
	if err != nil {
		return nil, err
	}
	if !exists {
		list = store.NewList()
	}
	for _, item := range items {
		add(list, item)
	}
	s.setKey(key, list)
	s.propagate(append([]string{name, key}, items...)...)
	s.waiters.signal(keyFilled(key))
	return resp.Integer(list.Len()), nil
}

func (s *Server) lpop(_ *client, args []string) (resp.Value, error) {
	key := args[0]
	if len(args) == 1 {
		list, exists, err := lookupAs[*store.List](s, key)
		if err != nil {
			return nil, err
		}
		if !exists {
			return resp.NullBulkString, nil
		}
		return resp.BulkString(s.popFront(key, list)), nil
	}

	count, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || count < 0 {
		return nil, errors.New("value is out of range, must be positive")
	}
	list, exists, err := lookupAs[*store.List](s, key)
	if err != nil {
		return nil, err
	}
	if !exists {
		return resp.NullArray, nil
	}
	items := list.Slice(0, int(min(count, int64(list.Len()))))
	for range items {
		list.PopFront()
	}
	if len(items) != 0 {
		s.listShrunk(key, list)
		s.propagate("LPOP", key, strconv.Itoa(len(items)))
	}
	return resp.BulkStrings(items...), nil
}

func (s *Server) popFront(key string, list *store.List) string {
	item, _ := list.PopFront()
	s.listShrunk(key, list)
	s.propagate("LPOP", key)
	return item
}

func (s *Server) listShrunk(key string, list *store.List) {
	if list.Len() == 0 {
		s.removeKey(key)
	} else {
		s.markChanged(key)
	}
}

func (s *Server) blpop(c *client, args []string) (resp.Value, error) {
	keys := args[:len(args)-1]
	timeout, err := parseSecondsTimeout(args[len(args)-1])
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		list, exists, err := lookupAs[*store.List](s, key)
		if err != nil {
			return nil, err
		}
		if exists {
			return resp.BulkStrings(key, s.popFront(key, list)), nil
		}
	}
	return s.block(&waiter{
		client:  c,
		topics:  keyTopics(keys),
		timeout: timeout,
		attempt: func() (resp.Value, bool) { return s.popFirstAvailable(keys) },
		expire:  func() resp.Value { return resp.NullArray },
	}), nil
}

func (s *Server) popFirstAvailable(keys []string) (reply resp.Value, ready bool) {
	for _, key := range keys {
		list, exists, err := lookupAs[*store.List](s, key)
		if err == nil && exists {
			return resp.BulkStrings(key, s.popFront(key, list)), true
		}
	}
	return nil, false
}

func (s *Server) llen(_ *client, args []string) (resp.Value, error) {
	list, exists, err := lookupAs[*store.List](s, args[0])
	if err != nil {
		return nil, err
	}
	if !exists {
		return resp.Integer(0), nil
	}
	return resp.Integer(list.Len()), nil
}

func (s *Server) lrange(_ *client, args []string) (resp.Value, error) {
	start, stop, err := parseIntegerPair(args[1], args[2])
	if err != nil {
		return nil, err
	}
	list, exists, err := lookupAs[*store.List](s, args[0])
	if err != nil {
		return nil, err
	}
	if !exists {
		return resp.Array{}, nil
	}
	first, end := resolveRange(start, stop, list.Len())
	return resp.BulkStrings(list.Slice(first, end)...), nil
}
