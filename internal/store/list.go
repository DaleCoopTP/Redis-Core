package store

const minListCapacity = 8

type List struct {
	ring   []string
	head   int
	length int
}

func NewList(items ...string) *List {
	list := &List{}
	for _, item := range items {
		list.PushBack(item)
	}
	return list
}

func (*List) TypeName() string { return "list" }

func (l *List) Len() int {
	return l.length
}

func (l *List) PushFront(item string) {
	l.grow()
	l.head = (l.head - 1 + len(l.ring)) % len(l.ring)
	l.ring[l.head] = item
	l.length++
}

func (l *List) PushBack(item string) {
	l.grow()
	l.ring[l.index(l.length)] = item
	l.length++
}

func (l *List) PopFront() (string, bool) {
	if l.length == 0 {
		return "", false
	}
	item := l.ring[l.head]
	l.ring[l.head] = ""
	l.head = l.index(1)
	l.length--
	return item, true
}

func (l *List) Slice(first, end int) []string {
	items := make([]string, 0, end-first)
	for i := first; i < end; i++ {
		items = append(items, l.ring[l.index(i)])
	}
	return items
}

func (l *List) index(position int) int {
	return (l.head + position) % len(l.ring)
}

func (l *List) grow() {
	if l.length < len(l.ring) {
		return
	}
	ring := make([]string, max(minListCapacity, 2*len(l.ring)))
	copied := copy(ring, l.ring[l.head:])
	copy(ring[copied:], l.ring[:l.head])
	l.ring, l.head = ring, 0
}
