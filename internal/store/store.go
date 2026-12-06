// Package store implements a simple single-threaded in-memory key-value store.
// It is designed to be owned exclusively by the server's command event loop.
package store

import "time"

type entry struct {
	value     string
	expiresAt int64 // UnixNano; 0 means no expiration
}

func (e entry) isExpired(now int64) bool {
	return e.expiresAt > 0 && now >= e.expiresAt
}

// Store holds keys and string values in memory with lazy TTL expiration.
type Store struct {
	data map[string]entry
	now  func() time.Time
}

// New returns an empty Store.
func New() *Store {
	return &Store{
		data: make(map[string]entry),
		now:  time.Now,
	}
}

// Set stores key -> value with an optional TTL (<= 0 means no expiration).
func (s *Store) Set(key, value string, ttl time.Duration) {
	var expiresAt int64
	if ttl > 0 {
		expiresAt = s.now().Add(ttl).UnixNano()
	}
	s.data[key] = entry{
		value:     value,
		expiresAt: expiresAt,
	}
}

// Get returns the value for key, or ("", false) if missing or expired.
func (s *Store) Get(key string) (string, bool) {
	e, ok := s.data[key]
	if !ok {
		return "", false
	}
	if e.isExpired(s.now().UnixNano()) {
		delete(s.data, key)
		return "", false
	}
	return e.value, true
}

// TTL returns the remaining time-to-live for key in seconds:
//   - >= 0: remaining seconds
//   - -1: key exists with no expiration
//   - -2: key does not exist (or has expired)
func (s *Store) TTL(key string) int64 {
	e, ok := s.data[key]
	if !ok {
		return -2
	}
	now := s.now().UnixNano()
	if e.isExpired(now) {
		delete(s.data, key)
		return -2
	}
	if e.expiresAt == 0 {
		return -1
	}
	return (e.expiresAt - now) / int64(time.Second)
}
