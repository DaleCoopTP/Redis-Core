package rdb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

func Decode(data []byte) (*store.Keyspace, error) {
	if len(data) < headerSize || !strings.HasPrefix(string(data[:headerSize]), magic) {
		return nil, errors.New("invalid RDB header")
	}
	d := &decoder{
		reader:   reader{remaining: data[headerSize:]},
		keyspace: store.NewKeyspace(),
	}
	if err := d.records(); err != nil {
		return nil, err
	}
	if err := verifyChecksum(data, d.remaining); err != nil {
		return nil, err
	}
	return d.keyspace, nil
}

func verifyChecksum(data, trailer []byte) error {
	if len(trailer) < checksumSize {
		return nil
	}
	expected := binary.LittleEndian.Uint64(trailer)
	if expected != 0 && expected != checksum(data[:len(data)-len(trailer)]) {
		return errors.New("checksum mismatch")
	}
	return nil
}

type decoder struct {
	reader
	keyspace  *store.Keyspace
	database  uint64
	expiresAt time.Time
}

func (d *decoder) records() error {
	for {
		opcode, err := d.byte()
		if err != nil {
			return err
		}
		if opcode == opcodeEnd {
			return nil
		}
		if err := d.record(opcode); err != nil {
			return err
		}
	}
}

func (d *decoder) record(opcode byte) (err error) {
	switch opcode {
	case opcodeMetadata:
		if _, err = d.string(); err == nil {
			_, err = d.string()
		}
	case opcodeFunction:
		_, err = d.string()
	case opcodeDatabase:
		d.database, err = d.length()
	case opcodeTableSizes:
		err = d.skipLengths(2)
	case opcodeIdle:
		err = d.skipLengths(1)
	case opcodeFrequency:
		_, err = d.byte()
	case opcodeExpiryMillis:
		var milliseconds uint64
		milliseconds, err = d.littleEndian(8)
		d.expiresAt = time.UnixMilli(int64(milliseconds))
	case opcodeExpirySecond:
		var seconds uint64
		seconds, err = d.littleEndian(4)
		d.expiresAt = time.Unix(int64(seconds), 0)
	default:
		err = d.entry(opcode)
	}
	return err
}

func (d *decoder) entry(valueType byte) error {
	key, err := d.string()
	if err != nil {
		return err
	}
	value, err := d.value(valueType)
	if err != nil {
		return fmt.Errorf("key %q: %w", key, err)
	}
	expiresAt := d.expiresAt
	d.expiresAt = time.Time{}
	if d.database != 0 {
		return nil
	}
	d.keyspace.Set(key, value)
	if !expiresAt.IsZero() {
		d.keyspace.SetExpiration(key, expiresAt)
	}
	return nil
}

func (d *decoder) value(valueType byte) (store.Value, error) {
	switch valueType {
	case typeString:
		text, err := d.string()
		return store.String(text), err
	case typeList:
		return d.list()
	case typeQuickList:
		return d.quickList()
	case typeSortedSet:
		return d.sortedSet(d.binaryFloat)
	case typeSortedSetASCII:
		return d.sortedSet(d.asciiFloat)
	case typeSortedSetPack:
		return d.packedSortedSet()
	case typeStreamV1, typeStreamV2, typeStreamV3, typeStreamV4, typeStreamV5:
		return d.stream(valueType)
	default:
		return nil, fmt.Errorf("unsupported value type %d", valueType)
	}
}

func (d *decoder) list() (store.Value, error) {
	count, err := d.length()
	if err != nil {
		return nil, err
	}
	list := store.NewList()
	for range count {
		item, err := d.string()
		if err != nil {
			return nil, err
		}
		list.PushBack(item)
	}
	return list, nil
}

func (d *decoder) quickList() (store.Value, error) {
	nodes, err := d.length()
	if err != nil {
		return nil, err
	}
	list := store.NewList()
	for range nodes {
		container, err := d.length()
		if err != nil {
			return nil, err
		}
		content, err := d.string()
		if err != nil {
			return nil, err
		}
		items := []string{content}
		switch container {
		case quickListPlain:
		case quickListPacked:
			if items, err = decodeListPack(content); err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("unknown list container %d", container)
		}
		for _, item := range items {
			list.PushBack(item)
		}
	}
	return list, nil
}

func (d *decoder) binaryFloat() (float64, error) {
	bits, err := d.littleEndian(8)
	return math.Float64frombits(bits), err
}

func (d *decoder) sortedSet(readScore func() (float64, error)) (store.Value, error) {
	count, err := d.length()
	if err != nil {
		return nil, err
	}
	var members []store.Member
	for range count {
		name, err := d.string()
		if err != nil {
			return nil, err
		}
		score, err := readScore()
		if err != nil {
			return nil, err
		}
		members = append(members, store.Member{Name: name, Score: score})
	}
	return store.NewSortedSet(members...), nil
}

func (d *decoder) packedSortedSet() (store.Value, error) {
	content, err := d.string()
	if err != nil {
		return nil, err
	}
	elements, err := decodeListPack(content)
	if err != nil {
		return nil, err
	}
	if len(elements)%2 != 0 {
		return nil, errors.New("sorted set has a member without a score")
	}
	var members []store.Member
	for i := 0; i < len(elements); i += 2 {
		score, err := strconv.ParseFloat(elements[i+1], 64)
		if err != nil {
			return nil, err
		}
		members = append(members, store.Member{Name: elements[i], Score: score})
	}
	return store.NewSortedSet(members...), nil
}

func (d *decoder) stream(valueType byte) (store.Value, error) {
	packs, err := d.length()
	if err != nil {
		return nil, err
	}
	var entries []store.StreamEntry
	for range packs {
		key, err := d.string()
		if err != nil {
			return nil, err
		}
		content, err := d.string()
		if err != nil {
			return nil, err
		}
		if entries, err = decodeStreamPack(entries, key, content); err != nil {
			return nil, err
		}
	}
	if err := d.skipLengths(1); err != nil {
		return nil, err
	}
	var lastID store.StreamID
	if lastID.Milliseconds, err = d.length(); err != nil {
		return nil, err
	}
	if lastID.Sequence, err = d.length(); err != nil {
		return nil, err
	}
	if valueType != typeStreamV1 {
		if err := d.skipLengths(5); err != nil {
			return nil, err
		}
	}
	groups, err := d.length()
	if err != nil {
		return nil, err
	}
	if groups != 0 {
		return nil, errors.New("stream consumer groups are not supported")
	}
	if valueType >= typeStreamV4 {
		if err := d.skipIdempotencyState(); err != nil {
			return nil, err
		}
	}
	return store.NewStream(entries, lastID), nil
}

func (d *decoder) skipIdempotencyState() error {
	if err := d.skipLengths(2); err != nil {
		return err
	}
	producers, err := d.length()
	if err != nil {
		return err
	}
	if producers != 0 {
		return errors.New("idempotent stream producers are not supported")
	}
	return d.skipLengths(2)
}
