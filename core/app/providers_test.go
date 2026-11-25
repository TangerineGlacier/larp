package app

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/settings"
)

// fakeOpenAI is an OpenAI-compatible server that streams one reply and records what it was sent.
type fakeOpenAI struct {
	*httptest.Server
	mu     sync.Mutex
	paths  []string
	auth   []string
	bodies []string
}

func newFakeOpenAI(t *testing.T, reply string) *fakeOpenAI {
	t.Helper()
	f := &fakeOpenAI{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.paths, f.auth, f.bodies = append(f.paths, r.URL.Path), append(f.auth, r.Header.Get("Authorization")), append(f.bodies, string(body))
		f.mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		for i, part := range strings.SplitAfter(reply, " ") {
			role := ""
			if i == 0 {
				role = `"role":"assistant",`
			}
			fmt.Fprintf(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"tiny\",\"choices\":[{\"index\":0,\"delta\":{%s\"content\":%q}}]}\n\n", role, part)
		}
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"tiny\",\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"id\":\"c1\",\"object\":\"chat.completion.chunk\",\"model\":\"tiny\",\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":4,\"total_tokens\":16}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(f.Close)
	return f
}

func writeSettingsFile(t *testing.T, home, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestCustomProviderAgainstAFakeServer(t *testing.T) {
	noKeys(t)
	srv := newFakeOpenAI(t, "Hello from the fake server.")
	home, cwd := t.TempDir(), t.TempDir()
	writeSettingsFile(t, home, `{"providers": {"fake-llm": {"baseUrl": "`+srv.URL+`/v1", "api": "openai",
		"models": ["tiny", {"id": "big", "name": "Big One", "contextWindow": 32000, "reasoning": true}]}}}`)
	t.Setenv("LARP_FAKE_LLM_API_KEY", "sk-from-env")

	rt := open(t, Config{Home: home, CWD: cwd, Model: "fake-llm/tiny", Interactive: true, NoSession: true})
	t.Cleanup(func() { bifrostx.Default().Close() }) // the Bifrost this test started
	info := rt.Agent().Provider().Info()
	if info.Provider != "fake-llm" || info.ID != "tiny" || info.ContextWindow != customContextWindow {
		t.Fatalf("model %+v", info)
	}
	// It is listed like a built-in provider: in /login and in /model.
	var listed bool
	for _, p := range rt.Providers() {
		if p.Name == "fake-llm" {
			listed = p.Source == KeyEnv && p.EnvVar == "LARP_FAKE_LLM_API_KEY" && p.Models == 2
		}
	}
	if !listed {
		t.Errorf("not listed as a provider with an env key and two models: %+v", rt.Providers())
	}
	var big bool
	for _, m := range rt.Models() {
		big = big || (m.Ref() == "fake-llm/big" && m.Info.DisplayName == "Big One" && m.Info.ContextWindow == 32000 && m.Info.SupportsThinking)
	}
	if !big {
		t.Error("fake-llm/big is not in the model list as described")
	}

	run, err := rt.Agent().PromptText(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	res := run.Wait()
	if res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s: %v", res.Reason, res.Err)
	}
	msgs := rt.Agent().Messages()
	last, _ := msgs[len(msgs)-1].(*contract.AssistantMessage)
	if last == nil || last.Content.Text() != "Hello from the fake server." {
		t.Fatalf("reply %+v", msgs[len(msgs)-1])
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.paths) != 1 || srv.paths[0] != "/v1/chat/completions" || srv.auth[0] != "Bearer sk-from-env" || !strings.Contains(srv.bodies[0], `"model":"tiny"`) {
		t.Errorf("request: path %q, auth %q, body %.200s", srv.paths, srv.auth, srv.bodies)
	}

	// /login stores a key, which is used over the environment's.
	if err := rt.SetAPIKey("fake-llm", "sk-stored"); err != nil {
		t.Fatal(err)
	}
	srv.mu.Unlock()
	run, _ = rt.Agent().PromptText(context.Background(), "again")
	run.Wait()
	srv.mu.Lock()
	if n := len(srv.auth); n != 2 || srv.auth[1] != "Bearer sk-stored" {
		t.Errorf("after /login: %q", srv.auth)
	}
}

func TestKeylessCustomProvider(t *testing.T) {
	noKeys(t)
	srv := newFakeOpenAI(t, "ok")
	home := t.TempDir()
	writeSettingsFile(t, home, `{"providers": {"local-studio": {"baseUrl": "`+srv.URL+`", "keyless": true, "models": ["qwen"]}}}`)
	rt := open(t, Config{Home: home, Model: "local-studio/qwen", Interactive: true, NoSession: true})
	t.Cleanup(func() { bifrostx.Default().Close() })
	for _, p := range rt.Providers() {
		if p.Name == "local-studio" && p.Source != KeyLocal {
			t.Errorf("keyless provider source %s", p.Source)
		}
	}
	run, err := rt.Agent().PromptText(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	if res := run.Wait(); res.Reason != contract.EndCompleted {
		t.Fatalf("run ended %s: %v", res.Reason, res.Err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.paths) != 1 || srv.paths[0] != "/v1/chat/completions" {
		t.Errorf("paths %q", srv.paths)
	}
}

func TestCustomProviderMistakes(t *testing.T) {
	for name, content := range map[string]string{
		"anthropic api": `{"providers": {"p1": {"baseUrl": "http://x", "api": "anthropic", "models": ["m"]}}}`,
		"no models":     `{"providers": {"p2": {"baseUrl": "http://x"}}}`,
		"built-in name": `{"providers": {"openai": {"baseUrl": "http://x", "models": ["m"]}}}`,
		"not a url":     `{"providers": {"p3": {"baseUrl": "localhost:1234", "models": ["m"]}}}`,
		"bad name":      `{"providers": {"My Server": {"baseUrl": "http://x", "models": ["m"]}}}`,
		"empty model":   `{"providers": {"p4": {"baseUrl": "http://x", "models": [{"name": "no id"}]}}}`,
	} {
		home := t.TempDir()
		writeSettingsFile(t, home, content)
		if _, err := Open(context.Background(), Config{Home: home, CWD: t.TempDir(), Interactive: true, NoSession: true}); err == nil || !strings.Contains(err.Error(), "providers.") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
