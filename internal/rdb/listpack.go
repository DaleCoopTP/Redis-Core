package rdb

import (
	"encoding/binary"
	"math"
	"strconv"
)

const (
	listPackHeaderSize = 6
	listPackEnd        = 0xFF
)

type listPackBuilder struct {
	data  []byte
	count int
}

func newListPack() *listPackBuilder {
	return &listPackBuilder{data: make([]byte, listPackHeaderSize)}
}

func (b *listPackBuilder) appendInteger(value int64) {
	if value >= 0 && value < 1<<7 {
		b.appendElement([]byte{byte(value)}, "")
		return
	}
	b.appendElement(binary.LittleEndian.AppendUint64([]byte{0xF4}, uint64(value)), "")
}

func (b *listPackBuilder) appendString(text string) {
	size := len(text)
	switch {
	case size < 1<<6:
		b.appendElement([]byte{0x80 | byte(size)}, text)
	case size < 1<<12:
		b.appendElement([]byte{0xE0 | byte(size>>8), byte(size)}, text)
	default:
		b.appendElement(binary.LittleEndian.AppendUint32([]byte{0xF0}, uint32(size)), text)
	}
}

func (b *listPackBuilder) appendElement(header []byte, body string) {
	b.data = append(b.data, header...)
	b.data = append(b.data, body...)
	size := len(header) + len(body)
	for i := backLengthSize(size) - 1; i >= 0; i-- {
		digit := byte(size>>(7*i)) & 0x7F
		if i != backLengthSize(size)-1 {
			digit |= 0x80
		}
		b.data = append(b.data, digit)
	}
	b.count++
}

func (b *listPackBuilder) finish() []byte {
	b.data = append(b.data, listPackEnd)
	binary.LittleEndian.PutUint32(b.data, uint32(len(b.data)))
	binary.LittleEndian.PutUint16(b.data[4:], uint16(min(b.count, math.MaxUint16)))
	return b.data
}

func backLengthSize(size int) int {
	switch {
	case size < 1<<7:
		return 1
	case size < 1<<14-1:
		return 2
	case size < 1<<21-1:
		return 3
	case size < 1<<28-1:
		return 4
	default:
		return 5
	}
}

func decodeListPack(data string) ([]string, error) {
	r := &reader{remaining: []byte(data)}
	if _, err := r.take(listPackHeaderSize); err != nil {
		return nil, err
	}
	var elements []string
	for {
		before := len(r.remaining)
		first, err := r.byte()
		if err != nil {
			return nil, err
		}
		if first == listPackEnd {
			return elements, nil
		}
		element, err := r.listPackElement(first)
		if err != nil {
			return nil, err
		}
		if _, err := r.take(uint64(backLengthSize(before - len(r.remaining)))); err != nil {
			return nil, err
		}
		elements = append(elements, element)
	}
}

func (r *reader) listPackElement(first byte) (string, error) {
	switch {
	case first>>7 == 0:
		return strconv.Itoa(int(first)), nil
	case first>>6 == 0b10:
		return r.text(uint64(first & 0x3F))
	case first>>5 == 0b110:
		second, err := r.byte()
		value := int16(uint16(first)<<11|uint16(second)<<3) >> 3
		return strconv.Itoa(int(value)), err
	case first>>4 == 0b1110:
		second, err := r.byte()
		if err != nil {
			return "", err
		}
		return r.text(uint64(first&0x0F)<<8 | uint64(second))
	case first == 0xF0:
		size, err := r.littleEndian(4)
		if err != nil {
			return "", err
		}
		return r.text(size)
	case first == 0xF1:
		return r.signedInteger(2)
	case first == 0xF2:
		return r.signedInteger(3)
	case first == 0xF3:
		return r.signedInteger(4)
	case first == 0xF4:
		return r.signedInteger(8)
	default:
		return "", errUnknownEncoding(first)
	}
}
