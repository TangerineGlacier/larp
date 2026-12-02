package policy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetUserHookWritesAndKeepsTheRest(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, FileName)
	backends := []string{"d1", "gemini"}

	// A new file.
	if err := SetUserHook(home, HookPermission, ModeOn, []string{"d1", "gemini"}, []float64{0.7}, backends); err != nil {
		t.Fatal(err)
	}
	hp, ok, err := UserHook(home, HookPermission, backends)
	if err != nil || !ok || hp.Mode != ModeOn || strings.Join(hp.Tiers, ",") != "d1,gemini" || len(hp.Floors) != 1 || hp.Floors[0] != 0.7 {
		t.Fatalf("read back: %+v %v %v", hp, ok, err)
	}

	// Other hooks and other keys of the hook stay; nil tiers and floors keep what was there.
	data, _ := os.ReadFile(path)
	data = []byte(strings.Replace(string(data), `"mode": "on",`, `"mode": "on", "thresholds": {"allow_floor": 0.5},`, 1))
	data = []byte(strings.Replace(string(data), `"hooks": {`, `"hooks": {"route": {"mode": "shadow", "tiers": ["d1"]},`, 1))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetUserHook(home, HookPermission, ModeShadow, nil, nil, backends); err != nil {
		t.Fatal(err)
	}
	hp, _, _ = UserHook(home, HookPermission, backends)
	if hp.Mode != ModeShadow || len(hp.Tiers) != 2 || len(hp.Floors) != 1 || hp.Thresholds["allow_floor"] != 0.5 {
		t.Errorf("after a mode change: %+v", hp)
	}
	if route, ok, _ := UserHook(home, HookRoute, backends); !ok || route.Mode != ModeShadow {
		t.Errorf("another hook was lost: %+v", route)
	}
	// An empty, non-nil floors removes them.
	if err := SetUserHook(home, HookPermission, ModeOn, nil, []float64{}, backends); err != nil {
		t.Fatal(err)
	}
	if hp, _, _ = UserHook(home, HookPermission, backends); len(hp.Floors) != 0 {
		t.Errorf("floors %v", hp.Floors)
	}

	// A bad value is refused, and the file is as it was.
	before, _ := os.ReadFile(path)
	for name, call := range map[string]func() error{
		"an unknown tier": func() error { return SetUserHook(home, HookPermission, ModeOn, []string{"nope"}, nil, backends) },
		"too many floors": func() error {
			return SetUserHook(home, HookPermission, ModeOn, []string{"d1"}, []float64{0.5, 0.6}, backends)
		},
		"a floor out of 01": func() error {
			return SetUserHook(home, HookPermission, ModeOn, []string{"d1"}, []float64{1.5}, backends)
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s was accepted", name)
		}
		if after, _ := os.ReadFile(path); string(after) != string(before) {
			t.Errorf("%s changed the file:\n%s", name, after)
		}
	}
	// A file that is not JSON is not overwritten.
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetUserHook(home, HookPermission, ModeOn, []string{"d1"}, nil, backends); err == nil {
		t.Error("overwrote a broken file")
	}
	if b, _ := os.ReadFile(path); string(b) != "{not json" {
		t.Errorf("file: %s", b)
	}
}
