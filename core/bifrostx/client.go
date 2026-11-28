package bifrostx

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	bifrost "github.com/maximhq/bifrost/core"
	"github.com/maximhq/bifrost/core/schemas"

	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
)

// provider describes one provider larp registers: its Bifrost name and the environment variable
// that holds its API key, "" for a local server that takes none.
type provider struct {
	bifrost schemas.ModelProvider
	env     string
	// custom marks a provider added from settings.json (RegisterCustom, TUI-014): an
	// OpenAI-compatible server at baseURL.
	custom  bool
	baseURL string
}

// provMu guards providers: RegisterCustom adds to it at startup.
var provMu sync.RWMutex

// lookup returns the provider registered as name.
func lookup(name string) (provider, bool) {
	provMu.RLock()
	defer provMu.RUnlock()
	p, ok := providers[name]
	return p, ok
}

// providers are the registered provider names (pi's names) and how Bifrost reaches them.
var providers = map[string]provider{
	"anthropic":  {bifrost: schemas.Anthropic, env: "ANTHROPIC_API_KEY"},
	"openai":     {bifrost: schemas.OpenAI, env: "OPENAI_API_KEY"},
	"google":     {bifrost: schemas.Gemini, env: "GEMINI_API_KEY"},
	"openrouter": {bifrost: schemas.OpenRouter, env: "OPENROUTER_API_KEY"},
	"groq":       {bifrost: schemas.Groq, env: "GROQ_API_KEY"},
	"mistral":    {bifrost: schemas.Mistral, env: "MISTRAL_API_KEY"},
	"xai":        {bifrost: schemas.XAI, env: "XAI_API_KEY"},
	"deepseek":   {bifrost: schemas.DeepSeek, env: "DEEPSEEK_API_KEY"},
	"cerebras":   {bifrost: schemas.Cerebras, env: "CEREBRAS_API_KEY"},
	"ollama":     {bifrost: schemas.Ollama, env: ""},
}

// defaultOllamaHost is where Ollama listens unless OLLAMA_HOST says otherwise.
const defaultOllamaHost = "http://localhost:11434"

// Providers returns the provider names this package registers, sorted.
func Providers() []string {
	provMu.RLock()
	defer provMu.RUnlock()
	names := make([]string, 0, len(providers))
	for n := range providers {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// EnvVar returns the environment variable that holds the API key of a registered provider, or ""
// for a keyless provider or an unknown name.
func EnvVar(name string) string { p, _ := lookup(name); return p.env }

// Keyless reports whether a registered provider is a local server that needs no API key.
func Keyless(name string) bool {
	p, ok := lookup(name)
	return ok && p.env == ""
}

// Config configures a Client. The zero value reads keys from the environment and logs nothing.
type Config struct {
	// Keys are API keys by provider name; a provider without one here uses its environment
	// variable (see EnvVar), read at request time.
	Keys map[string]string
	// BaseURLs override a provider's endpoint, by provider name (proxies, tests).
	BaseURLs map[string]string
	// Logger receives Bifrost's log output; nil discards it. Bifrost would otherwise write to
	// stdout, which the RPC protocol owns.
	Logger *slog.Logger
	// MaxRetries is how often a request that failed before producing anything (rate limit,
	// overload, server or network error) is retried, each retry reported as a StreamRetry event.
	// 0 means none. Bifrost's own retries are off, so every retry is visible (D-007).
	MaxRetries int
	// RetryBaseDelay is the first retry's delay; each later one doubles it, up to 16 times it, with
	// up to 25% jitter (pi's policy). Zero means 500 ms.
	RetryBaseDelay time.Duration
	// Models describes a model for Provider.Info, by provider name and model ID. It returns false
	// for a model it does not know; the model then gets a minimal description.
	Models func(provider, id string) (contract.ModelInfo, bool)
	// Getenv reads environment variables; nil means os.Getenv.
	Getenv func(string) string
}

// Client opens providers through one Bifrost instance, started on first use.
type Client struct {
	cfg    Config
	mu     sync.Mutex
	bf     *bifrost.Bifrost
	closed bool
}

// New returns a Client for cfg. Nothing starts until the first request.
func New(cfg Config) *Client {
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Client{cfg: cfg}
}

// Config returns the configuration the client was made with, defaults filled in, so a caller can
// make a client that differs in one field (app.UseCredentials adds the credential store).
func (c *Client) Config() Config { return c.cfg }

// Close stops Bifrost if it was started. Providers opened from the client must not be used after.
func (c *Client) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.bf != nil {
		c.bf.Shutdown()
		c.bf = nil
	}
}

// start returns the running Bifrost, starting it on first use. A failed start is retried on the
// next request.
func (c *Client) start() (*bifrost.Bifrost, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, fmt.Errorf("bifrostx: client closed")
	}
	if c.bf == nil {
		bf, err := bifrost.Init(context.Background(), schemas.BifrostConfig{Account: account{c}, Logger: &logger{c.cfg.Logger}})
		if err != nil {
			return nil, fmt.Errorf("bifrostx: start Bifrost: %w", err)
		}
		c.bf = bf
	}
	return c.bf, nil
}

