package store

import (
	"cmp"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
)

var (
	ErrInvalidStreamID   = errors.New("invalid stream ID")
	ErrStreamIDNotNewer  = errors.New("stream ID is not greater than the last one")
	ErrStreamIDExhausted = errors.New("stream IDs are exhausted")
)

type StreamID struct {
	Milliseconds uint64
	Sequence     uint64
}

var MaxStreamID = StreamID{Milliseconds: math.MaxUint64, Sequence: math.MaxUint64}

func (id StreamID) String() string {
	return strconv.FormatUint(id.Milliseconds, 10) + "-" + strconv.FormatUint(id.Sequence, 10)
}

func (id StreamID) Compare(other StreamID) int {
	return cmp.Or(cmp.Compare(id.Milliseconds, other.Milliseconds), cmp.Compare(id.Sequence, other.Sequence))
}

func ParseStreamID(text string, defaultSequence uint64) (StreamID, error) {
	millisecondsText, sequenceText, hasSequence := strings.Cut(text, "-")
	milliseconds, err := strconv.ParseUint(millisecondsText, 10, 64)
	if err != nil {
		return StreamID{}, ErrInvalidStreamID
	}
	if !hasSequence {
		return StreamID{Milliseconds: milliseconds, Sequence: defaultSequence}, nil
	}
	sequence, err := strconv.ParseUint(sequenceText, 10, 64)
	if err != nil {
		return StreamID{}, ErrInvalidStreamID
	}
	return StreamID{Milliseconds: milliseconds, Sequence: sequence}, nil
}

type StreamEntry struct {
	ID     StreamID
	Fields []string
}

type Stream struct {
	entries []StreamEntry
	lastID  StreamID
}

func NewStream(entries []StreamEntry, lastID StreamID) *Stream {
	return &Stream{entries: entries, lastID: lastID}
}

func (*Stream) TypeName() string { return "stream" }

func (s *Stream) Entries() []StreamEntry {
	return s.entries
}

func (s *Stream) LastID() StreamID {
	return s.lastID
}

func (s *Stream) Add(id StreamID, fields []string) error {
	if id.Compare(s.lastID) <= 0 {
		return ErrStreamIDNotNewer
	}
	s.entries = append(s.entries, StreamEntry{ID: id, Fields: fields})
	s.lastID = id
	return nil
}

func (s *Stream) Range(from, to StreamID) []StreamEntry {
	first := sort.Search(len(s.entries), func(i int) bool { return s.entries[i].ID.Compare(from) >= 0 })
	end := s.indexAfter(to)
	if first >= end {
		return nil
	}
	return s.entries[first:end]
}

func (s *Stream) After(id StreamID) []StreamEntry {
	return s.entries[s.indexAfter(id):]
}

func (s *Stream) NextID(now uint64) (StreamID, error) {
	milliseconds := max(now, s.lastID.Milliseconds)
	id, err := s.NextIDAt(milliseconds)
	if err == nil {
		return id, nil
	}
	if milliseconds == math.MaxUint64 {
		return StreamID{}, ErrStreamIDExhausted
	}
	return StreamID{Milliseconds: milliseconds + 1}, nil
}

func (s *Stream) NextIDAt(milliseconds uint64) (StreamID, error) {
	switch {
	case s.lastID == MaxStreamID:
		return StreamID{}, ErrStreamIDExhausted
	case milliseconds < s.lastID.Milliseconds:
		return StreamID{}, ErrStreamIDNotNewer
	case milliseconds > s.lastID.Milliseconds:
		return StreamID{Milliseconds: milliseconds}, nil
	case s.lastID.Sequence == math.MaxUint64:
		return StreamID{}, ErrStreamIDNotNewer
	default:
		return StreamID{Milliseconds: milliseconds, Sequence: s.lastID.Sequence + 1}, nil
	}
}

func (s *Stream) indexAfter(id StreamID) int {
	return sort.Search(len(s.entries), func(i int) bool { return s.entries[i].ID.Compare(id) > 0 })
}
