package catalog

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

type contractModel = contract.ModelInfo

// devReply is a small models.dev reply: a new Anthropic model, a changed price for one pi knows,
// an image model, and a provider larp does not register.
const devReply = `{
 "anthropic": {"id": "anthropic", "env": ["ANTHROPIC_API_KEY"], "models": {
  "claude-test-9": {"id": "claude-test-9", "name": "Claude Test 9", "family": "claude-test", "reasoning": true,
   "release_date": "2026-11-20", "modalities": {"input": ["text", "image"], "output": ["text"]},
   "limit": {"context": 2000000, "output": 64000}, "cost": {"input": 1, "output": 2, "cache_read": 0.1}},
  "claude-sonnet-5-5": {"id": "claude-sonnet-5-5", "name": "Claude Sonnet 5.5", "reasoning": true,
   "release_date": "2026-09-01", "status": "deprecated", "modalities": {"input": ["text"], "output": ["text"]},
   "limit": {"context": 1000000, "output": 128000}, "cost": {"input": 7, "output": 9}}
 }},
 "openai": {"id": "openai", "models": {
  "gpt-image-9": {"id": "gpt-image-9", "modalities": {"input": ["text"], "output": ["image"]}, "limit": {"context": 1000}}
 }},
 "someone-else": {"id": "someone-else", "models": {"x": {"id": "x", "limit": {"context": 1}}}}
}`

// resetCatalog drops whatever a test installed, back to the embedded catalog.
func resetCatalog(t *testing.T) {
	t.Helper()
	current.Store(nil)
	t.Cleanup(func() { current.Store(nil) })
}

