package store

import (
	"fmt"
	"testing"
	"time"
)

func TestStoreGetSetTTL(t *testing.T) {
	s := New()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	if _, ok := s.Get("missing"); ok {
		t.Fatal("expected missing key")
	}
	if ttl := s.TTL("missing"); ttl != -2 {
		t.Fatalf("TTL(missing) = %d, want -2", ttl)
	}

	s.Set("k1", "v1", 0)
	if v, ok := s.Get("k1"); !ok || v != "v1" {
		t.Fatalf("Get(k1) = (%q, %v), want (\"v1\", true)", v, ok)
	}
	if ttl := s.TTL("k1"); ttl != -1 {
		t.Fatalf("TTL(k1) = %d, want -1", ttl)
	}

	s.Set("temp", "val", 10*time.Second)
	if ttl := s.TTL("temp"); ttl != 10 {
		t.Fatalf("TTL(temp) = %d, want 10", ttl)
	}

	now = now.Add(4 * time.Second)
	if ttl := s.TTL("temp"); ttl != 6 {
		t.Fatalf("TTL(temp) after 4s = %d, want 6", ttl)
	}

	now = now.Add(6 * time.Second)
	if _, ok := s.Get("temp"); ok {
		t.Fatal("expected temp to be expired")
	}
	if ttl := s.TTL("temp"); ttl != -2 {
		t.Fatalf("TTL(temp) after expiry = %d, want -2", ttl)
	}
}

func TestStoreExpireSample(t *testing.T) {
	s := New()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	// 5 persistent keys + 50 expiring keys (5s) + 10 longer-lived keys (60s).
	for i := range 5 {
		s.Set(fmt.Sprintf("persist:%d", i), "v", 0)
	}
	for i := range 50 {
		s.Set(fmt.Sprintf("short:%d", i), "v", 5*time.Second)
	}
	for i := range 10 {
		s.Set(fmt.Sprintf("long:%d", i), "v", 60*time.Second)
	}

	// Before expiry: nothing should be deleted.
	if deleted := s.ExpireSample(); deleted != 0 {
		t.Fatalf("ExpireSample before expiry deleted %d, want 0", deleted)
	}

	// Advance past 5s: ExpireSample should actively sweep all 50 short keys
	// while keeping the 5 persistent + 10 long keys.
	now = now.Add(10 * time.Second)
	for range 10 {
		if s.ExpireSample() == 0 {
			break
		}
	}

	if got := s.Len(); got != 15 {
		t.Fatalf("Len after active expiration = %d, want 15", got)
	}
	if len(s.expires) != 10 {
		t.Fatalf("expires index len = %d, want 10", len(s.expires))
	}
}
