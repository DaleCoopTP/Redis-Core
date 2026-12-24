package store

import (
	"errors"
	"math"
	"slices"
	"testing"
	"time"
)

func TestListMatchesSliceModel(t *testing.T) {
	list := NewList()
	var model []string
	for i := range 1000 {
		item := string(rune('a' + i%26))
		switch i % 5 {
		case 0, 1:
			list.PushFront(item)
			model = append([]string{item}, model...)
		case 2, 3:
			list.PushBack(item)
			model = append(model, item)
		case 4:
			got, ok := list.PopFront()
			if !ok || got != model[0] {
				t.Fatalf("step %d: popped %q, want %q", i, got, model[0])
			}
			model = model[1:]
		}
		if got := list.Slice(0, list.Len()); !slices.Equal(got, model) {
			t.Fatalf("step %d: got %q, want %q", i, got, model)
		}
	}
}

func TestListPopFromEmpty(t *testing.T) {
	if _, ok := NewList().PopFront(); ok {
		t.Error("popped an item from an empty list")
	}
}

func TestSortedSetOrdering(t *testing.T) {
	set := NewSortedSet(Member{"c", 1}, Member{"a", 2})
	set.Add(Member{"b", 1})
	if added, changed := set.Add(Member{"a", 0}); added || !changed {
		t.Errorf("update reported added=%v changed=%v", added, changed)
	}
	if added, changed := set.Add(Member{"a", 0}); added || changed {
		t.Errorf("repeated add reported added=%v changed=%v", added, changed)
	}
	want := []Member{{"a", 0}, {"b", 1}, {"c", 1}}
	if !slices.Equal(set.Members(), want) {
		t.Errorf("got %v, want %v", set.Members(), want)
	}
	if rank, ok := set.Rank("c"); !ok || rank != 2 {
		t.Errorf("got rank %d, %v", rank, ok)
	}
	if !set.Remove("b") || set.Remove("b") || set.Len() != 2 {
		t.Error("removal is broken")
	}
}

func TestStreamIDGeneration(t *testing.T) {
	stream := &Stream{}
	if id, err := stream.NextIDAt(0); err != nil || id != (StreamID{0, 1}) {
		t.Errorf("first ID at 0: got %v, %v", id, err)
	}
	if err := stream.Add(StreamID{5, 1}, nil); err != nil {
		t.Fatal(err)
	}
	if id, err := stream.NextID(3); err != nil || id != (StreamID{5, 2}) {
		t.Errorf("clock moved back: got %v, %v", id, err)
	}
	if id, err := stream.NextID(9); err != nil || id != (StreamID{9, 0}) {
		t.Errorf("clock moved forward: got %v, %v", id, err)
	}
	if _, err := stream.NextIDAt(4); !errors.Is(err, ErrStreamIDNotNewer) {
		t.Errorf("old milliseconds: got %v", err)
	}
	if err := stream.Add(StreamID{5, 1}, nil); !errors.Is(err, ErrStreamIDNotNewer) {
		t.Errorf("repeated ID: got %v", err)
	}
	if err := stream.Add(StreamID{9, math.MaxUint64}, nil); err != nil {
		t.Fatal(err)
	}
	if id, err := stream.NextID(9); err != nil || id != (StreamID{10, 0}) {
		t.Errorf("sequence overflow: got %v, %v", id, err)
	}
	if err := stream.Add(MaxStreamID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.NextID(1); !errors.Is(err, ErrStreamIDExhausted) {
		t.Errorf("exhausted stream: got %v", err)
	}
}

func TestStreamRange(t *testing.T) {
	stream := &Stream{}
	for i := range uint64(5) {
		if err := stream.Add(StreamID{i + 1, 0}, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(stream.Range(StreamID{2, 0}, StreamID{4, 0})); got != 3 {
		t.Errorf("got %d entries in an inclusive range", got)
	}
	if got := len(stream.Range(StreamID{4, 0}, StreamID{2, 0})); got != 0 {
		t.Errorf("got %d entries in an inverted range", got)
	}
	if got := len(stream.After(StreamID{4, 0})); got != 1 {
		t.Errorf("got %d entries after an exclusive bound", got)
	}
}

func TestParseStreamID(t *testing.T) {
	if id, err := ParseStreamID("5", 7); err != nil || id != (StreamID{5, 7}) {
		t.Errorf("got %v, %v", id, err)
	}
	for _, text := range []string{"", "-", "a-1", "1-b", "1-2-3", "-1"} {
		if _, err := ParseStreamID(text, 0); !errors.Is(err, ErrInvalidStreamID) {
			t.Errorf("%q: got %v", text, err)
		}
	}
}

func TestKeyspaceExpiration(t *testing.T) {
	now := time.Now()
	keyspace := NewKeyspace()
	keyspace.Set("temporary", String("v"))
	keyspace.SetExpiration("temporary", now)
	keyspace.Set("permanent", String("v"))
	if keyspace.Expired("temporary", now.Add(-time.Millisecond)) || !keyspace.Expired("temporary", now) {
		t.Error("expiration boundary is wrong")
	}
	if got := keyspace.ExpiredKeys(now); !slices.Equal(got, []string{"temporary"}) {
		t.Errorf("got expired keys %q", got)
	}
	keyspace.Delete("temporary")
	if got := keyspace.ExpiredKeys(now); len(got) != 0 {
		t.Errorf("deleted key kept its expiration: %q", got)
	}
}
