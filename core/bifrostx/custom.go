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

// CheckCustom reports whether RegisterCustom would take name and c, without registering anything:
// the name's spelling, that it is not a built-in provider's, and the address.
func CheckCustom(name string, c Custom) error {
	_, _, err := checkCustom(name, c)
	return err
}

// checkCustom validates a custom provider and returns its base URL (without "/v1") and key
// variable.
func checkCustom(name string, c Custom) (base, env string, err error) {
	if !customName.MatchString(name) {
		return "", "", fmt.Errorf("provider name %q: use lower-case letters, digits and dashes", name)
	}
	if p, ok := lookup(name); ok && !p.custom {
		return "", "", fmt.Errorf("provider %s is built in; choose another name", name)
	}
	base = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	u, perr := url.Parse(base)
	if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", "", fmt.Errorf("provider %s: baseUrl %q is not an http(s) URL", name, c.BaseURL)
	}
	base = strings.TrimSuffix(base, "/v1") // Bifrost adds /v1/chat/completions itself
	if !c.Keyless {
		env = c.KeyEnv
		if env == "" {
			env = "LARP_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_")) + "_API_KEY"
		}
	}
	return base, env, nil
}

// UnregisterCustom removes a provider added with RegisterCustom; a model of it no longer opens.
// It reports whether there was one. A built-in provider is never removed.
func UnregisterCustom(name string) bool {
	provMu.Lock()
	defer provMu.Unlock()
	if p, ok := providers[name]; ok && p.custom {
		delete(providers, name)
		return true
	}
	return false
}

// RegisterCustom adds (or, for a name added before, updates) an OpenAI-compatible provider. Bifrost
// reaches it through its OpenAI provider at BaseURL. A built-in provider's name is refused.
func RegisterCustom(name string, c Custom) error {
	base, env, err := checkCustom(name, c)
	if err != nil {
		return err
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
