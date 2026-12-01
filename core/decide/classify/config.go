package classify

import (
	"fmt"
	"os"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Backend types of BackendConfig.Type.
const (
	// TypeSystemOne is a TypeSafe System One compatible server (SystemOne).
	TypeSystemOne = "system-one"
	// TypeChat is a chat model prompted for JSON (Chat).
	TypeChat = "chat"
	// TypeLlama is a running llama.cpp llama-server, read through log-probabilities (Llama).
	TypeLlama = "llama-server"
	// TypeGemini is Google's Gemini Decisions API (Gemini).
	TypeGemini = "gemini"
)

// BackendConfig describes one classifier backend, as written under decide.backends in
// settings.json. The policy file (hooks.json) names backends and holds no URLs or keys.
//
//	"decide": {"backends": {
//	  "jev":   {"type": "system-one", "url": "https://api.typesafe.ai/v1/", "apiKeyEnv": "TYPESAFE_API_KEY", "model": "jev-latest"},
//	  "local": {"type": "chat", "provider": "ollama", "model": "qwen3.5"},
//	  "device": {"type": "llama-server", "url": "http://127.0.0.1:8080"},
//	  "gemini": {"type": "gemini", "apiKeyEnv": "GEMINI_API_KEY"}
//	}}
type BackendConfig struct {
	// Type is "system-one", "chat", "llama-server" or "gemini".
	Type string `json:"type"`
	// URL is the API root of a system-one backend, or the server root of a llama-server one.
	// For a gemini backend it is optional (default DefaultGeminiURL).
	URL string `json:"url,omitempty"`
	// APIKey is the API key of a system-one or gemini backend, or the --api-key of a llama-server one
	// (optional there). Prefer APIKeyEnv, which keeps the key out of the file.
	APIKey string `json:"apiKey,omitempty"`
	// APIKeyEnv names an environment variable that holds the API key; it is used when APIKey
	// is empty.
	APIKeyEnv string `json:"apiKeyEnv,omitempty"`
	// Model is the model ID the backend is asked for. Optional for a llama-server backend
	// that serves one model (it selects the model in router mode), and for a gemini backend
	// (default DefaultGeminiModel).
	Model string `json:"model"`
	// Provider is, for a chat backend, the registered provider to open the model on; for a
	// system-one backend it names the backend in results (default "typesafe").
	Provider string `json:"provider,omitempty"`
	// Images says that a system-one model takes images.
	Images bool `json:"images,omitempty"`
	// ImageInput is how a system-one server takes images: "assets", "images" or
	// "state-image-urls". Empty detects it from the provider and URL.
	ImageInput ImageInput `json:"imageInput,omitempty"`
	// Cost prices a system-one or gemini backend's usage, in US dollars per million tokens.
	Cost *contract.ModelPricing `json:"cost,omitempty"`
	// Headers are extra headers for a system-one, llama-server or gemini backend.
	Headers map[string]string `json:"headers,omitempty"`
	// MaxQuestions is the most questions one request to a system-one or gemini backend carries;
	// more are sent in parts. Zero means no fixed limit; a request the server refuses as too
	// large is sent again in halves either way.
	MaxQuestions int `json:"maxQuestions,omitempty"`
}

// Validate reports whether the configuration is complete, without opening anything.
func (c BackendConfig) Validate() error {
	switch c.Type {
	case TypeSystemOne:
		if c.URL == "" || c.Model == "" {
			return fmt.Errorf("system-one backend needs url and model")
		}
		switch c.ImageInput {
		case "", ImagesAsAssets, ImagesAsList, ImagesInState:
		default:
			return fmt.Errorf("unknown imageInput %q", c.ImageInput)
		}
	case TypeChat:
		if c.Provider == "" || c.Model == "" {
			return fmt.Errorf("chat backend needs provider and model")
		}
	case TypeLlama:
		if c.URL == "" {
			return fmt.Errorf("llama-server backend needs url")
		}
	case TypeGemini:
		if c.APIKey == "" && c.APIKeyEnv == "" {
			return fmt.Errorf("gemini backend needs apiKey or apiKeyEnv")
		}
	case "":
		return fmt.Errorf("backend has no type (want %q, %q, %q or %q)", TypeSystemOne, TypeChat, TypeLlama, TypeGemini)
	default:
		return fmt.Errorf("unknown backend type %q (want %q, %q, %q or %q)", c.Type, TypeSystemOne, TypeChat, TypeLlama, TypeGemini)
	}
	return nil
}

// Open builds the classifier a configuration describes. A llama-server backend is not
// contacted until its first call. A chat backend opens its model on
// the registered provider now, so an unknown provider is an error here. A system-one backend
// or gemini backend with no key is an error here too, so a missing key shows up at start-up.
func Open(c BackendConfig) (contract.Classifier, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if c.Type == TypeChat {
		return OpenChat(c.Provider, c.Model)
	}
	key := c.APIKey
	if key == "" && c.APIKeyEnv != "" {
		key = os.Getenv(c.APIKeyEnv)
		if key == "" {
			return nil, fmt.Errorf("%s backend: environment variable %s is empty", c.Type, c.APIKeyEnv)
		}
	}
	switch c.Type {
	case TypeGemini:
		if key == "" {
			return nil, fmt.Errorf("gemini backend: no apiKey or apiKeyEnv")
		}
		return &Gemini{BaseURL: c.URL, APIKey: key, Model: c.Model, Provider: c.Provider, Pricing: c.Cost, Headers: c.Headers, MaxQuestions: c.MaxQuestions}, nil
	case TypeLlama:
		return &Llama{BaseURL: c.URL, Model: c.Model, Provider: c.Provider, APIKey: key, Headers: c.Headers}, nil
	}
	if key == "" {
		return nil, fmt.Errorf("system-one backend: no apiKey or apiKeyEnv")
	}
	return &SystemOne{
		BaseURL: c.URL, APIKey: key, Model: c.Model, Provider: c.Provider, SupportsImages: c.Images,
		ImageInput: c.ImageInput, Pricing: c.Cost, Headers: c.Headers, MaxQuestions: c.MaxQuestions,
	}, nil
}

// OpenTimeout is Open followed by WithTimeout.
func OpenTimeout(c BackendConfig, timeout time.Duration) (contract.Classifier, error) {
	cl, err := Open(c)
	if err != nil {
		return nil, err
	}
	return WithTimeout(cl, timeout), nil
}
