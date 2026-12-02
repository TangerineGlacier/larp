package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// SetUserHook sets a hook's mode, tiers and floors in the user's policy file ($LARP_HOME/hooks.json),
// keeping every other key of the file. A nil tiers or floors keeps what the file has (floors: an empty
// non-nil slice removes them). The result is checked as a policy file is when it is loaded (tiers must
// name backends, there may be no more floors than tiers) before it is written; on an error the file is
// untouched. backends are the names defined under decide.backends in settings.json.
func SetUserHook(home string, h Hook, mode Mode, tiers []string, floors []float64, backends []string) error {
	path := filepath.Join(home, FileName)
	root := map[string]json.RawMessage{}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return fmt.Errorf("policy: %w", err)
	case len(bytes.TrimSpace(data)) > 0:
		if err := json.Unmarshal(data, &root); err != nil {
			return fmt.Errorf("policy: %s: %w", path, err)
		}
	}
	hooks := map[string]map[string]json.RawMessage{}
	if raw, ok := root["hooks"]; ok {
		if err := json.Unmarshal(raw, &hooks); err != nil {
			return fmt.Errorf("policy: %s: hooks: %w", path, err)
		}
	}
	hook := hooks[string(h)]
	if hook == nil {
		hook = map[string]json.RawMessage{}
	}
	set := func(key string, v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		hook[key] = b
		return nil
	}
	if err := set("mode", mode); err != nil {
		return err
	}
	if tiers != nil {
		if err := set("tiers", tiers); err != nil {
			return err
		}
	}
	if floors != nil {
		if len(floors) == 0 {
			delete(hook, "floors")
		} else if err := set("floors", floors); err != nil {
			return err
		}
	}
	hooks[string(h)] = hook
	b, err := json.Marshal(hooks)
	if err != nil {
		return err
	}
	root["hooks"] = b
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	// Validate what will be written as a load would, so a bad value never reaches the file.
	p, err := Parse(path, out, backends)
	if err != nil {
		return err
	}
	if err := checkFloorCounts(p); err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	tmp, err := os.CreateTemp(home, ".hooks-*.json")
	if err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		return fmt.Errorf("policy: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("policy: %w", err)
	}
	return nil
}

// UserHook reads a hook's policy from the user's file alone (not the project's, not the defaults'),
// ok false when the file does not say anything about it.
func UserHook(home string, h Hook, backends []string) (HookPolicy, bool, error) {
	p, ok, err := readFile(filepath.Join(home, FileName), backends)
	if err != nil || !ok {
		return HookPolicy{}, false, err
	}
	hp, ok := p.Hooks[h]
	return hp, ok, nil
}
