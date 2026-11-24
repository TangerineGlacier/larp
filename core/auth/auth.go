// Package auth stores provider credentials in $LARP_HOME/auth.json (PLAN L1, D-086), in pi's
// auth.json shape: one object per provider name, {"type": "api_key", "key": "…"}. Only API keys
// are written today; entries of other types (pi's "oauth") are kept verbatim when the file is
// rewritten, so a later OAuth flow can share the file.
//
// The file is created with 0600 permissions and replaced atomically. A stored key takes
// precedence over the provider's environment variable, as in pi.
package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// FileName is the credentials file inside the L.A.R.P. home directory.
const FileName = "auth.json"

// TypeAPIKey is the credential type of a stored API key.
const TypeAPIKey = "api_key"

// Credential is one provider's entry in auth.json.
type Credential struct {
	// Type is "api_key" for a key; other types (pi's "oauth") are preserved but not used.
	Type string `json:"type"`
	// Key is the API key, for Type "api_key".
	Key string `json:"key,omitempty"`
}

// Store reads and writes one auth.json file. It is safe for concurrent use.
type Store struct {
	path string
	mu   sync.Mutex
	raw  map[string]json.RawMessage
}

// Open loads the credentials in home. A missing file is an empty store; a file that cannot be
// parsed is an error naming it.
func Open(home string) (*Store, error) {
	s := &Store{path: filepath.Join(home, FileName)}
	raw, err := s.load()
	if err != nil {
		return nil, err
	}
	s.raw = raw
	return s, nil
}

// Path returns the file the store reads and writes.
func (s *Store) Path() string { return s.path }

func (s *Store) load() (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}
	raw := map[string]json.RawMessage{}
	if len(strings.TrimSpace(string(data))) == 0 {
		return raw, nil
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("auth: %s: %w", s.path, err)
	}
	return raw, nil
}

// Key returns the stored API key for provider, or "" when none is stored.
func (s *Store) Key(provider string) string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var c Credential
	if json.Unmarshal(s.raw[provider], &c) != nil || c.Type != TypeAPIKey {
		return ""
	}
	return c.Key
}

// Providers returns the providers with a stored API key, sorted.
func (s *Store) Providers() []string {
	s.mu.Lock()
	names := make([]string, 0, len(s.raw))
	for name := range s.raw {
		names = append(names, name)
	}
	s.mu.Unlock()
	out := names[:0]
	for _, n := range names {
		if s.Key(n) != "" {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// SetKey stores an API key for provider and writes the file.
func (s *Store) SetKey(provider, key string) error {
	provider, key = strings.TrimSpace(provider), strings.TrimSpace(key)
	switch {
	case provider == "":
		return errors.New("auth: no provider")
	case key == "":
		return errors.New("auth: empty API key")
	}
	data, err := json.Marshal(Credential{Type: TypeAPIKey, Key: key})
	if err != nil {
		return err
	}
	return s.update(func(raw map[string]json.RawMessage) bool {
		raw[provider] = data
		return true
	})
}

// Remove deletes provider's entry. It reports whether there was one.
func (s *Store) Remove(provider string) (bool, error) {
	removed := false
	err := s.update(func(raw map[string]json.RawMessage) bool {
		_, removed = raw[provider]
		delete(raw, provider)
		return removed
	})
	return removed, err
}

// update re-reads the file (another larp process may have changed it), applies change and, when it
// reports a change, writes the result.
func (s *Store) update(change func(map[string]json.RawMessage) bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	raw, err := s.load()
	if err != nil {
		return err
	}
	if !change(raw) {
		s.raw = raw
		return nil
	}
	data, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	if err := writeAtomic(s.path, append(data, '\n')); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	s.raw = raw
	return nil
}

// writeAtomic writes data to path through a 0600 temporary file in the same directory.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".auth-*.json")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp) // a no-op after the rename
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
