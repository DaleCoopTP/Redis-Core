package rdb

import (
	"encoding/binary"
	"math"

	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

const streamEntriesPerPack = 100

func Encode(keyspace *store.Keyspace) []byte {
	w := &writer{}
	w.raw(magic + version)
	w.byte(opcodeMetadata)
	w.string("redis-ver")
	w.string("7.2.0")
	w.byte(opcodeDatabase)
	w.length(0)
	for key, value := range keyspace.All() {
		if expiresAt, exists := keyspace.Expiration(key); exists {
			w.byte(opcodeExpiryMillis)
			w.uint64(uint64(expiresAt.UnixMilli()))
		}
		w.entry(key, value)
	}
	w.byte(opcodeEnd)
	w.uint64(checksum(w.data))
	return w.data
}

type writer struct {
	data []byte
}

func (w *writer) byte(value byte) {
	w.data = append(w.data, value)
}

func (w *writer) raw(text string) {
	w.data = append(w.data, text...)
}

func (w *writer) uint64(value uint64) {
	w.data = binary.LittleEndian.AppendUint64(w.data, value)
}

func (w *writer) length(value uint64) {
	switch {
	case value < 1<<6:
		w.byte(byte(value))
	case value < 1<<14:
		w.data = binary.BigEndian.AppendUint16(w.data, 0x4000|uint16(value))
	case value <= math.MaxUint32:
		w.byte(0x80)
		w.data = binary.BigEndian.AppendUint32(w.data, uint32(value))
	default:
		w.byte(0x81)
		w.data = binary.BigEndian.AppendUint64(w.data, value)
	}
}

func (w *writer) string(text string) {
	w.length(uint64(len(text)))
	w.raw(text)
}

func (w *writer) entry(key string, value store.Value) {
	switch value := value.(type) {
	case store.String:
		w.byte(typeString)
		w.string(key)
		w.string(string(value))
	case *store.List:
		w.byte(typeList)
		w.string(key)
		w.length(uint64(value.Len()))
		for _, item := range value.Slice(0, value.Len()) {
			w.string(item)
		}
	case *store.SortedSet:
		w.byte(typeSortedSet)
		w.string(key)
		w.length(uint64(value.Len()))
		for _, member := range value.Members() {
			w.string(member.Name)
			w.uint64(math.Float64bits(member.Score))
		}
	case *store.Stream:
		w.byte(typeStreamV1)
		w.string(key)
		w.stream(value)
	}
}

func (w *writer) stream(stream *store.Stream) {
	entries := stream.Entries()
	w.length(uint64((len(entries) + streamEntriesPerPack - 1) / streamEntriesPerPack))
	for first := 0; first < len(entries); first += streamEntriesPerPack {
		pack := entries[first:min(first+streamEntriesPerPack, len(entries))]
		w.string(string(encodeStreamKey(pack[0].ID)))
		w.string(string(encodeStreamPack(pack)))
	}
	w.length(uint64(len(entries)))
	w.length(stream.LastID().Milliseconds)
	w.length(stream.LastID().Sequence)
	w.length(0)
}

func encodeStreamKey(id store.StreamID) []byte {
	key := binary.BigEndian.AppendUint64(nil, id.Milliseconds)
	return binary.BigEndian.AppendUint64(key, id.Sequence)
}

func encodeStreamPack(entries []store.StreamEntry) []byte {
	base := entries[0].ID
	pack := newListPack()
	pack.appendInteger(int64(len(entries)))
	pack.appendInteger(0)
	pack.appendInteger(0)
	pack.appendInteger(0)
	for _, entry := range entries {
		pack.appendInteger(0)
		pack.appendInteger(int64(entry.ID.Milliseconds - base.Milliseconds))
		pack.appendInteger(int64(entry.ID.Sequence - base.Sequence))
		pack.appendInteger(int64(len(entry.Fields) / 2))
		for _, field := range entry.Fields {
			pack.appendString(field)
		}
		pack.appendInteger(int64(len(entry.Fields) + 4))
	}
	return pack.finish()
}
