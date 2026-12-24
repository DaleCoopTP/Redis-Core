package server

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/resp"
	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

var (
	errInvalidStreamID   = resp.Error("ERR Invalid stream ID specified as stream command argument")
	errStreamIDNotNewer  = resp.Error("ERR The ID specified in XADD is equal or smaller than the target stream top item")
	errStreamIDZero      = resp.Error("ERR The ID specified in XADD must be greater than 0-0")
	errStreamIDExhausted = resp.Error("ERR The stream has exhausted the last possible ID, unable to add more items")
)

func (s *Server) xadd(_ *client, args []string) (resp.Value, error) {
	key, rawID, fields := args[0], args[1], args[2:]
	if len(fields)%2 != 0 {
		return nil, wrongArguments("xadd")
	}
	stream, exists, err := lookupAs[*store.Stream](s, key)
	if err != nil {
		return nil, err
	}
	if !exists {
		stream = &store.Stream{}
	}
	id, err := chooseStreamID(stream, rawID)
	if err != nil {
		return nil, streamIDError(err)
	}
	if id == (store.StreamID{}) {
		return nil, errStreamIDZero
	}
	if err := stream.Add(id, fields); err != nil {
		return nil, streamIDError(err)
	}
	s.setKey(key, stream)
	s.propagate(append([]string{"XADD", key, id.String()}, fields...)...)
	s.waiters.signal(keyFilled(key))
	return resp.BulkString(id.String()), nil
}

func chooseStreamID(stream *store.Stream, rawID string) (store.StreamID, error) {
	if rawID == "*" {
		return stream.NextID(uint64(max(time.Now().UnixMilli(), 0)))
	}
	if prefix, found := strings.CutSuffix(rawID, "-*"); found {
		milliseconds, err := strconv.ParseUint(prefix, 10, 64)
		if err != nil {
			return store.StreamID{}, store.ErrInvalidStreamID
		}
		return stream.NextIDAt(milliseconds)
	}
	return store.ParseStreamID(rawID, 0)
}

func streamIDError(err error) error {
	switch {
	case errors.Is(err, store.ErrStreamIDNotNewer):
		return errStreamIDNotNewer
	case errors.Is(err, store.ErrStreamIDExhausted):
		return errStreamIDExhausted
	default:
		return errInvalidStreamID
	}
}

func (s *Server) xrange(_ *client, args []string) (resp.Value, error) {
	if len(args) != 3 {
		return nil, errSyntax
	}
	from, fromErr := parseStreamBound(args[1], 0)
	to, toErr := parseStreamBound(args[2], store.MaxStreamID.Sequence)
	if fromErr != nil || toErr != nil {
		return nil, errInvalidStreamID
	}
	stream, exists, err := lookupAs[*store.Stream](s, args[0])
	if err != nil {
		return nil, err
	}
	if !exists {
		return resp.Array{}, nil
	}
	return streamEntriesReply(stream.Range(from, to)), nil
}

func parseStreamBound(text string, defaultSequence uint64) (store.StreamID, error) {
	switch text {
	case "-":
		return store.StreamID{}, nil
	case "+":
		return store.MaxStreamID, nil
	default:
		return store.ParseStreamID(text, defaultSequence)
	}
}

func streamEntriesReply(entries []store.StreamEntry) resp.Value {
	reply := make(resp.Array, len(entries))
	for i, entry := range entries {
		reply[i] = resp.Array{resp.BulkString(entry.ID.String()), resp.BulkStrings(entry.Fields...)}
	}
	return reply
}

type streamPosition struct {
	key   string
	after store.StreamID
}

func (s *Server) xread(c *client, args []string) (resp.Value, error) {
	blocking := strings.EqualFold(args[0], "BLOCK")
	var timeout time.Duration
	if blocking {
		var err error
		if timeout, err = parseMillisecondsTimeout(args[1]); err != nil {
			return nil, err
		}
		args = args[2:]
	}
	if !strings.EqualFold(args[0], "STREAMS") {
		return nil, errSyntax
	}
	args = args[1:]
	if len(args) == 0 || len(args)%2 != 0 {
		return nil, resp.Error("ERR Unbalanced 'xread' list of streams: for each stream key an ID, '+', or '$' must be specified.")
	}
	keys, rawIDs := args[:len(args)/2], args[len(args)/2:]
	positions := make([]streamPosition, len(keys))
	for i, key := range keys {
		after, err := s.parseReadPosition(key, rawIDs[i])
		if err != nil {
			return nil, err
		}
		positions[i] = streamPosition{key: key, after: after}
	}

	reply, err := s.readStreams(positions)
	if err != nil || reply != nil {
		return reply, err
	}
	if !blocking {
		return resp.NullArray, nil
	}
	return s.block(&waiter{
		client:  c,
		topics:  keyTopics(keys),
		timeout: timeout,
		attempt: func() (resp.Value, bool) {
			reply, err := s.readStreams(positions)
			if err != nil {
				return errorReply(err), true
			}
			return reply, reply != nil
		},
		expire: func() resp.Value { return resp.NullArray },
	}), nil
}

func (s *Server) parseReadPosition(key, rawID string) (store.StreamID, error) {
	if rawID != "$" {
		id, err := store.ParseStreamID(rawID, 0)
		if err != nil {
			return store.StreamID{}, errInvalidStreamID
		}
		return id, nil
	}
	stream, exists, err := lookupAs[*store.Stream](s, key)
	if err != nil || !exists {
		return store.StreamID{}, err
	}
	return stream.LastID(), nil
}

func (s *Server) readStreams(positions []streamPosition) (resp.Value, error) {
	var reply resp.Array
	for _, position := range positions {
		stream, exists, err := lookupAs[*store.Stream](s, position.key)
		if err != nil {
			return nil, err
		}
		if !exists {
			continue
		}
		if entries := stream.After(position.after); len(entries) != 0 {
			reply = append(reply, resp.Array{resp.BulkString(position.key), streamEntriesReply(entries)})
		}
	}
	if len(reply) == 0 {
		return nil, nil
	}
	return reply, nil
}