func devServer(t *testing.T, body string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.Header.Get("User-Agent") != "larp" {
			t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
		}
		if r.Header.Get("If-None-Match") == `"v1"` {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", `"v1"`)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestEmbeddedModelsDev(t *testing.T) {
	resetCatalog(t)
	if !strings.Contains(DevSource(), "embedded") {
		t.Errorf("source %q", DevSource())
	}
	// pi's models stay; models.dev adds its own and its release dates.
	if _, ok := Lookup("anthropic", "claude-sonnet-5-5"); !ok {
		t.Error("an Anthropic model is missing")
	}
	meta, ok := MetaOf("anthropic", "claude-sonnet-5-5")
	if !ok || meta.ReleaseDate == "" {
		t.Errorf("no release date from the embedded snapshot: %+v", meta)
	}
	for _, m := range Models("openai") {
		if strings.Contains(m.ID, "image") && m.ContextWindow == 0 {
			t.Errorf("an image model without a context window: %s", m.ID)
		}
	}
}

func TestRefreshUseAndCache(t *testing.T) {
	resetCatalog(t)
	var hits atomic.Int32
	srv := devServer(t, devReply, &hits)
	dir := t.TempDir()
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	opts := Options{CacheDir: dir, Providers: []string{"anthropic", "openai"}, URL: srv.URL, Now: func() time.Time { return now }}

	if !Stale(opts) {
		t.Fatal("no cache, yet not stale")
	}
	changed, err := Refresh(context.Background(), opts)
	if err != nil || !changed || hits.Load() != 1 {
		t.Fatalf("first refresh: changed %v, err %v, hits %d", changed, err, hits.Load())
	}
	m, ok := Lookup("anthropic", "claude-test-9")
	if !ok || m.ContextWindow != 2_000_000 || !m.SupportsImages || !m.SupportsThinking || m.Pricing == nil || m.Pricing.CacheReadPerMTok != 0.1 {
		t.Fatalf("new model: %+v %v", m, ok)
	}
	if m.API != "anthropic-messages" {
		t.Errorf("API for a model pi does not list: %q", m.API)
	}
	if s, _ := Lookup("anthropic", "claude-sonnet-5-5"); s.Pricing == nil || s.Pricing.InputPerMTok != 7 {
		t.Errorf("models.dev does not win for a model both know: %+v", s.Pricing)
	}
	if meta, _ := MetaOf("anthropic", "claude-sonnet-5-5"); meta.Status != "deprecated" {
		t.Errorf("status %+v", meta)
	}
	if _, ok := Lookup("openai", "gpt-image-9"); ok {
		t.Error("an image model was taken")
	}
	if _, ok := Lookup("anthropic", "claude-opus-5-5"); !ok {
		t.Error("a model only the embedded catalog has was dropped")
	}
	if !strings.HasPrefix(DevSource(), "models.dev (fetched") {
		t.Errorf("source %q", DevSource())
	}
	data, err := os.ReadFile(filepath.Join(dir, cacheFile))
	if err != nil || strings.Contains(string(data), "someone-else") {
		t.Errorf("cache not written, or not trimmed: %v", err)
	}

	// Fresh: nothing is fetched.
	if changed, err := Refresh(context.Background(), opts); changed || err != nil || hits.Load() != 1 {
		t.Errorf("fresh cache fetched again: %v %v %d", changed, err, hits.Load())
	}
	// Two hours later, the same day: still fresh.
	now = now.Add(2 * time.Hour)
	if changed, err := Refresh(context.Background(), opts); changed || err != nil || hits.Load() != 1 {
		t.Errorf("a two-hour-old copy was fetched again: %v %v %d", changed, err, hits.Load())
	}
	// Nine hours after it was cached: fetched with the ETag; unchanged renews the cache's age.
	now = now.Add(7 * time.Hour)
	if changed, err := Refresh(context.Background(), opts); changed || err != nil || hits.Load() != 2 || Stale(opts) {
		t.Errorf("304: changed %v, err %v, hits %d, stale %v", changed, err, hits.Load(), Stale(opts))
	}

	// A new process: Use reads the cache without the network.
	current.Store(nil)
	if _, ok := Lookup("anthropic", "claude-test-9"); ok {
		t.Fatal("reset did not reset")
	}
	if err := Use(opts); err != nil {
		t.Fatal(err)
	}
	if _, ok := Lookup("anthropic", "claude-test-9"); !ok || !strings.HasPrefix(DevSource(), "models.dev (cached") {
		t.Errorf("Use did not install the cache: %s", DevSource())
	}
	if hits.Load() != 2 {
		t.Errorf("Use touched the network: %d", hits.Load())
	}
}

func TestRefreshFailuresKeepTheCatalog(t *testing.T) {
	resetCatalog(t)
	before := len(Models("anthropic"))
	var hits atomic.Int32
	for name, srv := range map[string]*httptest.Server{
		"malformed":    devServer(t, `{"anthropic": [`, &hits),
		"no providers": devServer(t, `{"someone-else": {"models": {}}}`, &hits),
		"error": httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "down", http.StatusBadGateway)
		})),
	} {
		dir := t.TempDir()
		changed, err := Refresh(context.Background(), Options{CacheDir: dir, Providers: []string{"anthropic"}, URL: srv.URL})
		if err == nil || changed {
			t.Errorf("%s: changed %v, err %v", name, changed, err)
		}
		if _, err := os.Stat(filepath.Join(dir, cacheFile)); err == nil {
			t.Errorf("%s: a bad reply was cached", name)
		}
		srv.Close()
	}
	// Unreachable.
	if _, err := Refresh(context.Background(), Options{CacheDir: t.TempDir(), URL: "http://127.0.0.1:1"}); err == nil {
		t.Error("unreachable server: no error")
	}
	if len(Models("anthropic")) != before || !strings.Contains(DevSource(), "embedded") {
		t.Error("a failed refresh changed the catalog")
	}
	// A cached copy that is not JSON is ignored by Use, with an error.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, cacheFile), []byte("nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Use(Options{CacheDir: dir}); err == nil || !strings.Contains(DevSource(), "embedded") {
		t.Errorf("bad cache: %v, source %s", err, DevSource())
	}
	// No cache directory: nothing happens.
	if err := Use(Options{}); err != nil {
		t.Error(err)
	}
	if changed, err := Refresh(context.Background(), Options{}); changed || err != nil {
		t.Error("refresh without a cache directory")
	}
}

func TestFetchDisabledAndURL(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "1": true, "yes": true} {
		t.Setenv("LARP_NO_MODELS_FETCH", v)
		if FetchDisabled() != want {
			t.Errorf("LARP_NO_MODELS_FETCH=%q: %v", v, !want)
		}
	}
	t.Setenv("LARP_MODELS_URL", "https://mirror.example/api.json")
	if got := (Options{}).url(); got != "https://mirror.example/api.json" {
		t.Errorf("url %q", got)
	}
	if got := (Options{URL: "x"}).url(); got != "x" {
		t.Errorf("explicit url %q", got)
	}
}

