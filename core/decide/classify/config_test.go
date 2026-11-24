package classify

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

func TestBackendConfigJSON(t *testing.T) {
	const doc = `{"jev":{"type":"system-one","url":"https://api.typesafe.ai/v1/","apiKeyEnv":"TS_KEY","model":"jev-latest",
	  "images":true,"imageInput":"assets","cost":{"input":0.042,"output":0,"cacheRead":0,"cacheWrite":0},"headers":{"X-A":"b"}},
	  "local":{"type":"chat","provider":"ollama","model":"qwen3.5"}}`
	var backends map[string]BackendConfig
	if err := json.Unmarshal([]byte(doc), &backends); err != nil {
		t.Fatal(err)
	}
	jev := backends["jev"]
	if jev.Type != TypeSystemOne || jev.APIKeyEnv != "TS_KEY" || !jev.Images || jev.ImageInput != ImagesAsAssets ||
		jev.Cost.InputPerMTok != 0.042 || jev.Headers["X-A"] != "b" {
		t.Errorf("%+v", jev)
	}
	if err := jev.Validate(); err != nil {
		t.Error(err)
	}
	if err := backends["local"].Validate(); err != nil {
		t.Error(err)
	}
}

func TestBackendConfigValidate(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg  BackendConfig
		want string
	}{
		"no type":             {BackendConfig{}, "no type"},
		"unknown type":        {BackendConfig{Type: "magic"}, "unknown backend type"},
		"system-one no url":   {BackendConfig{Type: TypeSystemOne, Model: "m"}, "url and model"},
		"system-one no model": {BackendConfig{Type: TypeSystemOne, URL: "http://x"}, "url and model"},
		"bad image input":     {BackendConfig{Type: TypeSystemOne, URL: "http://x", Model: "m", ImageInput: "tiles"}, "imageInput"},
		"chat no provider":    {BackendConfig{Type: TypeChat, Model: "m"}, "provider and model"},
		"chat no model":       {BackendConfig{Type: TypeChat, Provider: "p"}, "provider and model"},
		"gemini no key":       {BackendConfig{Type: TypeGemini}, "apiKey or apiKeyEnv"},
	} {
		t.Run(name, func(t *testing.T) {
			err := tc.cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v", err)
			}
			if _, oerr := Open(tc.cfg); oerr == nil {
				t.Error("Open accepted it")
			}
		})
	}
}

func TestOpen(t *testing.T) {
	cfg := BackendConfig{
		Type: TypeSystemOne, URL: "http://x", Model: "m", APIKey: "k", Provider: "acme", Images: true,
		ImageInput: ImagesAsList, Cost: &contract.ModelPricing{InputPerMTok: 1}, Headers: map[string]string{"A": "b"},
	}
	c, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	s, ok := c.(*SystemOne)
	if !ok || s.BaseURL != "http://x" || s.APIKey != "k" || s.Model != "m" || s.Provider != "acme" || !s.SupportsImages ||
		s.ImageInput != ImagesAsList || s.Pricing.InputPerMTok != 1 || s.Headers["A"] != "b" {
		t.Errorf("%+v", c)
	}

	t.Setenv("CLASSIFY_TEST_KEY", "from-env")
	cfg.APIKey, cfg.APIKeyEnv = "", "CLASSIFY_TEST_KEY"
	c, err = Open(cfg)
	if err != nil || c.(*SystemOne).APIKey != "from-env" {
		t.Errorf("%+v %v", c, err)
	}
	cfg.APIKeyEnv = "CLASSIFY_TEST_UNSET"
	if _, err := Open(cfg); err == nil || !strings.Contains(err.Error(), "CLASSIFY_TEST_UNSET is empty") {
		t.Errorf("empty env: %v", err)
	}
	cfg.APIKeyEnv = ""
	if _, err := Open(cfg); err == nil || !strings.Contains(err.Error(), "no apiKey") {
		t.Errorf("no key: %v", err)
	}
	if _, err := Open(BackendConfig{Type: TypeChat, Provider: "no-such-provider", Model: "m"}); err == nil {
		t.Error("unknown chat provider opened")
	}
}

func TestOpenChatFromRegistry(t *testing.T) {
	p := chatProvider()
	const name = "classify-test-provider"
	contract.RegisterProvider(name, func(string) (contract.Provider, error) { return p, nil })
	c, err := OpenTimeout(BackendConfig{Type: TypeChat, Provider: name, Model: "m"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.(*timeoutClassifier); !ok {
		t.Errorf("%T", c)
	}
	if _, err := OpenTimeout(BackendConfig{}, time.Minute); err == nil {
		t.Error("invalid config opened")
	}
	// The unscripted mock provider answers with an error, which is what reaches the caller.
	if _, err := c.Classify(context.Background(), chatRequest()); err == nil {
		t.Error("no error from an unscripted provider")
	}
}

func TestOpenGemini(t *testing.T) {
	t.Setenv("CLASSIFY_TEST_GEMINI", "g-key")
	c, err := Open(BackendConfig{
		Type: TypeGemini, APIKeyEnv: "CLASSIFY_TEST_GEMINI", Cost: &contract.ModelPricing{InputPerMTok: 0.1},
		Headers: map[string]string{"A": "b"},
	})
	if err != nil {
		t.Fatal(err)
	}
	g, ok := c.(*Gemini)
	if !ok || g.APIKey != "g-key" || g.Pricing.InputPerMTok != 0.1 || g.Headers["A"] != "b" {
		t.Fatalf("%+v", c)
	}
	// The defaults apply when url and model are left out.
	if ep, err := g.endpoint(); err != nil || ep != DefaultGeminiURL+"/decisions" || g.model() != DefaultGeminiModel {
		t.Errorf("endpoint %q %v, model %q", ep, err, g.model())
	}
	if _, err := Open(BackendConfig{Type: TypeGemini, APIKeyEnv: "CLASSIFY_TEST_UNSET"}); err == nil {
		t.Error("an empty key variable was accepted")
	}
}