// Open returns a provider for model on the provider registered as name.
func (c *Client) Open(name, model string) (contract.Provider, error) {
	p, ok := lookup(name)
	if !ok {
		return nil, fmt.Errorf("bifrostx: unknown provider %q (known: %v)", name, Providers())
	}
	if model == "" {
		return nil, fmt.Errorf("bifrostx: no model given for %s", name)
	}
	info := contract.ModelInfo{ID: model, Provider: name, API: "bifrost-chat", DisplayName: model}
	if c.cfg.Models != nil {
		if mi, known := c.cfg.Models(name, model); known {
			info = mi
			info.ID, info.Provider = model, name
		}
	}
	cp := &chatProvider{client: c, provider: p.bifrost, info: info}
	cp.autoRetry.Store(true)
	return cp, nil
}

func (c *Client) key(name string) string {
	if k := c.cfg.Keys[name]; k != "" {
		return k
	}
	if Keyless(name) {
		return ""
	}
	return c.cfg.Getenv(EnvVar(name))
}

// baseURL is a provider's endpoint: the configured override, else OLLAMA_HOST (as Ollama reads
// it, scheme optional) for Ollama, else "" for Bifrost's default.
func (c *Client) baseURL(name string) string {
	if u := c.cfg.BaseURLs[name]; u != "" {
		return u
	}
	if p, _ := lookup(name); p.custom {
		return p.baseURL
	}
	if name != "ollama" {
		return ""
	}
	host := strings.TrimSpace(c.cfg.Getenv("OLLAMA_HOST"))
	switch {
	case host == "":
		return defaultOllamaHost
	case strings.Contains(host, "://"):
		return host
	default:
		return "http://" + host
	}
}

// account is Bifrost's view of the client's providers and keys.
type account struct{ c *Client }

// GetConfiguredProviders lists every provider this package registers.
func (a account) GetConfiguredProviders() ([]schemas.ModelProvider, error) {
	names := Providers()
	out := make([]schemas.ModelProvider, 0, len(names))
	for _, n := range names {
		p, _ := lookup(n)
		out = append(out, p.bifrost)
	}
	return out, nil
}

// GetKeysForProvider returns the provider's API key, read when a request is made.
func (a account) GetKeysForProvider(_ context.Context, bp schemas.ModelProvider) ([]schemas.Key, error) {
	name := nameOf(bp)
	key := a.c.key(name)
	if key == "" && Keyless(name) {
		// Bifrost requires an Ollama key to name its server.
		return []schemas.Key{{
			ID: name, Models: schemas.WhiteList{"*"}, Weight: 1,
			OllamaKeyConfig: &schemas.OllamaKeyConfig{URL: *schemas.NewSecretVar(a.c.baseURL(name))},
		}}, nil
	}
	if key == "" {
		return nil, fmt.Errorf("no API key for %s: set %s", name, EnvVar(name))
	}
	return []schemas.Key{{ID: name, Value: *schemas.NewSecretVar(key), Models: schemas.WhiteList{"*"}, Weight: 1}}, nil
}

