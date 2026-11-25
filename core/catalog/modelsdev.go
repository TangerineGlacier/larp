package catalog

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// models.dev (https://models.dev) is an open database of models across providers, the one
// OpenCode reads. larp reads it at run time (D-101): the catalog starts from pi's embedded
// release (models.json) and a models.dev snapshot embedded beside it (modelsdev.json), overlays
// the copy cached under $LARP_HOME/cache, and Refresh fetches a new copy in the background when
// that one is older than an hour. models.dev wins where both know a model; pi's models it lacks
// stay, so a session naming one still resolves.

// DefaultURL is models.dev's API; LARP_MODELS_URL overrides it (a mirror).
const DefaultURL = "https://models.dev/api.json"

// DefaultMaxAge is how old the cached copy may get before Refresh fetches a new one. A copy from
// an earlier day is stale as well, so the first use of a day fetches.
const DefaultMaxAge = 8 * time.Hour

// maxBody caps a models.dev reply (it is about 7 MB in 2026-11); a variable for tests.
var maxBody int64 = 64 << 20

// cacheFile is the cached copy's name under the cache directory; its ETag is kept beside it.
const cacheFile = "models.dev.json"

//go:embed modelsdev.json
var embeddedDev []byte

// Meta is what models.dev says about a model beyond contract.ModelInfo.
type Meta struct {
	// ReleaseDate is "2026-11-09" (or "" when unknown); the picker shows the newest first.
	ReleaseDate string
	// Status is "", "alpha", "beta" or "deprecated"; the picker hides deprecated models.
	Status string
	// Family groups versions of a model ("claude-sonnet").
	Family string
}

// devFile is models.dev's api.json, and the cached and embedded copies (trimmed to the providers
// larp uses, in the same shape).
type devFile map[string]devProvider

type devProvider struct {
	ID     string              `json:"id,omitempty"`
	Name   string              `json:"name,omitempty"`
	Env    []string            `json:"env,omitempty"`
	API    string              `json:"api,omitempty"`
	Models map[string]devModel `json:"models"`
}

type devModel struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Family      string `json:"family,omitempty"`
	Attachment  bool   `json:"attachment,omitempty"`
	Reasoning   bool   `json:"reasoning,omitempty"`
	ToolCall    bool   `json:"tool_call,omitempty"`
	ReleaseDate string `json:"release_date,omitempty"`
	LastUpdated string `json:"last_updated,omitempty"`
	Status      string `json:"status,omitempty"`
	Modalities  struct {
		Input  []string `json:"input,omitempty"`
		Output []string `json:"output,omitempty"`
	} `json:"modalities"`
	Limit struct {
		Context int `json:"context,omitempty"`
		Output  int `json:"output,omitempty"`
	} `json:"limit"`
	Cost *struct {
		Input      float64 `json:"input"`
		Output     float64 `json:"output"`
		CacheRead  float64 `json:"cache_read,omitempty"`
		CacheWrite float64 `json:"cache_write,omitempty"`
	} `json:"cost,omitempty"`
}

// chat reports whether a model can run an agent: text in, text alone out, a known context size.
func (dm devModel) chat() bool {
	in, out := dm.Modalities.Input, dm.Modalities.Output
	if len(in) > 0 && !slices.Contains(in, "text") {
		return false
	}
	if len(out) > 0 && slices.ContainsFunc(out, func(m string) bool { return m != "text" }) {
		return false
	}
	return dm.Limit.Context > 0
}

// parseDev reads a models.dev file. Fields larp does not use are dropped.
func parseDev(data []byte) (devFile, error) {
	var f devFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("catalog: models.dev: %w", err)
	}
	if len(f) == 0 {
		return nil, errors.New("catalog: models.dev: no providers")
	}
	return f, nil
}

// trim keeps only the providers named (all of them when providers is empty).
func (f devFile) trim(providers []string) devFile {
	if len(providers) == 0 {
		return f
	}
	out := devFile{}
	for _, p := range providers {
		if dp, ok := f[p]; ok {
			out[p] = dp
		}
	}
	return out
}

