package server

import (
	"errors"
	"math/bits"
	"strconv"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

const maxBitOffset = 1<<32 - 1

func parseBitOffset(text string) (index int, mask byte, err error) {
	offset, err := strconv.ParseUint(text, 10, 64)
	if err != nil || offset > maxBitOffset {
		return 0, 0, errors.New("bit offset is not an integer or out of range")
	}
	return int(offset / 8), byte(0x80 >> (offset % 8)), nil
}

func (s *Server) setBit(_ *client, args []string) (resp.Value, error) {
	key, bit := args[0], args[2]
	index, mask, err := parseBitOffset(args[1])
	if err != nil {
		return nil, err
	}
	if bit != "0" && bit != "1" {
		return nil, errors.New("bit is not an integer or out of range")
	}
	value, _, err := lookupAs[store.String](s, key)
	if err != nil {
		return nil, err
	}
	updated := make([]byte, max(len(value), index+1))
	copy(updated, value)
	previous := resp.Integer(0)
	if updated[index]&mask != 0 {
		previous = 1
	}
	if bit == "1" {
		updated[index] |= mask
	} else {
		updated[index] &^= mask
	}
	s.setKey(key, store.String(updated))
	s.propagate("SETBIT", key, args[1], bit)
	return previous, nil
}

func (s *Server) getBit(_ *client, args []string) (resp.Value, error) {
	index, mask, err := parseBitOffset(args[1])
	if err != nil {
		return nil, err
	}
	value, _, err := lookupAs[store.String](s, args[0])
	if err != nil {
		return nil, err
	}
	if index < len(value) && value[index]&mask != 0 {
		return resp.Integer(1), nil
	}
	return resp.Integer(0), nil
}

func (s *Server) bitCount(_ *client, args []string) (resp.Value, error) {
	start, stop := int64(0), int64(-1)
	switch len(args) {
	case 1:
	case 3:
		var err error
		if start, stop, err = parseIntegerPair(args[1], args[2]); err != nil {
			return nil, err
		}
	default:
		return nil, errSyntax
	}
	value, _, err := lookupAs[store.String](s, args[0])
	if err != nil {
		return nil, err
	}
	if start < 0 && stop < 0 && start > stop {
		return resp.Integer(0), nil
	}
	if stop < 0 {
		stop = max(stop+int64(len(value)), 0)
	}
	first, end := resolveRange(start, stop, len(value))
	count := 0
	for i := first; i < end; i++ {
		count += bits.OnesCount8(value[i])
	}
	return resp.Integer(count), nil
}

func (s *Server) bitOp(_ *client, args []string) (resp.Value, error) {
	operation, destination, sourceKeys := strings.ToUpper(args[0]), args[1], args[2:]
	var combine func(left, right byte) byte
	switch operation {
	case "AND":
		combine = func(left, right byte) byte { return left & right }
	case "OR":
		combine = func(left, right byte) byte { return left | right }
	case "XOR":
		combine = func(left, right byte) byte { return left ^ right }
	case "NOT":
		if len(sourceKeys) != 1 {
			return nil, resp.Error("ERR BITOP NOT must be called with a single source key.")
		}
	default:
		return nil, errSyntax
	}

	sources := make([]store.String, len(sourceKeys))
	size := 0
	for i, key := range sourceKeys {
		value, _, err := lookupAs[store.String](s, key)
		if err != nil {
			return nil, err
		}
		sources[i] = value
		size = max(size, len(value))
	}
	if size == 0 {
		if _, exists := s.lookup(destination); exists {
			s.deleteKey(destination)
		}
		return resp.Integer(0), nil
	}

	result := make([]byte, size)
	copy(result, sources[0])
	for i := range result {
		if operation == "NOT" {
			result[i] = ^result[i]
		}
		for _, source := range sources[1:] {
			var octet byte
			if i < len(source) {
				octet = source[i]
			}
			result[i] = combine(result[i], octet)
		}
	}
	s.setKey(destination, store.String(result))
	s.keyspace.ClearExpiration(destination)
	s.propagate(append([]string{"BITOP"}, args...)...)
	return resp.Integer(size), nil
}
