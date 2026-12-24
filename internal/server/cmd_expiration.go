package server

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/DaleCoopTP/Redis-Core/internal/resp"
)

const (
	ttlMissingKey   = resp.Integer(-2)
	ttlNoExpiration = resp.Integer(-1)
)

type expireCondition struct {
	ifNone    bool
	ifExists  bool
	ifGreater bool
	ifLess    bool
}

func parseExpireCondition(options []string) (expireCondition, error) {
	var condition expireCondition
	for _, option := range options {
		switch strings.ToUpper(option) {
		case "NX":
			condition.ifNone = true
		case "XX":
			condition.ifExists = true
		case "GT":
			condition.ifGreater = true
		case "LT":
			condition.ifLess = true
		default:
			return expireCondition{}, resp.Error("ERR Unsupported option " + option)
		}
	}
	if condition.ifNone && (condition.ifExists || condition.ifGreater || condition.ifLess) {
		return expireCondition{}, errors.New("NX and XX, GT or LT options at the same time are not compatible")
	}
	if condition.ifGreater && condition.ifLess {
		return expireCondition{}, errors.New("GT and LT options at the same time are not compatible")
	}
	return condition, nil
}

func (e expireCondition) allows(current time.Time, exists bool, updated time.Time) bool {
	switch {
	case e.ifNone && exists:
		return false
	case (e.ifExists || e.ifGreater) && !exists:
		return false
	case e.ifGreater && !updated.After(current):
		return false
	case e.ifLess && exists && !updated.Before(current):
		return false
	default:
		return true
	}
}

func (s *Server) expire(c *client, args []string) (resp.Value, error) {
	return s.expireAt(c, "expire", args, 1000, time.Now().UnixMilli())
}

func (s *Server) pexpireat(c *client, args []string) (resp.Value, error) {
	return s.expireAt(c, "pexpireat", args, 1, 0)
}

func (s *Server) expireAt(c *client, name string, args []string, unit, start int64) (resp.Value, error) {
	key := args[0]
	condition, err := parseExpireCondition(args[2:])
	if err != nil {
		return nil, err
	}
	amount, err := parseInteger(args[1])
	if err != nil {
		return nil, err
	}
	if amount > (math.MaxInt64-start)/unit || amount < math.MinInt64/unit {
		return nil, fmt.Errorf("invalid expire time in '%s' command", name)
	}
	expiresAt := time.UnixMilli(start + amount*unit)

	if _, exists := s.lookup(key); !exists {
		return resp.Integer(0), nil
	}
	current, exists := s.keyspace.Expiration(key)
	if !condition.allows(current, exists, expiresAt) {
		return resp.Integer(0), nil
	}
	if !c.internal && !expiresAt.After(time.Now()) {
		s.deleteKey(key)
		return resp.Integer(1), nil
	}
	s.keyspace.SetExpiration(key, expiresAt)
	s.markChanged(key)
	s.propagate("PEXPIREAT", key, strconv.FormatInt(expiresAt.UnixMilli(), 10))
	return resp.Integer(1), nil
}

func (s *Server) ttl(_ *client, args []string) (resp.Value, error) {
	key := args[0]
	if _, exists := s.lookup(key); !exists {
		return ttlMissingKey, nil
	}
	expiresAt, exists := s.keyspace.Expiration(key)
	if !exists {
		return ttlNoExpiration, nil
	}
	remaining := max(expiresAt.UnixMilli()-time.Now().UnixMilli(), 0)
	return resp.Integer((remaining + 500) / 1000), nil
}
