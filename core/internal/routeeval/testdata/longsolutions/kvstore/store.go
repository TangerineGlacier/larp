// Package kvstore is an in-memory string key-value store backed by an append-only log, from
// which it can be rebuilt.
package kvstore

import (
	"io"
	"sort"
	"strings"
	"sync"
	"time"
)

// Store maps string keys to string values.
type Store struct {
	// Now is the clock for expiries; nil means time.Now.
	Now func() time.Time

	mu      sync.Mutex
	data    map[string]string
	expires map[string]time.Time
	log     io.Writer
}

// New returns an empty store that appends its changes to log; log may be nil.
func New(log io.Writer) *Store {
	return &Store{data: map[string]string{}, expires: map[string]time.Time{}, log: log}
}

// Replay rebuilds a store from a log.
func Replay(r io.Reader, log io.Writer) (*Store, error) {
	s := New(log)
	err := readLog(r, func(rec record) { s.apply(rec) })
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) apply(r record) {
	delete(s.expires, r.key)
	if r.op == "set" {
		s.data[r.key] = r.value
	} else {
		delete(s.data, r.key)
	}
}

func (s *Store) append(rs ...record) error {
	if s.log == nil {
		return nil
	}
	var b strings.Builder
	for _, r := range rs {
		if err := r.encode(&b); err != nil {
			return err
		}
	}
	_, err := io.WriteString(s.log, b.String())
	return err
}

func (s *Store) live(key string) (string, bool) {
	v, ok := s.data[key]
	if !ok {
		return "", false
	}
	if exp, ok := s.expires[key]; ok && !s.now().Before(exp) {
		return "", false
	}
	return v, true
}

// Set sets key to value.
func (s *Store) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := record{op: "set", key: key, value: value}
	if err := s.append(r); err != nil {
		return err
	}
	s.apply(r)
	return nil
}

// SetTTL sets key to value until ttl from now.
func (s *Store) SetTTL(key, value string, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := record{op: "set", key: key, value: value}
	if err := s.append(r); err != nil {
		return err
	}
	s.apply(r)
	s.expires[key] = s.now().Add(ttl)
	return nil
}

// Get returns the value of key and whether it is set.
func (s *Store) Get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.live(key)
}

// Delete removes key.
func (s *Store) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := record{op: "del", key: key}
	if err := s.append(r); err != nil {
		return err
	}
	s.apply(r)
	return nil
}

// Len returns the number of live keys.
func (s *Store) Len() int {
	return len(s.Keys(""))
}

// Keys returns the live keys with prefix, sorted.
func (s *Store) Keys(prefix string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for k := range s.data {
		if _, ok := s.live(k); ok && strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// Compact writes a minimal log of the live keys.
func (s *Store) Compact(w io.Writer) error {
	for _, k := range s.Keys("") {
		s.mu.Lock()
		v := s.data[k]
		s.mu.Unlock()
		if err := (record{op: "set", key: k, value: v}).encode(w); err != nil {
			return err
		}
	}
	return nil
}

// Tx is a transaction of Batch.
type Tx struct {
	s      *Store
	writes []record
}

// Get returns key as the transaction sees it.
func (tx *Tx) Get(key string) (string, bool) {
	for i := len(tx.writes) - 1; i >= 0; i-- {
		if w := tx.writes[i]; w.key == key {
			return w.value, w.op == "set"
		}
	}
	tx.s.mu.Lock()
	defer tx.s.mu.Unlock()
	return tx.s.live(key)
}

// Set sets key in the transaction.
func (tx *Tx) Set(key, value string) {
	tx.writes = append(tx.writes, record{op: "set", key: key, value: value})
}

// Delete deletes key in the transaction.
func (tx *Tx) Delete(key string) { tx.writes = append(tx.writes, record{op: "del", key: key}) }

// Batch runs fn and applies its writes if it returns nil.
func (s *Store) Batch(fn func(tx *Tx) error) error {
	tx := &Tx{s: s}
	if err := fn(tx); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.append(tx.writes...); err != nil {
		return err
	}
	for _, r := range tx.writes {
		s.apply(r)
	}
	return nil
}
