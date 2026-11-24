// Package kvstore is an in-memory string key-value store backed by an append-only log, from
// which it can be rebuilt.
package kvstore

import (
	"io"
	"sync"
)

// Store maps string keys to string values. Every change is appended to the log (when there is
// one) before it is applied. It is safe for concurrent use.
type Store struct {
	mu   sync.Mutex
	data map[string]string
	log  io.Writer
}

// New returns an empty store that appends its changes to log; log may be nil.
func New(log io.Writer) *Store {
	return &Store{data: map[string]string{}, log: log}
}

// Replay rebuilds a store from a log, and appends further changes to log (which may be nil).
func Replay(r io.Reader, log io.Writer) (*Store, error) {
	s := New(log)
	err := readLog(r, func(rec record) {
		switch rec.op {
		case "set":
			s.data[rec.key] = rec.value
		case "del":
			delete(s.data, rec.key)
		}
	})
	if err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) append(r record) error {
	if s.log == nil {
		return nil
	}
	return r.encode(s.log)
}

// Set sets key to value.
func (s *Store) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.append(record{op: "set", key: key, value: value}); err != nil {
		return err
	}
	s.data[key] = value
	return nil
}

// Get returns the value of key and whether it is set.
func (s *Store) Get(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[key]
	return v, ok
}

// Delete removes key. Deleting a missing key is not an error, and is still logged.
func (s *Store) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.append(record{op: "del", key: key}); err != nil {
		return err
	}
	delete(s.data, key)
	return nil
}

// Len returns the number of keys.
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data)
}
