package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/cache"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/permission"
)

func writeSettings(t *testing.T, body string) string {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, FileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestLoad(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil || !reflect.DeepEqual(s, Settings{}) {
		t.Fatalf("missing file: %+v %v", s, err)
	}
	home := writeSettings(t, `{"defaultProvider":"anthropic","defaultModel":"claude-sonnet-5-5","defaultThinkingLevel":"high",
		"compaction":{"enabled":false,"keepRecentTokens":5000,"defaultContextWindow":64000},"someOtherPiSetting":true}`)
	s, err = Load(home)
	if err != nil || s.DefaultProvider != "anthropic" || s.DefaultModel != "claude-sonnet-5-5" || s.DefaultThinkingLevel != contract.ThinkingHigh {
		t.Fatalf("%+v %v", s, err)
	}
	cs := s.CompactionSettings()
	if cs.Enabled || cs.KeepRecentTokens != 5000 || cs.DefaultContextWindow != 64000 || cs.ReserveTokens != compaction.DefaultSettings.ReserveTokens {
		t.Errorf("compaction %+v", cs)
	}
	if got := (Settings{}).CompactionSettings(); got != compaction.DefaultSettings {
		t.Errorf("defaults %+v", got)
	}
	for _, bad := range []string{`{`, `{"defaultThinkingLevel":"huge"}`, `{"compaction":{"reserveTokens":-1}}`, `{"compaction":{"defaultContextWindow":-1}}`, `{"maxOutputTokens":-1}`, `{"maxTurns":-1}`, `{"subagentMaxTurns":-2}`, `{"promptCache":{"ttl":"2h"}}`, `{"eviction":{"everyTurns":-1}}`} {
		if _, err := Load(writeSettings(t, bad)); err == nil || !strings.Contains(err.Error(), FileName) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, FileName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Error("an unreadable settings file was accepted")
	}
}

func m(provider, id string) contract.ModelInfo {
	return contract.ModelInfo{ID: id, Provider: provider, DisplayName: id, API: provider + "-api", ContextWindow: 100}
}

// A small catalog with the shapes that matter: a dated and an alias ID, the same ID on two
// providers, and an ID containing a slash.
func testResolver(usable ...string) Resolver {
	r := Resolver{Models: []contract.ModelInfo{
		m("anthropic", "claude-sonnet-5-5"), m("anthropic", "claude-sonnet-4-5"), m("anthropic", "claude-sonnet-4-5-20250929"),
		m("anthropic", "claude-opus-5-5"),
		m("groq", "gpt-oss-120b"), m("cerebras", "gpt-oss-120b"),
		m("openrouter", "anthropic/claude-sonnet-5-5"),
	}}
	if len(usable) > 0 {
		r.Usable = func(p string) bool {
			for _, u := range usable {
				if u == p {
					return true
				}
			}
			return false
		}
	}
	return r
}

func TestResolve(t *testing.T) {
	r := testResolver()
	cases := []struct{ ref, want string }{
		{"anthropic/claude-sonnet-5-5", "anthropic/claude-sonnet-5-5"},
		{"Anthropic/Claude-Sonnet-5-5", "anthropic/claude-sonnet-5-5"},
		{"claude-opus-5-5", "anthropic/claude-opus-5-5"},
		{"openrouter/anthropic/claude-sonnet-5-5", "openrouter/anthropic/claude-sonnet-5-5"},
		{"sonnet-4-5", "anthropic/claude-sonnet-4-5"},       // the alias, not the dated version
		{"anthropic/sonnet", "anthropic/claude-sonnet-5-5"}, // fuzzy within the named provider: the newest
		{"groq/gpt-oss-120b", "groq/gpt-oss-120b"},
	}
	for _, tc := range cases {
		c, err := r.Resolve(tc.ref)
		if err != nil || c.Model.Provider+"/"+c.Model.ID != tc.want || c.Thinking != "" || c.Warning != "" {
			t.Errorf("%q: %+v %v, want %s", tc.ref, c, err, tc.want)
		}
	}
	c, err := r.Resolve("claude-sonnet-5-5:high")
	if err != nil || c.Model.ID != "claude-sonnet-5-5" || c.Thinking != contract.ThinkingHigh {
		t.Errorf("suffix: %+v %v", c, err)
	}
	c, err = r.Resolve("anthropic/claude-opus-5-5:warp")
	if err != nil || c.Model.ID != "claude-opus-5-5" || c.Thinking != "" || !strings.Contains(c.Warning, "warp") {
		t.Errorf("invalid suffix: %+v %v", c, err)
	}
}

func TestResolveAmbiguityAndKeys(t *testing.T) {
	var amb *AmbiguousError
	if _, err := testResolver().Resolve("gpt-oss-120b"); !errors.As(err, &amb) || len(amb.Candidates) != 2 || !strings.Contains(err.Error(), "provider/id") {
		t.Errorf("same id on two providers: %v", err)
	}
	// A key breaks the tie.
	if c, err := testResolver("cerebras").Resolve("gpt-oss-120b"); err != nil || c.Model.Provider != "cerebras" {
		t.Errorf("usable provider: %+v %v", c, err)
	}
	// A partial match on several providers prefers the usable ones.
	if c, err := testResolver("openrouter").Resolve("sonnet-5-5"); err != nil || c.Model.Provider != "openrouter" {
		t.Errorf("usable fuzzy: %+v %v", c, err)
	}
	if _, err := testResolver().Resolve("oss-120"); !errors.As(err, &amb) {
		t.Errorf("fuzzy tie across providers: %v", err)
	}
}

func TestResolveTyposAndUnknownIDs(t *testing.T) {
	r := testResolver()
	var nf *NotFoundError
	_, err := r.Resolve("anthropic/claude-sonet-5-5")
	if !errors.As(err, &nf) || len(nf.Suggestions) == 0 || nf.Suggestions[0] != "anthropic/claude-sonnet-5-5" || !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("typo: %v", err)
	}
	if _, err := r.Resolve("claude-sonet-5-5"); !errors.As(err, &nf) || len(nf.Suggestions) == 0 {
		t.Errorf("bare typo: %v", err)
	}
	if _, err := r.Resolve("zzzzzzzz"); !errors.As(err, &nf) || len(nf.Suggestions) != 0 || strings.Contains(err.Error(), "did you mean") {
		t.Errorf("nothing close: %v", err)
	}
	if _, err := r.Resolve("  "); !errors.As(err, &nf) {
		t.Errorf("empty: %v", err)
	}
	// A new model on a known provider resolves with the provider's limits and a warning.
	c, err := r.Resolve("anthropic/claude-mythos-9:low")
	if err != nil || c.Model.ID != "claude-mythos-9" || c.Model.Provider != "anthropic" || c.Model.API != "anthropic-api" ||
		c.Model.Pricing != nil || c.Thinking != contract.ThinkingLow || !strings.Contains(c.Warning, "not in the model catalog") {
		t.Errorf("unknown id: %+v %v", c, err)
	}
}

