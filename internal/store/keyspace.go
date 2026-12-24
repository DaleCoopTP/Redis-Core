package store

import (
	"iter"
	"maps"
	"time"
)

type Value interface {
	TypeName() string
}

type String string

func (String) TypeName() string { return "string" }

type Keyspace struct {
	values      map[string]Value
	expirations map[string]time.Time
}

func NewKeyspace() *Keyspace {
	return &Keyspace{
		values:      make(map[string]Value),
		expirations: make(map[string]time.Time),
	}
}

func (k *Keyspace) Len() int {
	return len(k.values)
}

func (k *Keyspace) Get(key string) (Value, bool) {
	value, exists := k.values[key]
	return value, exists
}

func (k *Keyspace) Set(key string, value Value) {
	k.values[key] = value
}

func (k *Keyspace) Delete(key string) {
	delete(k.values, key)
	delete(k.expirations, key)
}

func (k *Keyspace) All() iter.Seq2[string, Value] {
	return maps.All(k.values)
}

func (k *Keyspace) Expiration(key string) (time.Time, bool) {
	expiresAt, exists := k.expirations[key]
	return expiresAt, exists
}

func (k *Keyspace) SetExpiration(key string, expiresAt time.Time) {
	k.expirations[key] = expiresAt
}

func (k *Keyspace) ClearExpiration(key string) {
	delete(k.expirations, key)
}

func (k *Keyspace) Expired(key string, now time.Time) bool {
	expiresAt, exists := k.expirations[key]
	return exists && !now.Before(expiresAt)
}

func (k *Keyspace) ExpiredKeys(now time.Time) []string {
	var expired []string
	for key, expiresAt := range k.expirations {
		if !now.Before(expiresAt) {
			expired = append(expired, key)
		}
	}
	return expired
}