// GetConfigForProvider returns the endpoint, timeout, retries and concurrency for a provider.
func (a account) GetConfigForProvider(bp schemas.ModelProvider) (*schemas.ProviderConfig, error) {
	name := nameOf(bp)
	p, _ := lookup(name)
	cfg := &schemas.ProviderConfig{
		NetworkConfig: schemas.NetworkConfig{
			BaseURL: a.c.baseURL(name),
			// A local server may sit on the LAN, and so may a custom one (LM Studio, vLLM, a gateway).
			AllowPrivateNetwork:            Keyless(name) || p.custom,
			DefaultRequestTimeoutInSeconds: 600,
			MaxRetries:                     0, // bifrostx retries itself, so each retry is reported
		},
		ConcurrencyAndBufferSize: schemas.ConcurrencyAndBufferSize{Concurrency: 16, BufferSize: 64},
	}
	if p.custom {
		cfg.CustomProviderConfig = &schemas.CustomProviderConfig{BaseProviderType: schemas.OpenAI, IsKeyLess: p.env == ""}
	}
	return cfg, nil
}

func nameOf(bp schemas.ModelProvider) string {
	provMu.RLock()
	defer provMu.RUnlock()
	for n, p := range providers {
		if p.bifrost == bp {
			return n
		}
	}
	return string(bp)
}

// chatProvider is one model behind Bifrost's chat streaming API. It implements
// contract.RetryController.
type chatProvider struct {
	client    *Client
	provider  schemas.ModelProvider
	info      contract.ModelInfo
	autoRetry atomic.Bool

	mu      sync.Mutex
	waiting map[chan struct{}]bool // retry backoffs in progress, which AbortRetry ends
}

// SetAutoRetry implements contract.RetryController: false makes failed requests fail at once.
func (p *chatProvider) SetAutoRetry(enabled bool) { p.autoRetry.Store(enabled) }

// AbortRetry implements contract.RetryController: a request waiting to be retried fails now with
// the error it would have retried.
func (p *chatProvider) AbortRetry() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for ch := range p.waiting {
		close(ch)
	}
	p.waiting = nil
}

// retryWait registers a retry about to be waited for, so that AbortRetry ends it. It must be
// called before the StreamRetry event is sent: a caller that answers the event with AbortRetry
// at once must find the wait registered. release unregisters it.
func (p *chatProvider) retryWait() (abort chan struct{}, release func()) {
	abort = make(chan struct{})
	p.mu.Lock()
	if p.waiting == nil {
		p.waiting = map[chan struct{}]bool{}
	}
	p.waiting[abort] = true
	p.mu.Unlock()
	return abort, func() {
		p.mu.Lock()
		delete(p.waiting, abort)
		p.mu.Unlock()
	}
}

// backoff waits d, or until ctx ends or abort is closed (AbortRetry); it reports whether to retry.
func backoff(ctx context.Context, d time.Duration, abort <-chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-ctx.Done():
	case <-abort:
	}
	return false
}

// retryDelay is the delay before retry number n (0-based).
func (c *Client) retryDelay(n int) time.Duration {
	base := c.cfg.RetryBaseDelay
	if base <= 0 {
		base = 500 * time.Millisecond
	}
	d := base << min(n, 4)
	return d - time.Duration(rand.Float64()*0.25*float64(d)) //nolint:gosec // jitter, not security
}

// Info implements contract.Provider.
func (p *chatProvider) Info() contract.ModelInfo { return p.info }