// A registered provider the catalog has no models for (a local Ollama) takes any ID, with no
// limits to borrow and no warning.
func TestResolveUncatalogedProvider(t *testing.T) {
	r := NewResolver([]string{"anthropic", "ollama"}, nil)
	c, err := r.Resolve("ollama/qwen2.5-coder:latest")
	if err != nil || c.Model.ID != "qwen2.5-coder:latest" || c.Model.Provider != "ollama" || c.Model.ContextWindow != 0 ||
		c.Thinking != "" || c.Warning != "" {
		t.Errorf("ollama: %+v %v", c, err)
	}
	if c, err := r.Resolve("ollama/qwen3.5:high"); err != nil || c.Model.ID != "qwen3.5" || c.Thinking != contract.ThinkingHigh {
		t.Errorf("thinking suffix: %+v %v", c, err)
	}
	var nf *NotFoundError
	if _, err := NewResolver([]string{"anthropic"}, nil).Resolve("ollama/qwen3.5"); !errors.As(err, &nf) {
		t.Errorf("unregistered provider: %v", err)
	}
}

func TestPick(t *testing.T) {
	r := NewResolver([]string{"anthropic", "openai", "groq"}, func(p string) bool { return p == "openai" })
	c, err := r.Pick("", Settings{})
	if err != nil || c.Model.Provider != "openai" || c.Model.ID != "gpt-6.1-sol" || c.Thinking != DefaultThinkingLevel {
		t.Errorf("first usable default: %+v %v", c, err)
	}
	c, err = r.Pick("", Settings{DefaultProvider: "openai", DefaultModel: "gpt-6.1-sol", DefaultThinkingLevel: contract.ThinkingLow})
	if err != nil || c.Model.ID != "gpt-6.1-sol" || c.Thinking != contract.ThinkingLow {
		t.Errorf("settings default: %+v %v", c, err)
	}
	// A settings default whose provider has no key is skipped.
	c, err = r.Pick("", Settings{DefaultProvider: "anthropic", DefaultModel: "claude-opus-5-5"})
	if err != nil || c.Model.Provider != "openai" {
		t.Errorf("unusable settings default: %+v %v", c, err)
	}
	c, err = r.Pick("anthropic/claude-sonnet-5-5:high", Settings{DefaultThinkingLevel: contract.ThinkingLow})
	if err != nil || c.Model.ID != "claude-sonnet-5-5" || c.Thinking != contract.ThinkingHigh || c.Model.ContextWindow == 0 {
		t.Errorf("explicit: %+v %v", c, err)
	}
	if _, err := r.Pick("", Settings{DefaultModel: "nonsense-model-x"}); err == nil || !strings.Contains(err.Error(), "defaultModel") {
		t.Errorf("bad settings default: %v", err)
	}
	if _, err := r.Pick("anthropic/claude-sonet-5-5", Settings{}); err == nil {
		t.Error("a typo was picked")
	}
	none := NewResolver([]string{"anthropic"}, func(string) bool { return false })
	if _, err := none.Pick("", Settings{}); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Errorf("no keys: %v", err)
	}
}

