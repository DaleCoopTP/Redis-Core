package rdb

import (
	"errors"
	"hash/crc64"
)

const (
	magic        = "REDIS"
	version      = "0011"
	headerSize   = len(magic) + len(version)
	checksumSize = 8
)

const (
	typeString         = 0
	typeList           = 1
	typeSortedSetASCII = 3
	typeSortedSet      = 5
	typeStreamV1       = 15
	typeSortedSetPack  = 17
	typeQuickList      = 18
	typeStreamV2       = 19
	typeStreamV3       = 21
	typeStreamV4       = 26
	typeStreamV5       = 27
)

const (
	opcodeFunction     = 0xF5
	opcodeIdle         = 0xF8
	opcodeFrequency    = 0xF9
	opcodeMetadata     = 0xFA
	opcodeTableSizes   = 0xFB
	opcodeExpiryMillis = 0xFC
	opcodeExpirySecond = 0xFD
	opcodeDatabase     = 0xFE
	opcodeEnd          = 0xFF
)

const (
	encodingInt8  = 0
	encodingInt16 = 1
	encodingInt32 = 2
	encodingLZF   = 3
)

const (
	quickListPlain  = 1
	quickListPacked = 2
)

const (
	streamEntryDeleted    = 1
	streamEntrySameFields = 2
)

const jonesPolynomial = 0x95AC9329AC4BC9B5

var (
	errTruncated = errors.New("unexpected end of data")

	checksumTable = crc64.MakeTable(jonesPolynomial)
)

func checksum(data []byte) uint64 {
	return ^crc64.Update(^uint64(0), checksumTable, data)
}
