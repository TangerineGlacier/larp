package app

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/settings"
)

// Local model servers: llama.cpp's llama-server and LM Studio are providers of their own, with no
// key and their usual address, and every local server (these, Ollama, and settings.json's keyless
// providers that list no models) is asked at start which models it serves, and how large their
// context is when it says, so they show in /model without configuration and compact at their
// real window.

// localPreset is a local server larp knows by name.
type localPreset struct {
	name, hostEnv string
	// defaults are the addresses tried, in order, when hostEnv is not set.
	defaults []string
}

// localPresets are the OpenAI-compatible local servers that need no settings. settings.json's
// providers of the same name win (another address, a listed model set).
var localPresets = []localPreset{
	// llama.cpp: the "llama serve" app listens on 9931, the older llama-server on 8080.
	{name: "llamacpp", hostEnv: "LLAMACPP_HOST", defaults: []string{"http://localhost:9931", "http://localhost:8080"}},
	{name: "lmstudio", hostEnv: "LMSTUDIO_HOST", defaults: []string{"http://localhost:1234"}},
}

// candidates are the addresses to try for p.
func (p localPreset) candidates() []string {
	if v := os.Getenv(p.hostEnv); strings.TrimSpace(v) != "" {
		return []string{hostURL(v, "")}
	}
	return p.defaults
}

// discoverTimeout bounds how long start-up waits for local servers; one that is not running
// refuses the connection at once. A variable for tests.
var discoverTimeout = 1500 * time.Millisecond

// localMaxTokens is the output cap given to a discovered model, at most a quarter of its window.
const localMaxTokens = 8_192

// discoveryDisabled reports whether LARP_NO_LOCAL_DISCOVERY asks larp not to probe local servers.
func discoveryDisabled() bool {
	v := os.Getenv("LARP_NO_LOCAL_DISCOVERY")
	return v != "" && v != "0" && v != "false"
}

// hostURL reads a host variable as a URL: "host:port" gains http://.
func hostURL(v, def string) string {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return def
	case strings.Contains(v, "://"):
		return v
	}
	return "http://" + v
}

// UseLocalProviders registers the local presets settings.json does not define, each at the first
// of its addresses that answers, then asks each local server for its models. Failures are logged
// at debug level: a server that is not running has no models, and its provider still opens a
// model named by hand (--model llamacpp/<id>).
func UseLocalProviders(ctx context.Context, st settings.Settings, logger *slog.Logger) {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	var presets []localPreset
	for _, p := range localPresets {
		if _, ok := st.Providers[p.name]; !ok {
			presets = append(presets, p)
		}
	}
	found := make([]string, len(presets)) // the address that answered, by preset
	if !discoveryDisabled() {
		ctx, cancel := context.WithTimeout(ctx, discoverTimeout)
		defer cancel()
		var wg sync.WaitGroup
		for i, p := range presets {
			wg.Go(func() {
				for _, base := range p.candidates() {
					models, err := discover(ctx, p.name, base)
					if err != nil {
						logger.Debug("local server: no models", "provider", p.name, "url", base, "err", err)
						continue
					}
					logger.Debug("local server: models found", "provider", p.name, "url", base, "models", len(models))
					found[i] = base
					catalog.SetModels(p.name, models)
					return
				}
			})
		}
		// Ollama, and settings.json's keyless servers that list no models.
		others := []string{"ollama"}
		for _, name := range slices.Sorted(maps.Keys(st.Providers)) {
			if p := st.Providers[name]; p.Keyless && len(p.Models) == 0 && name != "ollama" {
				others = append(others, name)
			}
		}
		for _, name := range others {
			wg.Go(func() {
				models, err := discover(ctx, name, bifrostx.BaseURL(name))
				if err != nil {
					logger.Debug("local server: no models", "provider", name, "err", err)
					return
				}
				logger.Debug("local server: models found", "provider", name, "models", len(models))
				catalog.SetModels(name, models)
			})
		}
		wg.Wait()
	}
	for i, p := range presets {
		base := cmp.Or(found[i], p.candidates()[0])
		if err := bifrostx.RegisterCustom(p.name, bifrostx.Custom{BaseURL: base, Keyless: true}); err != nil {
			logger.Debug("local provider not registered", "provider", p.name, "err", err)
		}
	}
}

// discover asks the server at base which models it serves.
func discover(ctx context.Context, provider, base string) ([]contract.ModelInfo, error) {
	base = strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")
	if base == "" {
		return nil, fmt.Errorf("no address for %s", provider)
	}
	if provider == "ollama" {
		return ollamaModels(ctx, base)
	}
	models, err := openAIModels(ctx, provider, base)
	if err != nil {
		return nil, err
	}
	// Context sizes: LM Studio lists them per model; llama-server reports what one conversation
	// gets (a slot's window, which parallel slots may split), not the model's training length.
	windows := lmStudioWindows(ctx, base)
	slot := llamaServerWindow(ctx, base)
	for i := range models {
		w := windows[models[i].ID]
		if slot > 0 {
			w = slot
		}
		if w > 0 {
			models[i].ContextWindow, models[i].MaxOutputTokens = w, localOutput(w)
		}
	}
	return models, nil
}