func TestLoadDecideBackends(t *testing.T) {
	home := writeSettings(t, `{"decide":{"backends":{
		"jev":{"type":"system-one","url":"https://api.typesafe.ai/v1/","apiKeyEnv":"TYPESAFE_API_KEY","model":"jev-latest"},
		"local":{"type":"chat","provider":"ollama","model":"qwen3.5"},
		"gemini":{"type":"gemini","apiKeyEnv":"GEMINI_API_KEY"}}}}`)
	s, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	b := s.DecideBackends()
	if len(b) != 3 || b["gemini"].Type != "gemini" || b["jev"].APIKeyEnv != "TYPESAFE_API_KEY" || b["local"].Provider != "ollama" {
		t.Errorf("%+v", b)
	}
	if (Settings{}).DecideBackends() != nil {
		t.Error("backends without settings")
	}

	_, err = Load(writeSettings(t, `{"decide":{"backends":{"broken":{"type":"system-one","model":"m"}}}}`))
	if err == nil || !strings.Contains(err.Error(), "decide.backends.broken") || !strings.Contains(err.Error(), FileName) {
		t.Errorf("invalid backend: %v", err)
	}
	_, err = Load(writeSettings(t, `{"decide":{"backends":{"g":{"type":"gemini"}}}}`))
	if err == nil || !strings.Contains(err.Error(), "decide.backends.g") || !strings.Contains(err.Error(), "apiKey") {
		t.Errorf("gemini without a key: %v", err)
	}
}

func TestPermissionsSettings(t *testing.T) {
	home := t.TempDir()
	write := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, FileName), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if s, err := Load(home); err != nil || s.Permissions != nil || s.PermissionConfig().Mode != "" {
		t.Errorf("no settings: %+v %v", s, err)
	}
	write(`{"permissions":{"mode":"auto","allow":["bash(go test)","edit"],"deny":["bash(curl)"],"allowWritesOutsideCWD":true}}`)
	s, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	c := s.PermissionConfig()
	if c.Mode != "auto" || len(c.Allow) != 2 || c.Deny[0] != "bash(curl)" || !c.AllowWritesOutsideCWD {
		t.Errorf("%+v", c)
	}
	for _, bad := range []string{
		`{"permissions":{"mode":"yolo"}}`, `{"permissions":{"allow":["bash(x"]}}`, `{"permissions":{"deny":["write(x)"]}}`,
	} {
		write(bad)
		if _, err := Load(home); err == nil || !strings.Contains(err.Error(), "permissions") {
			t.Errorf("%s: %v", bad, err)
		}
	}
}

