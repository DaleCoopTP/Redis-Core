package rdb

import (
	"encoding/binary"
	"errors"
	"strconv"

	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

var errInvalidStreamPack = errors.New("invalid stream node")

type packCursor struct {
	elements []string
}

func (c *packCursor) take(count int) ([]string, error) {
	if count < 0 || count > len(c.elements) {
		return nil, errInvalidStreamPack
	}
	taken := c.elements[:count]
	c.elements = c.elements[count:]
	return taken, nil
}

func (c *packCursor) integers(count int) ([]int64, error) {
	taken, err := c.take(count)
	if err != nil {
		return nil, err
	}
	numbers := make([]int64, count)
	for i, text := range taken {
		if numbers[i], err = strconv.ParseInt(text, 10, 64); err != nil {
			return nil, errInvalidStreamPack
		}
	}
	return numbers, nil
}

func decodeStreamPack(entries []store.StreamEntry, key, content string) ([]store.StreamEntry, error) {
	if len(key) != 16 {
		return nil, errInvalidStreamPack
	}
	base := store.StreamID{
		Milliseconds: binary.BigEndian.Uint64([]byte(key[:8])),
		Sequence:     binary.BigEndian.Uint64([]byte(key[8:])),
	}
	elements, err := decodeListPack(content)
	if err != nil {
		return nil, err
	}
	cursor := &packCursor{elements: elements}
	header, err := cursor.integers(3)
	if err != nil {
		return nil, err
	}
	sharedFields, err := cursor.take(int(header[2]))
	if err != nil {
		return nil, err
	}
	if _, err := cursor.take(1); err != nil {
		return nil, err
	}
	for len(cursor.elements) != 0 {
		prefix, err := cursor.integers(3)
		if err != nil {
			return nil, err
		}
		flags := prefix[0]
		fields, err := cursor.entryFields(flags, sharedFields)
		if err != nil {
			return nil, err
		}
		if _, err := cursor.take(1); err != nil {
			return nil, err
		}
		if flags&streamEntryDeleted != 0 {
			continue
		}
		entries = append(entries, store.StreamEntry{
			ID: store.StreamID{
				Milliseconds: base.Milliseconds + uint64(prefix[1]),
				Sequence:     base.Sequence + uint64(prefix[2]),
			},
			Fields: fields,
		})
	}
	return entries, nil
}

func (c *packCursor) entryFields(flags int64, sharedFields []string) ([]string, error) {
	if flags&streamEntrySameFields == 0 {
		count, err := c.integers(1)
		if err != nil {
			return nil, err
		}
		if count[0] < 0 || count[0] > int64(len(c.elements)) {
			return nil, errInvalidStreamPack
		}
		return c.take(int(count[0]) * 2)
	}
	values, err := c.take(len(sharedFields))
	if err != nil {
		return nil, err
	}
	fields := make([]string, 0, 2*len(values))
	for i, value := range values {
		fields = append(fields, sharedFields[i], value)
	}
	return fields, nil
}
