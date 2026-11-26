package bifrostx

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/maximhq/bifrost/core/schemas"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Custom describes an OpenAI-compatible server added from settings.json (TUI-014): a proxy, vLLM,
// LM Studio, a company gateway.
type Custom struct {
	// BaseURL is the server's address, with or without its trailing "/v1".
	BaseURL string
	// KeyEnv is the environment variable that holds its API key; "" means LARP_<NAME>_API_KEY.
	KeyEnv string
	// Keyless marks a server that takes no key.
	Keyless bool
}

// customName is what a custom provider may be called.
var customName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// registered are the custom names given to contract.RegisterProvider, which takes each once.
var registered = map[string]bool{}

// RegisterCustom adds (or, for a name added before, updates) an OpenAI-compatible provider. Bifrost
// reaches it through its OpenAI provider at BaseURL. A built-in provider's name is refused.
func RegisterCustom(name string, c Custom) error {
	if !customName.MatchString(name) {
		return fmt.Errorf("provider name %q: use lower-case letters, digits and dashes", name)
	}
	base := strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("provider %s: baseUrl %q is not an http(s) URL", name, c.BaseURL)
	}
	base = strings.TrimSuffix(base, "/v1") // Bifrost adds /v1/chat/completions itself
	env := ""
	if !c.Keyless {
		env = c.KeyEnv
		if env == "" {
			env = "LARP_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_API_KEY"
		}
	}
	provMu.Lock()
	if p, ok := providers[name]; ok && !p.custom {
		provMu.Unlock()
		return fmt.Errorf("provider %s is built in; choose another name", name)
	}
	providers[name] = provider{bifrost: schemas.ModelProvider(name), env: env, custom: true, baseURL: base}
	first := !registered[name]
	registered[name] = true
	provMu.Unlock()
	if first {
		contract.RegisterProvider(name, func(model string) (contract.Provider, error) { return Default().Open(name, model) })
	}
	return nil
}

// IsCustom reports whether name is a provider added with RegisterCustom.
func IsCustom(name string) bool {
	p, ok := lookup(name)
	return ok && p.custom
}

// BuiltinProviders returns the providers this package knows itself, without those added with
// RegisterCustom, sorted: the ones whose models come from the model catalog.
func BuiltinProviders() []string {
	provMu.RLock()
	defer provMu.RUnlock()
	var names []string
	for n, p := range providers {
		if !p.custom {
			names = append(names, n)
		}
	}
	slices.Sort(names)
	return names
}

// BaseURL is where the default client reaches a provider: a custom provider's address, Ollama's
// (OLLAMA_HOST, else localhost:11434), or "" for a hosted provider's default.
func BaseURL(name string) string { return Default().baseURL(name) }
