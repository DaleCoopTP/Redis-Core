package rdb

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"
)

type reader struct {
	remaining []byte
}

func errUnknownEncoding(encoding byte) error {
	return fmt.Errorf("unknown encoding 0x%02X", encoding)
}

func (r *reader) take(count uint64) ([]byte, error) {
	if count > uint64(len(r.remaining)) {
		return nil, errTruncated
	}
	taken := r.remaining[:count]
	r.remaining = r.remaining[count:]
	return taken, nil
}

func (r *reader) byte() (byte, error) {
	taken, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return taken[0], nil
}

func (r *reader) text(size uint64) (string, error) {
	raw, err := r.take(size)
	return string(raw), err
}

func (r *reader) littleEndian(size int) (uint64, error) {
	raw, err := r.take(uint64(size))
	if err != nil {
		return 0, err
	}
	var padded [8]byte
	copy(padded[:], raw)
	return binary.LittleEndian.Uint64(padded[:]), nil
}

func (r *reader) signedInteger(size int) (string, error) {
	value, err := r.littleEndian(size)
	if err != nil {
		return "", err
	}
	unused := 64 - 8*size
	return strconv.FormatInt(int64(value<<unused)>>unused, 10), nil
}

func (r *reader) length() (uint64, error) {
	length, encoded, err := r.lengthOrEncoding()
	if err != nil {
		return 0, err
	}
	if encoded {
		return 0, errors.New("expected a length, got a string encoding")
	}
	return length, nil
}

func (r *reader) skipLengths(count int) error {
	for range count {
		if _, err := r.length(); err != nil {
			return err
		}
	}
	return nil
}

func (r *reader) lengthOrEncoding() (length uint64, encoded bool, err error) {
	first, err := r.byte()
	if err != nil {
		return 0, false, err
	}
	switch first >> 6 {
	case 0b00:
		return uint64(first), false, nil
	case 0b01:
		second, err := r.byte()
		return uint64(first&0x3F)<<8 | uint64(second), false, err
	case 0b11:
		return uint64(first & 0x3F), true, nil
	}
	switch first {
	case 0x80:
		raw, err := r.take(4)
		if err != nil {
			return 0, false, err
		}
		return uint64(binary.BigEndian.Uint32(raw)), false, nil
	case 0x81:
		raw, err := r.take(8)
		if err != nil {
			return 0, false, err
		}
		return binary.BigEndian.Uint64(raw), false, nil
	default:
		return 0, false, fmt.Errorf("invalid length prefix 0x%02X", first)
	}
}

func (r *reader) string() (string, error) {
	length, encoded, err := r.lengthOrEncoding()
	if err != nil {
		return "", err
	}
	if !encoded {
		return r.text(length)
	}
	switch length {
	case encodingInt8:
		return r.signedInteger(1)
	case encodingInt16:
		return r.signedInteger(2)
	case encodingInt32:
		return r.signedInteger(4)
	case encodingLZF:
		return r.compressedString()
	default:
		return "", errUnknownEncoding(byte(length))
	}
}

func (r *reader) compressedString() (string, error) {
	compressedSize, err := r.length()
	if err != nil {
		return "", err
	}
	originalSize, err := r.length()
	if err != nil {
		return "", err
	}
	compressed, err := r.take(compressedSize)
	if err != nil {
		return "", err
	}
	return decompressLZF(compressed, originalSize)
}

func (r *reader) asciiFloat() (float64, error) {
	size, err := r.byte()
	if err != nil {
		return 0, err
	}
	switch size {
	case 253:
		return math.NaN(), nil
	case 254:
		return math.Inf(1), nil
	case 255:
		return math.Inf(-1), nil
	}
	text, err := r.text(uint64(size))
	if err != nil {
		return 0, err
	}
	return strconv.ParseFloat(text, 64)
}

func decompressLZF(compressed []byte, originalSize uint64) (string, error) {
	r := &reader{remaining: compressed}
	var output []byte
	for len(r.remaining) != 0 {
		control, err := r.byte()
		if err != nil {
			return "", err
		}
		if control < 32 {
			literal, err := r.take(uint64(control) + 1)
			if err != nil {
				return "", err
			}
			output = append(output, literal...)
		} else if output, err = r.copyBackReference(output, control); err != nil {
			return "", err
		}
		if uint64(len(output)) > originalSize {
			return "", errors.New("compressed string exceeds its declared length")
		}
	}
	if uint64(len(output)) != originalSize {
		return "", errors.New("compressed string is shorter than its declared length")
	}
	return string(output), nil
}

func (r *reader) copyBackReference(output []byte, control byte) ([]byte, error) {
	length := int(control >> 5)
	if length == 7 {
		extra, err := r.byte()
		if err != nil {
			return nil, err
		}
		length += int(extra)
	}
	low, err := r.byte()
	if err != nil {
		return nil, err
	}
	start := len(output) - (int(control&0x1F)<<8 | int(low)) - 1
	if start < 0 {
		return nil, errors.New("invalid back reference in a compressed string")
	}
	for i := range length + 2 {
		output = append(output, output[start+i])
	}
	return output, nil
}
