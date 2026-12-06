// Package store implements a simple single-threaded in-memory key-value store.
// It is designed to be owned exclusively by the server's command event loop.
package store

import "time"

const (
	expireSampleSize   = 20 // max random expiring keys checked per round (matches Redis ACTIVE_EXPIRE_CYCLE_LOOKUPS_PER_LOOP)
	expireMaxRounds    = 16 // max rounds per tick so cleanup never stalls the event loop (at most 320 keys/tick)
	expireRepeatFactor = 4  // repeat if >25% (1/4) of sampled keys were expired
)

type entry struct {
	value     string
	expiresAt int64 // UnixNano; 0 means no expiration
}

func (e entry) isExpired(now int64) bool {
	return e.expiresAt > 0 && now >= e.expiresAt
}

// Store holds keys and string values in memory with lazy and active TTL expiration.
type Store struct {
	data    map[string]entry
	expires map[string]struct{} // keys that have a non-zero expiresAt
	now     func() time.Time
}

// New returns an empty Store.
func New() *Store {
	return &Store{
		data:    make(map[string]entry),
		expires: make(map[string]struct{}),
		now:     time.Now,
	}
}

func (s *Store) deleteKey(key string) {
	delete(s.data, key)
	delete(s.expires, key)
}

// Len returns the number of entries currently stored (including uncollected expired keys).
func (s *Store) Len() int {
	return len(s.data)
}

// Set stores key -> value with an optional TTL (<= 0 means no expiration).
func (s *Store) Set(key, value string, ttl time.Duration) {
	var expiresAt int64
	if ttl > 0 {
		expiresAt = s.now().Add(ttl).UnixNano()
	}
	s.SetWithExpireAt(key, value, expiresAt)
}

// SetWithExpireAt stores key -> value with an explicit expiration timestamp
// (UnixNano; 0 means no expiration). A past timestamp deletes the key.
func (s *Store) SetWithExpireAt(key, value string, expiresAt int64) {
	if expiresAt > 0 && expiresAt <= s.now().UnixNano() {
		s.deleteKey(key)
		return
	}
	if expiresAt > 0 {
		s.expires[key] = struct{}{}
	} else {
		delete(s.expires, key)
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
		s.deleteKey(key)
		return "", false
	}
	return e.value, true
}

// Del deletes key and returns true if it existed and was not expired.
func (s *Store) Del(key string) bool {
	e, ok := s.data[key]
	if !ok {
		return false
	}
	s.deleteKey(key)
	return !e.isExpired(s.now().UnixNano())
}

// Append appends value to key (preserving any existing TTL) and returns the new length.
func (s *Store) Append(key, value string) int64 {
	var existing string
	var expiresAt int64
	if e, ok := s.data[key]; ok {
		if e.isExpired(s.now().UnixNano()) {
			s.deleteKey(key)
		} else {
			existing = e.value
			expiresAt = e.expiresAt
		}
	}
	updated := existing + value
	s.data[key] = entry{value: updated, expiresAt: expiresAt}
	return int64(len(updated))
}

// ExpiresAt returns the key's expiration timestamp (UnixNano, 0 if persistent)
// and whether the key currently exists.
func (s *Store) ExpiresAt(key string) (int64, bool) {
	e, ok := s.data[key]
	if !ok {
		return 0, false
	}
	if e.isExpired(s.now().UnixNano()) {
		s.deleteKey(key)
		return 0, false
	}
	return e.expiresAt, true
}

// SetExpireAt updates the expiration timestamp (UnixNano) on an existing key.
// A zero expiresAt removes the expiration (PERSIST). A past timestamp deletes the key.
func (s *Store) SetExpireAt(key string, expiresAt int64) {
	e, ok := s.data[key]
	if !ok {
		return
	}
	if expiresAt == 0 {
		e.expiresAt = 0
		s.data[key] = e
		delete(s.expires, key)
		return
	}
	if expiresAt <= s.now().UnixNano() {
		s.deleteKey(key)
		return
	}
	e.expiresAt = expiresAt
	s.data[key] = e
	s.expires[key] = struct{}{}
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
		s.deleteKey(key)
		return -2
	}
	if e.expiresAt == 0 {
		return -1
	}
	return (e.expiresAt - now) / int64(time.Second)
}

// ExpireSample runs Redis's probabilistic active expiration cycle:
// sample up to 20 keys with a TTL, delete expired ones, and repeat if >25%
// of the sample was expired (capped at expireMaxRounds to bound latency).
func (s *Store) ExpireSample() int {
	if len(s.expires) == 0 {
		return 0
	}

	now := s.now().UnixNano()
	totalDeleted := 0

	for range expireMaxRounds {
		sampled := 0
		expired := 0

		for key := range s.expires {
			sampled++
			if e, ok := s.data[key]; !ok || e.isExpired(now) {
				s.deleteKey(key)
				expired++
			}
			if sampled >= expireSampleSize {
				break
			}
		}

		totalDeleted += expired
		if sampled == 0 || expired*expireRepeatFactor <= sampled {
			break
		}
	}

	return totalDeleted
}
