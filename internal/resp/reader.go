package resp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"strconv"
)

const (
	readBufferSize      = 16 * 1024
	maxCommandArguments = 1024 * 1024
	maxBulkStringSize   = 512 * 1024 * 1024
)

type ProtocolError string

func (e ProtocolError) Error() string {
	return "Protocol error: " + string(e)
}

type countingReader struct {
	source io.Reader
	total  int64
}

func (c *countingReader) Read(buffer []byte) (int, error) {
	count, err := c.source.Read(buffer)
	c.total += int64(count)
	return count, err
}

type Reader struct {
	buffered *bufio.Reader
	counter  *countingReader
}

func NewReader(source io.Reader) *Reader {
	counter := &countingReader{source: source}
	return &Reader{buffered: bufio.NewReaderSize(counter, readBufferSize), counter: counter}
}

func (r *Reader) Consumed() int64 {
	return r.counter.total - int64(r.buffered.Buffered())
}

func (r *Reader) ReadLine() (string, error) {
	line, err := r.buffered.ReadSlice('\n')
	switch {
	case errors.Is(err, bufio.ErrBufferFull):
		return "", ProtocolError("line is too long")
	case errors.Is(err, io.EOF) && len(line) != 0:
		return "", io.ErrUnexpectedEOF
	case err != nil:
		return "", err
	}
	return string(bytes.TrimSuffix(line[:len(line)-1], []byte("\r"))), nil
}

func (r *Reader) ReadCommand() ([]string, error) {
	header, err := r.ReadLine()
	if err != nil {
		return nil, err
	}
	count, err := parseLength(header, '*', maxCommandArguments, "invalid multibulk length")
	if err != nil {
		return nil, err
	}
	var args []string
	for range count {
		arg, err := r.readBulkString()
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
	}
	return args, nil
}

func (r *Reader) ReadPayload(size int64) ([]byte, error) {
	var payload bytes.Buffer
	if _, err := io.CopyN(&payload, r.buffered, size); err != nil {
		return nil, err
	}
	return payload.Bytes(), nil
}

func (r *Reader) readBulkString() (string, error) {
	header, err := r.ReadLine()
	if err != nil {
		return "", err
	}
	length, err := parseLength(header, '$', maxBulkStringSize, "invalid bulk length")
	if err != nil {
		return "", err
	}
	if length < 0 {
		return "", ProtocolError("invalid bulk length")
	}
	payload, err := r.ReadPayload(length + 2)
	if err != nil {
		return "", err
	}
	if string(payload[length:]) != "\r\n" {
		return "", ProtocolError("bulk string is not terminated by CRLF")
	}
	return string(payload[:length]), nil
}

func parseLength(header string, prefix byte, limit int64, invalid string) (int64, error) {
	if header == "" {
		return 0, ProtocolError(fmt.Sprintf("expected '%c', got an empty line", prefix))
	}
	if header[0] != prefix {
		return 0, ProtocolError(fmt.Sprintf("expected '%c', got '%c'", prefix, header[0]))
	}
	length, err := strconv.ParseInt(header[1:], 10, 64)
	if err != nil || length > limit {
		return 0, ProtocolError(invalid)
	}
	return length, nil
}
