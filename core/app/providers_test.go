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
	// modelsAuth are the Authorization headers of GET /v1/models, which lists tiny, big and an
	// embedding model (left out of the chat models).
	modelsAuth []string
}

func newFakeOpenAI(t *testing.T, reply string) *fakeOpenAI {
	t.Helper()
	f := &fakeOpenAI{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			f.mu.Lock()
			f.modelsAuth = append(f.modelsAuth, r.Header.Get("Authorization"))
			f.mu.Unlock()
			fmt.Fprint(w, `{"object":"list","data":[{"id":"tiny"},{"id":"big"},{"id":"text-embedding-3"}]}`)
			return
		}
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

// TestProvidersSetUpInTheApp (TUI-033): a provider set up while larp runs, after Bifrost has
// started, lists its server's models with the key typed, is saved to settings.json, opens at once
// with its stored key, is updated keeping hand-written details, and is removed with its key.
func TestProvidersSetUpInTheApp(t *testing.T) {
	noKeys(t)
	first, second := newFakeOpenAI(t, "from first"), newFakeOpenAI(t, "from second")
	home := t.TempDir()
	writeSettingsFile(t, home, `{"providers": {"first": {"baseUrl": "`+first.URL+`", "keyless": true, "models": ["tiny"]}}}`)
	rt := open(t, Config{Home: home, Model: "first/tiny", Interactive: true, NoSession: true})
	t.Cleanup(func() { bifrostx.Default().Close() })
	prompt := func(want string) {
		t.Helper()
		run, err := rt.Agent().PromptText(context.Background(), "hi")
		if err != nil {
			t.Fatal(err)
		}
		if res := run.Wait(); res.Reason != contract.EndCompleted || res.FinalMessage.Content.Text() != want {
			t.Fatalf("reply %v %v", res.Reason, res.Err)
		}
	}
	prompt("from first") // Bifrost is running before the second provider exists

	models, err := rt.ListServerModels(context.Background(), "second", second.URL+"/v1", "sk-typed", false)
	if err != nil || len(models) != 2 || models[0].ID != "big" || models[1].ID != "tiny" {
		t.Fatalf("listed %+v, %v", models, err)
	}
	if second.modelsAuth[0] != "Bearer sk-typed" {
		t.Errorf("listing sent %q", second.modelsAuth[0])
	}
	if err := rt.SaveCustomProvider(ProviderSetup{Name: "second", BaseURL: second.URL + "/v1", Key: "sk-typed", Models: []string{"tiny"}, Found: models}); err != nil {
		t.Fatal(err)
	}
	st, _ := settings.Load(home)
	if p := st.Providers["second"]; p.BaseURL != second.URL+"/v1" || p.Keyless || len(p.Models) != 1 || p.Models[0].ID != "tiny" {
		t.Errorf("saved %+v", p)
	}
	if src, _ := rt.ProviderKeySource("second"); src != KeyStored {
		t.Errorf("key source %s", src)
	}
	if _, _, err := rt.SwitchModel("second/tiny"); err != nil {
		t.Fatal(err)
	}
	prompt("from second")
	second.mu.Lock()
	if len(second.auth) != 1 || second.auth[0] != "Bearer sk-typed" {
		t.Errorf("chat sent %q", second.auth)
	}
	second.mu.Unlock()

	// Listing again without typing the key uses the stored one.
	if _, err := rt.ListServerModels(context.Background(), "second", second.URL, "", false); err != nil || second.modelsAuth[1] != "Bearer sk-typed" {
		t.Errorf("listing with the stored key: %v, sent %q", err, second.modelsAuth)
	}

	// An update keeps what was written by hand about a kept model, and its key variable.
	writeSettingsFile(t, home, `{"providers": {"first": {"baseUrl": "`+first.URL+`", "keyless": true, "models": ["tiny"]},
		"second": {"baseUrl": "`+second.URL+`", "apiKeyEnv": "SECOND_KEY", "models": [{"id": "tiny", "name": "Tiny One", "reasoning": true}]}}}`)
	if err := rt.SaveSetting([]string{"x"}, nil); err != nil { // reload what was written by hand
		t.Fatal(err)
	}
	if err := rt.SaveCustomProvider(ProviderSetup{Name: "second", BaseURL: second.URL, Models: []string{"tiny", "big"}}); err != nil {
		t.Fatal(err)
	}
	st, _ = settings.Load(home)
	p := st.Providers["second"]
	if p.APIKeyEnv != "SECOND_KEY" || len(p.Models) != 2 || p.Models[0].Name != "Tiny One" || !p.Models[0].Reasoning || p.Models[1].ID != "big" {
		t.Errorf("updated %+v", p)
	}
	var big bool
	for _, m := range rt.Models() {
		big = big || m.Ref() == "second/big"
	}
	if !big {
		t.Error("an added model is not in the list")
	}

	// Removing: not while in use; then its settings, models and stored key go.
	if err := rt.RemoveCustomProvider("second"); err == nil || !strings.Contains(err.Error(), "in use") {
		t.Errorf("removing the provider in use: %v", err)
	}
	if _, _, err := rt.SwitchModel("first/tiny"); err != nil {
		t.Fatal(err)
	}
	if err := rt.RemoveCustomProvider("second"); err != nil {
		t.Fatal(err)
	}
	st, _ = settings.Load(home)
	if _, ok := st.Providers["second"]; ok || st.Providers["first"].BaseURL == "" {
		t.Errorf("after removing: %+v", st.Providers)
	}
	for _, m := range rt.Models() {
		if m.Info.Provider == "second" {
			t.Fatalf("a removed provider's model is listed: %s", m.Ref())
		}
	}
	for _, pr := range rt.Providers() {
		if pr.Name == "second" {
			t.Error("the removed provider is listed")
		}
	}
	if _, _, err := rt.SwitchModel("second/tiny"); err == nil {
		t.Error("a removed provider's model opened")
	}
	if rt.creds.Key("second") != "" {
		t.Error("the stored key was kept")
	}
	if err := rt.RemoveCustomProvider("nosuch"); err == nil {
		t.Error("removing an unknown provider worked")
	}
}

// TestProviderSetupChecks: what SaveCustomProvider refuses, without writing anything; and a
// keyless server saved without models uses the ones it listed for this run.
func TestProviderSetupChecks(t *testing.T) {
	noKeys(t)
	srv := newFakeOpenAI(t, "ok")
	home := t.TempDir()
	rt := open(t, Config{Home: home, Provider: nil, Interactive: true, NoSession: true})
	for name, p := range map[string]ProviderSetup{
		"built-in name":  {Name: "openai", BaseURL: srv.URL, Models: []string{"x"}},
		"bad name":       {Name: "My Proxy", BaseURL: srv.URL, Models: []string{"x"}},
		"bad url":        {Name: "p", BaseURL: "localhost:1234", Models: []string{"x"}},
		"keyed, none":    {Name: "p", BaseURL: srv.URL},
		"key on keyless": {Name: "p", BaseURL: srv.URL, Keyless: true, Key: "sk", Models: []string{"x"}},
	} {
		if err := rt.SaveCustomProvider(p); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := os.Stat(filepath.Join(home, settings.FileName)); err == nil {
		t.Error("a refused provider was written")
	}
	if _, err := rt.ListServerModels(context.Background(), "p", "http://127.0.0.1:1", "", true); err == nil || !strings.Contains(err.Error(), "could not list the models") {
		t.Errorf("an unreachable server: %v", err)
	}

	found, err := rt.ListServerModels(context.Background(), "local-one", srv.URL, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.SaveCustomProvider(ProviderSetup{Name: "local-one", BaseURL: srv.URL, Keyless: true, Found: found}); err != nil {
		t.Fatal(err)
	}
	st, _ := settings.Load(home)
	if p := st.Providers["local-one"]; !p.Keyless || len(p.Models) != 0 {
		t.Errorf("saved %+v", p)
	}
	n := 0
	for _, m := range rt.Models() {
		if m.Info.Provider == "local-one" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("%d models listed for the keyless server, want the 2 it serves", n)
	}
	t.Cleanup(func() { bifrostx.Default().Close() })
}

// TestProviderOptions (TUI-034): the options set details for every chosen model, unset ones keep
// the defaults (an output limit of a quarter of a small window), and bad ones are refused before
// anything is written.
func TestProviderOptions(t *testing.T) {
	noKeys(t)
	srv := newFakeOpenAI(t, "ok")
	home := t.TempDir()
	rt := open(t, Config{Home: home, Interactive: true, NoSession: true})
	t.Cleanup(func() { bifrostx.Default().Close() })
	yes := true
	for name, o := range map[string]ProviderOptions{
		"bad key variable":      {KeyEnv: "1BAD-NAME"},
		"output over window":    {ContextWindow: 8000, MaxTokens: 8000},
		"negative window":       {ContextWindow: -1},
		"over the default 128k": {MaxTokens: 200_000},
	} {
		if err := rt.SaveCustomProvider(ProviderSetup{Name: "p", BaseURL: srv.URL, Models: []string{"m"}, Options: o}); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if err := rt.SaveCustomProvider(ProviderSetup{Name: "p", BaseURL: srv.URL, Keyless: true, Models: []string{"m"}, Options: ProviderOptions{KeyEnv: "X"}}); err == nil {
		t.Error("a key variable for a keyless server was accepted")
	}
	if _, err := os.Stat(filepath.Join(home, settings.FileName)); err == nil {
		t.Fatal("a refused setup was written")
	}

	err := rt.SaveCustomProvider(ProviderSetup{
		Name: "gw", BaseURL: srv.URL, Models: []string{"a", "b"},
		Options: ProviderOptions{ContextWindow: 16000, Reasoning: &yes, KeyEnv: "WORK_GW_KEY"},
	})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := settings.Load(home)
	p := st.Providers["gw"]
	if p.APIKeyEnv != "WORK_GW_KEY" || len(p.Models) != 2 || p.Models[1].ContextWindow != 16000 || !p.Models[1].Reasoning || p.Models[1].Images || p.Models[1].MaxTokens != 0 {
		t.Fatalf("saved %+v", p)
	}
	t.Setenv("WORK_GW_KEY", "sk-env")
	if src, env := rt.ProviderKeySource("gw"); src != KeyEnv || env != "WORK_GW_KEY" {
		t.Errorf("key source %s %s", src, env)
	}
	for _, m := range rt.Models() {
		if m.Ref() == "gw/a" && (m.Info.ContextWindow != 16000 || m.Info.MaxOutputTokens != 4000 || !m.Info.SupportsThinking) {
			t.Errorf("gw/a: %+v (want a 4,000 output limit, a quarter of 16k)", m.Info)
		}
	}
	// Unset options keep what was set before; the key variable stays.
	if err := rt.SaveCustomProvider(ProviderSetup{Name: "gw", BaseURL: srv.URL, Models: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	st, _ = settings.Load(home)
	if p := st.Providers["gw"]; p.APIKeyEnv != "WORK_GW_KEY" || p.Models[0].ContextWindow != 16000 || !p.Models[0].Reasoning {
		t.Errorf("after an update with no options: %+v", p)
	}
}