// Stream implements contract.Provider: one streamed chat request through Bifrost.
func (p *chatProvider) Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	out := make(chan contract.ProviderEvent, 16)
	go func() {
		defer close(out)
		fail := func(pe contract.ProviderError) {
			select {
			case out <- &contract.StreamError{Error: pe}:
			case <-ctx.Done():
			}
		}
		bf, err := p.client.start()
		if err != nil {
			fail(contract.ProviderError{Message: err.Error(), Code: contract.ErrUnknown})
			return
		}
		breq, err := buildRequest(p.provider, p.info, req)
		if err != nil {
			fail(contract.ProviderError{Message: "cannot build the request: " + err.Error(), Code: contract.ErrInvalidRequest})
			return
		}
		select {
		case out <- &contract.StreamStart{Model: p.info.ID}:
		case <-ctx.Done():
			return
		}
		for attempt := 0; ; attempt++ {
			// A BifrostContext watches its parent in a goroutine until it is cancelled; cancel it
			// when the attempt is over, or every request whose context outlives it would leak that
			// goroutine.
			bctx := schemas.NewBifrostContext(ctx, schemas.NoDeadline)
			ch, berr := bf.ChatCompletionStreamRequest(bctx, breq)
			var first *schemas.BifrostStreamChunk
			closed, ok := false, true
			if berr == nil {
				first, closed, berr, ok = firstChunk(ctx, ch)
			}
			if berr == nil {
				if ok {
					pump(ctx, first, closed, ch, out)
				}
				bctx.Cancel()
				return
			}
			bctx.Cancel()
			if ctx.Err() != nil {
				return
			}
			pe := providerError(berr)
			if !pe.Retryable || attempt >= p.client.cfg.MaxRetries || !p.autoRetry.Load() {
				fail(pe)
				return
			}
			delay := p.client.retryDelay(attempt)
			abort, release := p.retryWait()
			select {
			case out <- &contract.StreamRetry{Attempt: attempt + 1, DelayMs: delay.Milliseconds(), Error: pe}:
			case <-ctx.Done():
				release()
				return
			}
			retry := backoff(ctx, delay, abort)
			release()
			if !retry {
				if ctx.Err() == nil {
					fail(pe) // AbortRetry: give up with the error that would have been retried
				}
				return
			}
		}
	}()
	return out
}

// logger forwards Bifrost's printf-style log calls to slog.
type logger struct{ l *slog.Logger }

// Debug implements schemas.Logger.
func (l *logger) Debug(msg string, args ...any) {
	l.l.Debug(fmt.Sprintf(msg, args...), "source", "bifrost")
}

// Info implements schemas.Logger.
func (l *logger) Info(msg string, args ...any) {
	l.l.Info(fmt.Sprintf(msg, args...), "source", "bifrost")
}

// Warn implements schemas.Logger.
func (l *logger) Warn(msg string, args ...any) {
	l.l.Warn(fmt.Sprintf(msg, args...), "source", "bifrost")
}

// Error implements schemas.Logger.
func (l *logger) Error(msg string, args ...any) {
	l.l.Error(fmt.Sprintf(msg, args...), "source", "bifrost")
}

// Fatal logs at error level; a library must not exit the process.
func (l *logger) Fatal(msg string, args ...any) { l.Error(msg, args...) }

// SetLevel implements schemas.Logger; the slog handler decides levels.
func (*logger) SetLevel(schemas.LogLevel) {}

// SetOutputType implements schemas.Logger; the slog handler decides the format.
func (*logger) SetOutputType(schemas.LoggerOutputType) {}

// LogHTTPRequest implements schemas.Logger; HTTP request logs are dropped.
func (*logger) LogHTTPRequest(schemas.LogLevel, string) schemas.LogEventBuilder {
	return schemas.NoopLogEvent
}

// defaultClient is the client behind the registered provider names.
var defaultClient atomic.Pointer[Client]

// SetDefault makes c the client that contract.OpenProvider uses for this package's provider names,
// for example to give it a logger or the model catalog. Providers opened before keep their client.
func SetDefault(c *Client) {
	if c != nil {
		defaultClient.Store(c)
	}
}

// Default returns the client behind the registered provider names. Until SetDefault is called it
// reads keys from the environment, describes models from pi's catalog, logs nothing and retries
// twice.
func Default() *Client { return defaultClient.Load() }

func init() {
	defaultClient.Store(New(Config{MaxRetries: 2, Models: catalog.Lookup}))
	for _, name := range Providers() {
		contract.RegisterProvider(name, func(model string) (contract.Provider, error) {
			return Default().Open(name, model)
		})
	}
}
