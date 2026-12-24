package server

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

func (s *Server) sortedSet(key string) (*store.SortedSet, error) {
	set, exists, err := lookupAs[*store.SortedSet](s, key)
	if err != nil {
		return nil, err
	}
	if !exists {
		return store.NewSortedSet(), nil
	}
	return set, nil
}

func (s *Server) zadd(_ *client, args []string) (resp.Value, error) {
	key, pairs := args[0], args[1:]
	if len(pairs)%2 != 0 {
		return nil, errSyntax
	}
	members := make([]store.Member, 0, len(pairs)/2)
	for pair := range slices.Chunk(pairs, 2) {
		score, err := parseFloat(pair[0])
		if err != nil {
			return nil, err
		}
		members = append(members, store.Member{Name: pair[1], Score: score})
	}
	return s.addMembers(key, members)
}

func (s *Server) addMembers(key string, members []store.Member) (resp.Value, error) {
	set, err := s.sortedSet(key)
	if err != nil {
		return nil, err
	}
	addedCount := 0
	command := []string{"ZADD", key}
	for _, member := range members {
		added, changed := set.Add(member)
		if added {
			addedCount++
		}
		if changed {
			command = append(command, formatScore(member.Score), member.Name)
		}
	}
	if len(command) > 2 {
		s.setKey(key, set)
		s.propagate(command...)
	}
	return resp.Integer(addedCount), nil
}

func (s *Server) zrem(_ *client, args []string) (resp.Value, error) {
	key := args[0]
	set, err := s.sortedSet(key)
	if err != nil {
		return nil, err
	}
	command := []string{"ZREM", key}
	for _, name := range args[1:] {
		if set.Remove(name) {
			command = append(command, name)
		}
	}
	removed := len(command) - 2
	if removed == 0 {
		return resp.Integer(0), nil
	}
	if set.Len() == 0 {
		s.removeKey(key)
	} else {
		s.markChanged(key)
	}
	s.propagate(command...)
	return resp.Integer(removed), nil
}

func (s *Server) zrank(_ *client, args []string) (resp.Value, error) {
	set, err := s.sortedSet(args[0])
	if err != nil {
		return nil, err
	}
	rank, exists := set.Rank(args[1])
	if !exists {
		return resp.NullBulkString, nil
	}
	return resp.Integer(rank), nil
}

func (s *Server) zscore(_ *client, args []string) (resp.Value, error) {
	set, err := s.sortedSet(args[0])
	if err != nil {
		return nil, err
	}
	score, exists := set.Score(args[1])
	if !exists {
		return resp.NullBulkString, nil
	}
	return resp.BulkString(formatScore(score)), nil
}

func (s *Server) zcard(_ *client, args []string) (resp.Value, error) {
	set, err := s.sortedSet(args[0])
	if err != nil {
		return nil, err
	}
	return resp.Integer(set.Len()), nil
}

func (s *Server) zrange(_ *client, args []string) (resp.Value, error) {
	if len(args) != 3 {
		return nil, errSyntax
	}
	start, stop, err := parseIntegerPair(args[1], args[2])
	if err != nil {
		return nil, err
	}
	set, err := s.sortedSet(args[0])
	if err != nil {
		return nil, err
	}
	first, end := resolveRange(start, stop, set.Len())
	members := set.Members()[first:end]
	reply := make(resp.Array, len(members))
	for i, member := range members {
		reply[i] = resp.BulkString(member.Name)
	}
	return reply, nil
}

func formatScore(score float64) string {
	switch {
	case math.IsInf(score, 1):
		return "inf"
	case math.IsInf(score, -1):
		return "-inf"
	case score == 0:
		return "0"
	}
	scientific := strconv.FormatFloat(score, 'e', -1, 64)
	mantissa, exponentText, _ := strings.Cut(scientific, "e")
	exponent, _ := strconv.Atoi(exponentText)
	digits := len(strings.NewReplacer("-", "", ".", "").Replace(mantissa))
	trailingZeros := exponent - (digits - 1)

	isShortInteger := trailingZeros >= 0 && exponent < digits+7
	isExactInteger := score == math.Trunc(score) && math.Abs(score) < 1<<62
	isShortFraction := trailingZeros < 0 && (trailingZeros > -7 || max(exponent, -exponent) < 4)
	if isShortInteger || isExactInteger || isShortFraction {
		return strconv.FormatFloat(score, 'f', -1, 64)
	}
	if exponent < 0 {
		return mantissa + "e" + strconv.Itoa(exponent)
	}
	return mantissa + "e+" + strconv.Itoa(exponent)
}