func TestSaveKeepsOtherFields(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, FileName)
	if err := os.WriteFile(path, []byte(`{"theme":"dark","defaultModel":"old","compaction":{"enabled":false},
		"permissions":{"allow":["bash(go test)"],"mode":"ask"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveDefaultModel(home, "google", "gemini-3.5-flash"); err != nil {
		t.Fatal(err)
	}
	if err := SavePermissionMode(home, permission.ModeAuto); err != nil {
		t.Fatal(err)
	}
	s, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	c := s.PermissionConfig()
	if s.DefaultProvider != "google" || s.DefaultModel != "gemini-3.5-flash" || c.Mode != permission.ModeAuto ||
		len(c.Allow) != 1 || c.Allow[0] != "bash(go test)" || s.Compaction == nil || *s.Compaction.Enabled {
		t.Errorf("settings after save: %+v, permissions %+v", s, c)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"theme": "dark"`) {
		t.Errorf("unknown field dropped:\n%s", data)
	}
	if err := SavePermissionMode(home, "yolo"); err == nil {
		t.Error("an unknown mode was saved")
	}

	// A new home is created; a broken file is not overwritten.
	fresh := filepath.Join(t.TempDir(), "new")
	if err := SavePermissionMode(fresh, permission.ModeOff); err != nil {
		t.Fatal(err)
	}
	if s, _ := Load(fresh); s.PermissionConfig().Mode != permission.ModeOff {
		t.Error("not saved in a new home")
	}
	if err := os.WriteFile(path, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SavePermissionMode(home, permission.ModeAsk); err == nil {
		t.Error("broken settings file overwritten")
	}
}

// CORE-113: breakpoints are on by default, with the provider's own TTL and the newest message marked;
// the promptCache setting turns them off or changes them.
func TestPromptCacheSettings(t *testing.T) {
	if b := (Settings{}).CacheBreakpoints(); b == nil || b.TTL != "" || !b.Messages {
		t.Errorf("default %+v", b)
	}
	s, err := Load(writeSettings(t, `{"promptCache":{"ttl":"1h","messages":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if b := s.CacheBreakpoints(); b == nil || b.TTL != "1h" || b.Messages {
		t.Errorf("configured %+v", b)
	}
	s, err = Load(writeSettings(t, `{"promptCache":{"enabled":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if b := s.CacheBreakpoints(); b != nil {
		t.Errorf("disabled but got %+v", b)
	}
}

// CORE-115: cache warming is off unless promptCache.warm.maxSpendUsd is above 0; it follows the
// TTL, needs breakpoints, and a negative limit is refused.
func TestCacheWarmerSettings(t *testing.T) {
	if w := (Settings{}).CacheWarmer(); w != nil {
		t.Errorf("default %+v", w)
	}
	for file, want := range map[string]*cache.Warmer{
		`{"promptCache":{"warm":{"maxSpendUsd":0.05}}}`:                 {MaxSpend: 0.05},
		`{"promptCache":{"ttl":"1h","warm":{"maxSpendUsd":0.2}}}`:       {MaxSpend: 0.2, TTL: time.Hour},
		`{"promptCache":{"warm":{"maxSpendUsd":0}}}`:                    nil,
		`{"promptCache":{"enabled":false,"warm":{"maxSpendUsd":0.05}}}`: nil,
	} {
		s, err := Load(writeSettings(t, file))
		if err != nil {
			t.Fatal(err)
		}
		got := s.CacheWarmer()
		if (got == nil) != (want == nil) || got != nil && (got.MaxSpend != want.MaxSpend || got.TTL != want.TTL) {
			t.Errorf("%s: %+v, want %+v", file, got, want)
		}
	}
	if _, err := Load(writeSettings(t, `{"promptCache":{"warm":{"maxSpendUsd":-1}}}`)); err == nil || !strings.Contains(err.Error(), "negative") {
		t.Errorf("negative limit: %v", err)
	}
}

// CORE-110: eviction settings keep the defaults for what the file leaves out.
func TestEvictionSettings(t *testing.T) {
	if got := (Settings{}).EvictionSettings(); got != (compaction.EvictionSettings{}).Resolved() || got.KeepRecentTurns != compaction.DefaultEvictKeepRecentTurns {
		t.Errorf("default %+v", got)
	}
	s, err := Load(writeSettings(t, `{"eviction":{"keepRecentTurns":3,"maxItems":4}}`))
	if err != nil {
		t.Fatal(err)
	}
	got := s.EvictionSettings()
	if got.KeepRecentTurns != 3 || got.MaxItems != 4 || got.EveryTurns != compaction.DefaultEvictEveryTurns ||
		got.MinItemTokens != compaction.DefaultEvictMinItemTokens || got.MinSavedTokens != compaction.DefaultEvictMinSavedTokens {
		t.Errorf("configured %+v", got)
	}
}

func TestSaveRecentModel(t *testing.T) {
	home := writeSettings(t, `{"defaultModel":"x","recentModels":["a/1","b/2"],"someOtherPiSetting":true}`)
	got, err := SaveRecentModel(home, "b/2")
	if err != nil || !reflect.DeepEqual(got, []string{"b/2", "a/1"}) {
		t.Fatalf("move to front: %v %v", got, err)
	}
	for i := range MaxRecentModels + 2 {
		if got, err = SaveRecentModel(home, fmt.Sprintf("p/%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if len(got) != MaxRecentModels || got[0] != fmt.Sprintf("p/%d", MaxRecentModels+1) {
		t.Errorf("capped list %v", got)
	}
	s, err := Load(home)
	if err != nil || !reflect.DeepEqual(s.RecentModels, got) || s.DefaultModel != "x" {
		t.Errorf("reloaded %+v %v", s, err)
	}
	data, _ := os.ReadFile(filepath.Join(home, FileName))
	if !strings.Contains(string(data), "someOtherPiSetting") {
		t.Error("an unknown field was dropped")
	}
}

func TestSet(t *testing.T) {
	home := writeSettings(t, `{"someOtherPiSetting": {"keep": 1}, "compaction": {"enabled": true}}`)
	for _, c := range []struct {
		path  []string
		value json.RawMessage
	}{
		{[]string{"tui", "theme"}, json.RawMessage(`"light"`)},
		{[]string{"compaction", "reserveTokens"}, json.RawMessage(`9000`)},
		{[]string{"maxOutputTokens"}, json.RawMessage(`16384`)},
		{[]string{"defaultThinkingLevel"}, json.RawMessage(`"low"`)},
	} {
		if err := Set(home, c.path, c.value); err != nil {
			t.Fatalf("Set %v: %v", c.path, err)
		}
	}
	s, err := Load(home)
	if err != nil || s.TUISettings().Theme != "light" || *s.Compaction.ReserveTokens != 9000 || !*s.Compaction.Enabled ||
		s.MaxOutputTokens != 16384 || s.DefaultThinkingLevel != contract.ThinkingLow {
		t.Fatalf("loaded %+v %v", s, err)
	}
	if err := Set(home, []string{"maxOutputTokens"}, nil); err != nil {
		t.Fatal(err)
	}
	if s, _ = Load(home); s.MaxOutputTokens != 0 {
		t.Error("nil did not remove the key")
	}
	data, _ := os.ReadFile(filepath.Join(home, FileName))
	if !strings.Contains(string(data), `"keep"`) {
		t.Error("an unknown field was dropped")
	}
	// Refused: a bad thinking level, a path through a non-object, and a file that cannot be parsed.
	if err := Set(home, []string{"defaultThinkingLevel"}, json.RawMessage(`"huge"`)); err == nil {
		t.Error("an unknown thinking level was saved")
	}
	if err := Set(home, []string{"maxOutputTokens", "x"}, json.RawMessage(`1`)); err == nil {
		t.Error("a path through a number")
	}
	if err := Set(home, nil, json.RawMessage(`1`)); err == nil {
		t.Error("an empty path")
	}
	if err := Set(home, []string{"x"}, json.RawMessage(`{nope`)); err == nil {
		t.Error("invalid JSON")
	}
	bad := writeSettings(t, `{not json`)
	if err := Set(bad, []string{"tui", "theme"}, json.RawMessage(`"dark"`)); err == nil {
		t.Error("a broken file was overwritten")
	}
	if data, _ := os.ReadFile(filepath.Join(bad, FileName)); string(data) != `{not json` {
		t.Errorf("broken file changed: %q", data)
	}
}
