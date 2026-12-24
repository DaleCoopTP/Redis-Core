package rdb

import (
	"encoding/base64"
	"fmt"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/codecrafters-io/redis-starter-go/internal/store"
)

const emptyRedisSnapshot = "UkVESVMwMDEx+glyZWRpcy12ZXIFNy4yLjD6CnJlZGlzLWJpdHPAQPoFY3RpbWXCbQi8ZfoIdXNlZC1tZW3CsMQQAPoIYW9mLWJhc2XAAP/wbjv+wP9aog=="

func sampleKeyspace(t *testing.T) *store.Keyspace {
	t.Helper()
	keyspace := store.NewKeyspace()
	for _, size := range []int{0, 63, 64, 1<<14 - 1, 1 << 14} {
		keyspace.Set(fmt.Sprintf("string-%d", size), store.String(strings.Repeat("x", size)))
	}
	keyspace.SetExpiration("string-0", time.UnixMilli(1_900_000_000_123))
	keyspace.Set("list", store.NewList("a", "", "-5", strings.Repeat("y", 5000)))
	keyspace.Set("zset", store.NewSortedSet(
		store.Member{Name: "low", Score: math.Inf(-1)},
		store.Member{Name: "middle", Score: 0.1},
		store.Member{Name: "high", Score: math.Inf(1)},
	))
	stream := &store.Stream{}
	for i := range uint64(250) {
		id := store.StreamID{Milliseconds: i/3 + 1, Sequence: 5 - i%3 + 3*(i%3)}
		fields := []string{"index", fmt.Sprint(i), "long", strings.Repeat("z", int(i)*30)}
		if err := stream.Add(id, fields); err != nil {
			t.Fatal(err)
		}
	}
	keyspace.Set("stream", stream)
	return keyspace
}

func TestRoundTrip(t *testing.T) {
	original := sampleKeyspace(t)
	decoded, err := Decode(Encode(original))
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Len() != original.Len() {
		t.Errorf("got %d keys, want %d", decoded.Len(), original.Len())
	}
	for key, want := range original.All() {
		got, _ := decoded.Get(key)
		if !reflect.DeepEqual(contents(got), contents(want)) {
			t.Errorf("%s changed after a round trip", key)
		}
	}
	wantExpiration, _ := original.Expiration("string-0")
	if got, ok := decoded.Expiration("string-0"); !ok || !got.Equal(wantExpiration) {
		t.Errorf("got expiration %v, %v, want %v", got, ok, wantExpiration)
	}
}

func contents(value store.Value) any {
	switch value := value.(type) {
	case *store.List:
		return value.Slice(0, value.Len())
	case *store.SortedSet:
		return value.Members()
	case *store.Stream:
		return []any{value.Entries(), value.LastID()}
	default:
		return value
	}
}

func TestDecodeRedisSnapshot(t *testing.T) {
	data, err := base64.StdEncoding.DecodeString(emptyRedisSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	keyspace, err := Decode(data)
	if err != nil || keyspace.Len() != 0 {
		t.Fatalf("got %v, %v", keyspace, err)
	}
	data[len(data)-1] ^= 1
	if _, err := Decode(data); err == nil {
		t.Error("a wrong checksum was accepted")
	}
}

func TestDecodeCompactEncodings(t *testing.T) {
	data := "REDIS0011\xFE\x00\xFB\x04\x00" +
		"\x00\x02i8\xC0\xFB" +
		"\x00\x03i16\xC1\x39\x30" +
		"\x00\x03i32\xC2\xFF\xFF\xFF\xFF" +
		"\x00\x03lzf\xC3\x05\x0A\x00a\xE0\x00\x00" +
		"\xFF"
	keyspace, err := Decode([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]store.String{"i8": "-5", "i16": "12345", "i32": "-1", "lzf": "aaaaaaaaaa"} {
		if got, _ := keyspace.Get(key); got != want {
			t.Errorf("%s: got %q, want %q", key, got, want)
		}
	}
}

func TestDecodeListPackIntegers(t *testing.T) {
	body := "\x07\x01" + "\xDF\xFF\x02" + "\xC1\x00\x02" + "\xF1\xD4\xFE\x03" + "\xF2\x00\x00\x80\x04" + "\xF3\x00\x00\x00\x80\x05"
	elements, err := decodeListPack("\x00\x00\x00\x00\x06\x00" + body + "\xFF")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"7", "-1", "256", "-300", "-8388608", "-2147483648"}
	if !reflect.DeepEqual(elements, want) {
		t.Errorf("got %q, want %q", elements, want)
	}
}

func TestDecodeRejectsDamagedData(t *testing.T) {
	data := Encode(sampleKeyspace(t))
	step := max(len(data)/500, 1)
	for size := 0; size < len(data)-checksumSize; size += step {
		if _, err := Decode(data[:size]); err == nil {
			t.Fatalf("accepted only %d bytes of %d", size, len(data))
		}
	}
	if _, err := Decode([]byte("REDIS0011\x04\x01h\x00\xFF")); err == nil {
		t.Error("an unsupported type was accepted")
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte("REDIS0011\x00\x01k\x01v\xFF"))
	f.Add([]byte("REDIS0011\x0F\x01s\x00\x00\x00\x00\x00\xFF"))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = Decode(data)
	})
}