// info converts a models.dev model of provider to the contract's ModelInfo; base is pi's entry
// for the same model, if any, whose API it keeps (models.dev does not say which wire API a
// model uses).
func (dm devModel) info(provider, id string, base contract.ModelInfo, defaultAPI string) contract.ModelInfo {
	m := contract.ModelInfo{
		ID: id, Provider: provider, DisplayName: dm.Name, API: base.API,
		ContextWindow: dm.Limit.Context, MaxOutputTokens: dm.Limit.Output,
		SupportsImages: slices.Contains(dm.Modalities.Input, "image"), SupportsThinking: dm.Reasoning,
	}
	if m.API == "" {
		m.API = defaultAPI
	}
	if m.DisplayName == "" {
		m.DisplayName = id
	}
	if c := dm.Cost; c != nil && (c.Input > 0 || c.Output > 0 || c.CacheRead > 0 || c.CacheWrite > 0) {
		m.Pricing = &contract.ModelPricing{InputPerMTok: c.Input, OutputPerMTok: c.Output, CacheReadPerMTok: c.CacheRead, CacheWritePerMTok: c.CacheWrite}
	}
	if m.MaxOutputTokens == 0 {
		m.MaxOutputTokens = base.MaxOutputTokens
	}
	return m
}

// overlay returns a copy of base with dev's models added or replacing base's. Only chat models
// are taken (see devModel.chat).
func overlay(base *index, dev devFile, source string) *index {
	ix := &index{
		source: base.source, dev: source,
		byKey: make(map[string]contract.ModelInfo, len(base.byKey)), providers: map[string][]contract.ModelInfo{},
		meta: make(map[string]Meta, len(base.meta)),
	}
	for k, m := range base.byKey {
		ix.byKey[k] = m
	}
	for k, m := range base.meta {
		ix.meta[k] = m
	}
	for provider, dp := range dev {
		defaultAPI := mostCommonAPI(base.providers[provider])
		for id, dm := range dp.Models {
			key := provider + "/" + id
			if !dm.chat() {
				continue // image, audio or embedding models; a model without a context size
			}
			ix.byKey[key] = dm.info(provider, id, base.byKey[key], defaultAPI)
			ix.meta[key] = Meta{ReleaseDate: dm.ReleaseDate, Status: dm.Status, Family: dm.Family}
		}
	}
	for _, m := range ix.byKey {
		ix.providers[m.Provider] = append(ix.providers[m.Provider], m)
	}
	for p := range ix.providers {
		slices.SortFunc(ix.providers[p], func(a, b contract.ModelInfo) int { return strings.Compare(a.ID, b.ID) })
	}
	return ix
}

// mostCommonAPI is the API most of a provider's pi models use, for models pi does not list.
func mostCommonAPI(models []contract.ModelInfo) string {
	count := map[string]int{}
	best := ""
	for _, m := range models {
		count[m.API]++
		if best == "" || count[m.API] > count[best] {
			best = m.API
		}
	}
	return best
}