func TestSnapshot(t *testing.T) {
	out, err := Snapshot([]byte(devReply), []string{"anthropic", "groq"})
	if err != nil || !strings.Contains(string(out), "claude-test-9") || strings.Contains(string(out), "gpt-image-9") {
		t.Fatalf("snapshot: %v\n%s", err, out)
	}
	if _, err := Snapshot([]byte(devReply), []string{"nobody"}); err == nil {
		t.Error("a snapshot of no providers")
	}
	if _, err := Snapshot([]byte("{"), nil); err == nil {
		t.Error("malformed input")
	}
}

func TestRefreshEdgeCases(t *testing.T) {
	resetCatalog(t)
	var hits atomic.Int32
	srv := devServer(t, devReply, &hits)

	// The cache directory cannot be created (a file is in the way): no change, an error.
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := Refresh(context.Background(), Options{CacheDir: filepath.Join(blocker, "cache"), URL: srv.URL, Providers: []string{"anthropic"}}); err == nil || changed {
		t.Errorf("unwritable cache: %v %v", changed, err)
	}
	if err := writeAtomic(filepath.Join(blocker, "x"), nil); err == nil {
		t.Error("writeAtomic under a file")
	}

	// A reply over the size limit is refused.
	old := maxBody
	maxBody = 10
	t.Cleanup(func() { maxBody = old })
	if _, err := Refresh(context.Background(), Options{CacheDir: t.TempDir(), URL: srv.URL}); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("oversized reply: %v", err)
	}
	maxBody = old

	// MaxAge: a copy younger than it is fresh, older is stale; no providers keeps them all.
	dir := t.TempDir()
	opts := Options{CacheDir: dir, URL: srv.URL, MaxAge: time.Minute}
	if _, err := Refresh(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	if _, ok := Lookup("openai", "gpt-image-9"); ok {
		t.Error("an image model was taken")
	}
	data, _ := os.ReadFile(filepath.Join(dir, cacheFile))
	if !strings.Contains(string(data), "someone-else") {
		t.Error("no providers named, yet the cache was trimmed")
	}
	if Stale(opts) {
		t.Error("a new copy is stale")
	}
	opts.Now = func() time.Time { return time.Now().Add(2 * time.Minute) }
	if !Stale(opts) {
		t.Error("a two-minute-old copy is fresh with MaxAge 1m")
	}
	if Stale(Options{}) {
		t.Error("no cache directory is never stale")
	}

	// The first use of a day: a copy from 22:00 is stale at 02:00 the next day, four hours later,
	// and fresh at 23:00 the same day.
	cached := time.Date(2026, 11, 24, 22, 0, 0, 0, time.UTC)
	if err := os.Chtimes(filepath.Join(dir, cacheFile), cached, cached); err != nil {
		t.Fatal(err)
	}
	day := Options{CacheDir: dir}
	day.Now = func() time.Time { return cached.Add(time.Hour) }
	if Stale(day) {
		t.Error("stale an hour later, the same day")
	}
	day.Now = func() time.Time { return cached.Add(4 * time.Hour) }
	if !Stale(day) {
		t.Error("a copy from yesterday is fresh")
	}
	if (Options{}).url() != DefaultURL && os.Getenv("LARP_MODELS_URL") == "" {
		t.Error("default URL")
	}
	if d := time.Since((Options{}).now()); d < 0 || d > time.Minute {
		t.Error("default clock")
	}
	// A model without a name or an output limit: its ID, and pi's limit.
	m := devModel{Limit: struct {
		Context int `json:"context,omitempty"`
		Output  int `json:"output,omitempty"`
	}{Context: 10}}.info("anthropic", "x", mustLookup(t, "anthropic", "claude-opus-5-5"), "anthropic-messages")
	if m.DisplayName != "x" || m.MaxOutputTokens == 0 || m.Pricing != nil {
		t.Errorf("fallbacks: %+v", m)
	}
	if _, err := parseDev([]byte(`{}`)); err == nil {
		t.Error("an empty models.dev file")
	}
}

func mustLookup(t *testing.T, provider, id string) contractModel {
	t.Helper()
	got, ok := Lookup(provider, id)
	if !ok {
		t.Fatalf("%s/%s not in the catalog", provider, id)
	}
	return got
}
