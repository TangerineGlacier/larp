package auth

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	home := t.TempDir()
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if s.Key("anthropic") != "" || len(s.Providers()) != 0 {
		t.Fatal("new store is not empty")
	}
	if err := s.SetKey("anthropic", "  sk-ant  "); err != nil {
		t.Fatal(err)
	}
	if err := s.SetKey("google", "g-key"); err != nil {
		t.Fatal(err)
	}
	if got := s.Key("anthropic"); got != "sk-ant" {
		t.Errorf("Key = %q, want trimmed sk-ant", got)
	}
	if got := s.Providers(); !slices.Equal(got, []string{"anthropic", "google"}) {
		t.Errorf("Providers = %v", got)
	}

	// Another process opening the same home sees the keys.
	s2, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if s2.Key("google") != "g-key" {
		t.Error("key not persisted")
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(s.Path())
		if err != nil {
			t.Fatal(err)
		}
		if perm := fi.Mode().Perm(); perm != 0o600 {
			t.Errorf("auth.json mode %o, want 600", perm)
		}
	}

	removed, err := s2.Remove("google")
	if err != nil || !removed {
		t.Fatalf("Remove = %v, %v", removed, err)
	}
	if removed, err := s2.Remove("google"); err != nil || removed {
		t.Errorf("second Remove = %v, %v", removed, err)
	}
	// s re-reads the file before writing, so it does not bring back google.
	if err := s.SetKey("openai", "o"); err != nil {
		t.Fatal(err)
	}
	s3, _ := Open(home)
	if got := s3.Providers(); !slices.Equal(got, []string{"anthropic", "openai"}) {
		t.Errorf("after concurrent edits Providers = %v", got)
	}
}

func TestStoreKeepsOtherEntries(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, FileName)
	oauth := `{"type":"oauth","refresh":"r","access":"a","expires":1}`
	if err := os.WriteFile(path, []byte(`{"anthropic":`+oauth+`}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(home)
	if err != nil {
		t.Fatal(err)
	}
	if s.Key("anthropic") != "" {
		t.Error("an oauth entry is not an API key")
	}
	if len(s.Providers()) != 0 {
		t.Error("oauth entry listed as a key")
	}
	if err := s.SetKey("openai", "k"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"refresh": "r"`) {
		t.Errorf("oauth entry lost:\n%s", data)
	}
}

func TestStoreErrors(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, FileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(home); err == nil || !strings.Contains(err.Error(), FileName) {
		t.Errorf("Open of a broken file = %v", err)
	}

	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, FileName), []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(empty)
	if err != nil {
		t.Fatalf("empty file: %v", err)
	}
	if err := s.SetKey("", "k"); err == nil {
		t.Error("empty provider accepted")
	}
	if err := s.SetKey("openai", " "); err == nil {
		t.Error("empty key accepted")
	}
	var nilStore *Store
	if nilStore.Key("x") != "" {
		t.Error("nil store has a key")
	}

	// A home that is a file cannot hold auth.json.
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err = Open(file)
	if err == nil {
		if err := s.SetKey("openai", "k"); err == nil {
			t.Error("SetKey under a file succeeded")
		}
	}
}