// Options configure Use and Refresh.
type Options struct {
	// CacheDir holds the cached copy ($LARP_HOME/cache); "" disables the cache and fetching.
	CacheDir string
	// Providers are the providers kept from models.dev (larp's registered ones); empty keeps all.
	Providers []string
	// URL is models.dev's API; "" means $LARP_MODELS_URL, else DefaultURL.
	URL string
	// MaxAge is how old the cached copy may be before Refresh fetches; 0 means DefaultMaxAge.
	MaxAge time.Duration
	// Client fetches; nil means a client with a 15 s timeout.
	Client *http.Client
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

func (o Options) url() string {
	switch {
	case o.URL != "":
		return o.URL
	case os.Getenv("LARP_MODELS_URL") != "":
		return os.Getenv("LARP_MODELS_URL")
	}
	return DefaultURL
}

func (o Options) now() time.Time {
	if o.Now != nil {
		return o.Now()
	}
	return time.Now()
}

// FetchDisabled reports whether LARP_NO_MODELS_FETCH asks larp not to fetch models.dev.
func FetchDisabled() bool {
	v := os.Getenv("LARP_NO_MODELS_FETCH")
	return v != "" && v != "0" && v != "false"
}

// Use overlays the cached copy of models.dev, if there is one, on the embedded catalog. It does
// not touch the network. A cached copy that cannot be read is ignored (the embedded one stays).
func Use(o Options) error {
	if o.CacheDir == "" {
		return nil
	}
	data, err := os.ReadFile(filepath.Join(o.CacheDir, cacheFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("catalog: %w", err)
	}
	dev, err := parseDev(data)
	if err != nil {
		return err
	}
	st, _ := os.Stat(filepath.Join(o.CacheDir, cacheFile))
	install(dev.trim(o.Providers), fmt.Sprintf("models.dev (cached %s)", st.ModTime().UTC().Format(time.RFC3339)))
	return nil
}

// Stale reports whether the cached copy is missing, older than MaxAge, or from an earlier day
// than Now's (in Now's time zone): the first use of a day refreshes it.
func Stale(o Options) bool {
	if o.CacheDir == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(o.CacheDir, cacheFile))
	if err != nil {
		return true
	}
	age := o.MaxAge
	if age <= 0 {
		age = DefaultMaxAge
	}
	now := o.now()
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	return now.Sub(st.ModTime()) >= age || st.ModTime().Before(today)
}

// Refresh fetches models.dev when the cached copy is stale, caches the providers larp uses, and
// makes them the catalog from then on. It reports whether the catalog changed. A reply the
// server marks unchanged (ETag) only renews the cached copy's age.
func Refresh(ctx context.Context, o Options) (bool, error) {
	if o.CacheDir == "" || !Stale(o) {
		return false, nil
	}
	client := o.Client
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.url(), nil)
	if err != nil {
		return false, fmt.Errorf("catalog: %w", err)
	}
	req.Header.Set("User-Agent", "larp")
	path, etagPath := filepath.Join(o.CacheDir, cacheFile), filepath.Join(o.CacheDir, cacheFile+".etag")
	if etag, err := os.ReadFile(etagPath); err == nil && len(etag) > 0 {
		if _, err := os.Stat(path); err == nil {
			req.Header.Set("If-None-Match", string(bytes.TrimSpace(etag)))
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return false, fmt.Errorf("catalog: fetch models.dev: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotModified:
		now := o.now()
		return false, os.Chtimes(path, now, now)
	case http.StatusOK:
	default:
		return false, fmt.Errorf("catalog: fetch models.dev: %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return false, fmt.Errorf("catalog: fetch models.dev: %w", err)
	}
	if int64(len(body)) > maxBody {
		return false, errors.New("catalog: fetch models.dev: reply too large")
	}
	dev, err := parseDev(body)
	if err != nil {
		return false, err
	}
	dev = dev.trim(o.Providers)
	if len(dev) == 0 {
		return false, errors.New("catalog: models.dev lists none of larp's providers")
	}
	data, err := json.Marshal(dev)
	if err != nil {
		return false, fmt.Errorf("catalog: %w", err)
	}
	if err := writeAtomic(path, data); err != nil {
		return false, err
	}
	now := o.now()
	_ = os.Chtimes(path, now, now)
	if etag := resp.Header.Get("ETag"); etag != "" {
		_ = writeAtomic(etagPath, []byte(etag))
	}
	install(dev, "models.dev (fetched "+now.UTC().Format(time.RFC3339)+")")
	return true, nil
}

// writeAtomic writes data to path through a temporary file in the same directory.
func writeAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("catalog: %w", err)
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".models-*")
	if err != nil {
		return fmt.Errorf("catalog: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(f.Name())
		return fmt.Errorf("catalog: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("catalog: %w", err)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		_ = os.Remove(f.Name())
		return fmt.Errorf("catalog: %w", err)
	}
	return nil
}

// Snapshot trims a models.dev reply to providers, in the form embedded as modelsdev.json and
// cached under $LARP_HOME/cache (fields larp does not read are dropped; keys are sorted, so a
// regenerated snapshot diffs cleanly).
func Snapshot(data []byte, providers []string) ([]byte, error) {
	dev, err := parseDev(data)
	if err != nil {
		return nil, err
	}
	dev = dev.trim(providers)
	if len(dev) == 0 {
		return nil, errors.New("catalog: models.dev lists none of the providers")
	}
	out, err := json.MarshalIndent(dev, "", " ")
	if err != nil {
		return nil, fmt.Errorf("catalog: %w", err)
	}
	return append(out, '\n'), nil
}
