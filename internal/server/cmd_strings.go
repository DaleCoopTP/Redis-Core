package server

import (
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

func (s *Server) get(_ *client, args []string) (resp.Value, error) {
	value, exists, err := lookupAs[store.String](s, args[0])
	if err != nil {
		return nil, err
	}
	if !exists {
		return resp.NullBulkString, nil
	}
	return resp.BulkString(value), nil
}

func (s *Server) set(_ *client, args []string) (resp.Value, error) {
	key, value, options := args[0], args[1], args[2:]
	expiresAt, err := parseExpiration(options, time.Now())
	if err != nil {
		return nil, err
	}
	s.setKey(key, store.String(value))
	if expiresAt.IsZero() {
		s.keyspace.ClearExpiration(key)
		s.propagate("SET", key, value)
	} else {
		s.keyspace.SetExpiration(key, expiresAt)
		s.propagate("SET", key, value, "PXAT", strconv.FormatInt(expiresAt.UnixMilli(), 10))
	}
	return resp.OK, nil
}

func parseExpiration(options []string, now time.Time) (time.Time, error) {
	if len(options) == 0 {
		return time.Time{}, nil
	}
	if len(options) != 2 {
		return time.Time{}, errSyntax
	}
	unit, start := int64(1), now.UnixMilli()
	switch strings.ToUpper(options[0]) {
	case "EX":
		unit = 1000
	case "PX":
	case "EXAT":
		unit, start = 1000, 0
	case "PXAT":
		start = 0
	default:
		return time.Time{}, errSyntax
	}
	amount, err := parseInteger(options[1])
	if err != nil {
		return time.Time{}, err
	}
	if amount <= 0 || amount > (math.MaxInt64-start)/unit {
		return time.Time{}, errors.New("invalid expire time in 'set' command")
	}
	return time.UnixMilli(start + amount*unit), nil
}

func (s *Server) incr(_ *client, args []string) (resp.Value, error) {
	key := args[0]
	value, exists, err := lookupAs[store.String](s, key)
	if err != nil {
		return nil, err
	}
	number := int64(0)
	if exists {
		number, err = strconv.ParseInt(string(value), 10, 64)
		if err != nil || strconv.FormatInt(number, 10) != string(value) {
			return nil, errNotInteger
		}
	}
	if number == math.MaxInt64 {
		return nil, errors.New("increment or decrement would overflow")
	}
	number++
	s.setKey(key, store.String(strconv.FormatInt(number, 10)))
	s.propagate("INCR", key)
	return resp.Integer(number), nil
}

func (s *Server) strlen(_ *client, args []string) (resp.Value, error) {
	value, _, err := lookupAs[store.String](s, args[0])
	if err != nil {
		return nil, err
	}
	return resp.Integer(len(value)), nil
}