// localOutput is the output cap for a local model with window w: at most a quarter of it.
func localOutput(w int) int { return min(localMaxTokens, max(w/4, 256)) }

// probeClient makes discovery's one-off requests; it keeps no idle connections behind.
var probeClient = &http.Client{Transport: &http.Transport{DisableKeepAlives: true, Proxy: nil}}

// getJSON decodes a GET of url into out.
func getJSON(ctx context.Context, url string, out any) error {
	return getJSONWith(ctx, probeClient, url, "", out)
}

// getJSONWith is getJSON with client, sending key as a bearer token when it is not "".
func getJSONWith(ctx context.Context, client *http.Client, url, key string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, res.Status)
	}
	return json.NewDecoder(http.MaxBytesReader(nil, res.Body, 4<<20)).Decode(out)
}

// openAIModels lists an OpenAI-compatible server's models (GET /v1/models). Embedding models
// are left out where the server says which they are.
func openAIModels(ctx context.Context, provider, base string) ([]contract.ModelInfo, error) {
	return openAIModelsWith(ctx, probeClient, provider, base, "")
}

// openAIModelsWith is openAIModels with client and an API key.
func openAIModelsWith(ctx context.Context, client *http.Client, provider, base, key string) ([]contract.ModelInfo, error) {
	var body struct {
		Data []struct {
			ID   string `json:"id"`
			Type string `json:"type"` // LM Studio's /api/v0 shape; absent in /v1
			Meta *struct {
				NCtx int `json:"n_ctx"` // the window it runs at, not n_ctx_train
			} `json:"meta"` // llama-server
		} `json:"data"`
	}
	if err := getJSONWith(ctx, client, base+"/v1/models", key, &body); err != nil {
		return nil, err
	}
	var out []contract.ModelInfo
	for _, d := range body.Data {
		if d.ID == "" || d.Type == "embeddings" || strings.Contains(strings.ToLower(d.ID), "embed") {
			continue
		}
		info := contract.ModelInfo{
			ID: d.ID, Provider: provider, DisplayName: d.ID, API: "openai-completions",
			ContextWindow: customContextWindow, MaxOutputTokens: customMaxTokens,
		}
		if d.Meta != nil && d.Meta.NCtx > 0 {
			info.ContextWindow, info.MaxOutputTokens = d.Meta.NCtx, localOutput(d.Meta.NCtx)
		}
		out = append(out, info)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s serves no chat models", base)
	}
	return out, nil
}

// lmStudioWindows are LM Studio's context lengths by model: the loaded one, else the most the
// model takes. Other servers answer 404, which gives none.
func lmStudioWindows(ctx context.Context, base string) map[string]int {
	var body struct {
		Data []struct {
			ID     string `json:"id"`
			Loaded int    `json:"loaded_context_length"`
			Max    int    `json:"max_context_length"`
		} `json:"data"`
	}
	out := map[string]int{}
	if getJSON(ctx, base+"/api/v0/models", &body) != nil {
		return out
	}
	for _, d := range body.Data {
		if n := cmp.Or(d.Loaded, d.Max); n > 0 {
			out[d.ID] = n
		}
	}
	return out
}

// llamaServerWindow is the window one conversation gets on llama-server: the smallest slot's
// (GET /slots), else the server's (GET /props), or 0 for another server.
func llamaServerWindow(ctx context.Context, base string) int {
	var slots []struct {
		NCtx int `json:"n_ctx"`
	}
	if getJSON(ctx, base+"/slots", &slots) == nil {
		w := 0
		for _, s := range slots {
			if s.NCtx > 0 && (w == 0 || s.NCtx < w) {
				w = s.NCtx
			}
		}
		if w > 0 {
			return w
		}
	}
	var body struct {
		Settings struct {
			NCtx int `json:"n_ctx"`
		} `json:"default_generation_settings"`
		NCtx int `json:"n_ctx"`
	}
	if getJSON(ctx, base+"/props", &body) != nil {
		return 0
	}
	return cmp.Or(body.Settings.NCtx, body.NCtx)
}

// ollamaModels lists the models pulled into Ollama (GET /api/tags). Their window stays unknown:
// Ollama runs a model at its own num_ctx, so compaction uses the default window.
func ollamaModels(ctx context.Context, base string) ([]contract.ModelInfo, error) {
	var body struct {
		Models []struct {
			Name    string `json:"name"`
			Details struct {
				Family string `json:"family"`
			} `json:"details"`
		} `json:"models"`
	}
	if err := getJSON(ctx, base+"/api/tags", &body); err != nil {
		return nil, err
	}
	var out []contract.ModelInfo
	for _, m := range body.Models {
		if m.Name == "" || strings.Contains(strings.ToLower(m.Name+m.Details.Family), "embed") {
			continue
		}
		out = append(out, contract.ModelInfo{ID: m.Name, Provider: "ollama", DisplayName: m.Name, API: "bifrost-chat"})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("ollama has no chat models pulled")
	}
	return out, nil
}
