package resp

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestEncode(t *testing.T) {
	tests := []struct {
		name  string
		value Value
		want  string
	}{
		{"simple string", SimpleString("OK"), "+OK\r\n"},
		{"error with line breaks", Error("ERR a\r\nb"), "-ERR a  b\r\n"},
		{"integer", Integer(-7), ":-7\r\n"},
		{"bulk string", BulkString("a\r\nb"), "$4\r\na\r\nb\r\n"},
		{"null bulk string", NullBulkString, "$-1\r\n"},
		{"null array", NullArray, "*-1\r\n"},
		{"empty array", Array{}, "*0\r\n"},
		{"nested array", Array{Integer(1), BulkStrings("a")}, "*2\r\n:1\r\n*1\r\n$1\r\na\r\n"},
		{"sequence", Sequence{Integer(1), Integer(2)}, ":1\r\n:2\r\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := string(Encode(test.value)); got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestReadCommandRoundTrip(t *testing.T) {
	commands := [][]string{{"SET", "key", "with\r\nbreaks"}, {"PING"}, {"ECHO", ""}}
	var encoded []byte
	for _, command := range commands {
		encoded = AppendCommand(encoded, command...)
	}
	reader := NewReader(strings.NewReader(string(encoded)))
	for _, want := range commands {
		got, err := reader.ReadCommand()
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
	if reader.Consumed() != int64(len(encoded)) {
		t.Errorf("consumed %d bytes, want %d", reader.Consumed(), len(encoded))
	}
	if _, err := reader.ReadCommand(); err != io.EOF {
		t.Errorf("got %v at the end, want io.EOF", err)
	}
}

func TestReadCommandRejectsMalformedInput(t *testing.T) {
	tests := map[string]string{
		"not an array":        "PING\r\n",
		"empty line":          "\r\n",
		"huge array":          "*99999999999\r\n",
		"huge string":         "*1\r\n$99999999999\r\n",
		"negative string":     "*1\r\n$-1\r\n",
		"not a bulk string":   "*1\r\n:1\r\n",
		"missing terminator":  "*1\r\n$1\r\nabc",
		"line without an end": "*" + strings.Repeat("1", 2*readBufferSize),
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := NewReader(strings.NewReader(input)).ReadCommand()
			var protocolErr ProtocolError
			if !errors.As(err, &protocolErr) {
				t.Errorf("got %v, want a protocol error", err)
			}
		})
	}
}

func TestReadCommandReportsTruncation(t *testing.T) {
	complete := string(AppendCommand(nil, "SET", "key", "value"))
	for size := 1; size < len(complete); size++ {
		if _, err := NewReader(strings.NewReader(complete[:size])).ReadCommand(); err != io.ErrUnexpectedEOF {
			t.Errorf("%d bytes: got %v, want io.ErrUnexpectedEOF", size, err)
		}
	}
}
