package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/settings"
)

// fakeServer answers GETs of the paths in routes with their JSON; others are 404.
func fakeServer(t *testing.T, routes map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// llamaServe answers as llama.cpp's "llama serve" (1.1.0) does: the window is in /v1/models'
// meta, /slots and /props.
func llamaServe(t *testing.T, slotCtx int) *httptest.Server {
	return fakeServer(t, map[string]string{
		"/v1/models": `{"object":"list","data":[{"id":"ggml-org/Qwen3.5-0.8B-GGUF","object":"model","owned_by":"llamacpp",
			"meta":{"n_ctx":118528,"n_ctx_train":262144}}]}`,
		"/slots": `[{"id":0,"n_ctx":` + strconv.Itoa(slotCtx) + `},{"id":1,"n_ctx":118528}]`,
		"/props": `{"default_generation_settings":{"n_ctx":118528},"total_slots":2}`,
	})
}

// TestLocalProvidersDiscovered: llama.cpp, LM Studio and Ollama need no settings; their models are
// listed with the window one conversation gets, embedding models left out; a keyless provider in
// settings.json may list no models and is asked too.
func TestLocalProvidersDiscovered(t *testing.T) {
	t.Setenv("LARP_NO_LOCAL_DISCOVERY", "")
	llama := llamaServe(t, 30000) // parallel slots split the window: the smallest slot's counts
	lm := fakeServer(t, map[string]string{
		"/v1/models":     `{"data":[{"id":"qwen3-8b"},{"id":"text-embedding-nomic"}]}`,
		"/api/v0/models": `{"data":[{"id":"qwen3-8b","type":"llm","max_context_length":32768,"loaded_context_length":16384}]}`,
	})
	ollama := fakeServer(t, map[string]string{
		"/api/tags": `{"models":[{"name":"llama3.2:latest","details":{"family":"llama"}},{"name":"nomic-embed-text:latest","details":{"family":"nomic-bert"}}]}`,
	})
	vllm := fakeServer(t, map[string]string{"/v1/models": `{"data":[{"id":"meta-llama/Llama-3.1-8B-Instruct"}]}`})
	t.Setenv("LLAMACPP_HOST", strings.TrimPrefix(llama.URL, "http://")) // host:port, as people write it
	t.Setenv("LMSTUDIO_HOST", lm.URL)
	t.Setenv("OLLAMA_HOST", ollama.URL)
	st := settings.Settings{Providers: map[string]settings.CustomProvider{"myvllm": {BaseURL: vllm.URL + "/v1", Keyless: true}}}
	if err := UseCustomProviders(st); err != nil {
		t.Fatal(err)
	}
	UseLocalProviders(context.Background(), st, nil)

	if m, ok := catalog.Lookup("llamacpp", "ggml-org/Qwen3.5-0.8B-GGUF"); !ok || m.ContextWindow != 30000 || m.MaxOutputTokens != 7500 {
		t.Errorf("llamacpp: %+v %v", m, ok)
	}
	if m, ok := catalog.Lookup("lmstudio", "qwen3-8b"); !ok || m.ContextWindow != 16384 {
		t.Errorf("lmstudio: %+v %v (the loaded window)", m, ok)
	}
	if _, ok := catalog.Lookup("lmstudio", "text-embedding-nomic"); ok {
		t.Error("an embedding model was listed")
	}
	if ms := catalog.Models("ollama"); len(ms) != 1 || ms[0].ID != "llama3.2:latest" || ms[0].ContextWindow != 0 {
		t.Errorf("ollama: %+v", ms)
	}
	if m, ok := catalog.Lookup("myvllm", "meta-llama/Llama-3.1-8B-Instruct"); !ok || m.ContextWindow != customContextWindow {
		t.Errorf("keyless custom provider without models: %+v %v", m, ok)
	}
	for _, p := range []string{"llamacpp", "lmstudio"} {
		if !bifrostx.Keyless(p) || Source(nil, p) != KeyLocal {
			t.Errorf("%s needs a key", p)
		}
	}
	if got := bifrostx.BaseURL("llamacpp"); got != llama.URL {
		t.Errorf("llamacpp at %q, want %q", got, llama.URL)
	}
}

// TestLlamaCppTriesItsAddresses: without LLAMACPP_HOST, llama.cpp is looked for where "llama
// serve" listens, then where llama-server does; one that answers is used, else the first.
func TestLlamaCppTriesItsAddresses(t *testing.T) {
	t.Setenv("LARP_NO_LOCAL_DISCOVERY", "")
	t.Setenv("LLAMACPP_HOST", "")
	t.Setenv("LMSTUDIO_HOST", "http://127.0.0.1:1") // nothing listens: refused at once
	t.Setenv("OLLAMA_HOST", "http://127.0.0.1:1")
	srv := llamaServe(t, 118528)
	saved := localPresets
	t.Cleanup(func() { localPresets = saved })
	localPresets = []localPreset{{name: "llamacpp", hostEnv: "LLAMACPP_HOST", defaults: []string{"http://127.0.0.1:1", srv.URL}}}
	UseLocalProviders(context.Background(), settings.Settings{}, nil)
	if got := bifrostx.BaseURL("llamacpp"); got != srv.URL {
		t.Errorf("registered at %q, want the address that answered (%s)", got, srv.URL)
	}
	if m, ok := catalog.Lookup("llamacpp", "ggml-org/Qwen3.5-0.8B-GGUF"); !ok || m.ContextWindow != 118528 {
		t.Errorf("%+v %v", m, ok)
	}

	// Nothing answers: the first address, so a model named by hand still opens there later.
	localPresets = []localPreset{{name: "llamacpp", hostEnv: "LLAMACPP_HOST", defaults: []string{"http://127.0.0.1:2", "http://127.0.0.1:1"}}}
	UseLocalProviders(context.Background(), settings.Settings{}, nil)
	if got := bifrostx.BaseURL("llamacpp"); got != "http://127.0.0.1:2" {
		t.Errorf("nothing answered: registered at %q", got)
	}

	// settings.json's provider of the same name wins.
	localPresets = saved
	st := settings.Settings{Providers: map[string]settings.CustomProvider{"llamacpp": {BaseURL: srv.URL, Keyless: true, Models: []settings.CustomModel{{ID: "mine"}}}}}
	if err := UseCustomProviders(st); err != nil {
		t.Fatal(err)
	}
	UseLocalProviders(context.Background(), st, nil)
	if _, ok := catalog.Lookup("llamacpp", "mine"); !ok {
		t.Error("settings.json's models were replaced")
	}
}
