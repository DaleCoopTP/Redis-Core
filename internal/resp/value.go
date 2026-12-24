package resp

import (
	"strconv"
	"strings"
)

type Value interface {
	appendTo(buffer []byte) []byte
}

type (
	SimpleString string
	Error        string
	Integer      int64
	BulkString   string
	Array        []Value
	Sequence     []Value
	null         string
)

const (
	NullBulkString null = "$-1\r\n"
	NullArray      null = "*-1\r\n"
)

const OK SimpleString = "OK"

var lineBreaks = strings.NewReplacer("\r", " ", "\n", " ")

func (e Error) Error() string {
	return string(e)
}

func (s SimpleString) appendTo(buffer []byte) []byte {
	return appendLine(buffer, '+', lineBreaks.Replace(string(s)))
}

func (e Error) appendTo(buffer []byte) []byte {
	return appendLine(buffer, '-', lineBreaks.Replace(string(e)))
}

func (i Integer) appendTo(buffer []byte) []byte {
	return appendNumber(buffer, ':', int64(i))
}

func (s BulkString) appendTo(buffer []byte) []byte {
	return appendBulkString(buffer, string(s))
}

func (a Array) appendTo(buffer []byte) []byte {
	buffer = appendNumber(buffer, '*', int64(len(a)))
	return Sequence(a).appendTo(buffer)
}

func (s Sequence) appendTo(buffer []byte) []byte {
	for _, value := range s {
		buffer = value.appendTo(buffer)
	}
	return buffer
}

func (n null) appendTo(buffer []byte) []byte {
	return append(buffer, n...)
}

func Encode(value Value) []byte {
	return value.appendTo(nil)
}

func AppendCommand(buffer []byte, args ...string) []byte {
	buffer = appendNumber(buffer, '*', int64(len(args)))
	for _, arg := range args {
		buffer = appendBulkString(buffer, arg)
	}
	return buffer
}

func BulkStrings(items ...string) Array {
	array := make(Array, len(items))
	for i, item := range items {
		array[i] = BulkString(item)
	}
	return array
}

func appendLine(buffer []byte, prefix byte, text string) []byte {
	buffer = append(buffer, prefix)
	buffer = append(buffer, text...)
	return append(buffer, "\r\n"...)
}

func appendNumber(buffer []byte, prefix byte, number int64) []byte {
	buffer = append(buffer, prefix)
	buffer = strconv.AppendInt(buffer, number, 10)
	return append(buffer, "\r\n"...)
}

func appendBulkString(buffer []byte, text string) []byte {
	buffer = appendNumber(buffer, '$', int64(len(text)))
	buffer = append(buffer, text...)
	return append(buffer, "\r\n"...)
}
