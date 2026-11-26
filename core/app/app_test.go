package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/route"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/settings"
)

// Tests do not depend on the local model servers this machine runs (llama.cpp, LM Studio,
// Ollama): discovery is off unless a test turns it on.
func init() { _ = os.Setenv("LARP_NO_LOCAL_DISCOVERY", "1") }

func TestMain(m *testing.M) {
	// Opening a real provider may start fasthttp's idle-connection cleaners (see cmd/larp's tests).
	goleak.VerifyTestMain(m,
		goleak.IgnoreAnyFunction("github.com/valyala/fasthttp.(*Client).mCleaner"),
		goleak.IgnoreAnyFunction("github.com/valyala/fasthttp.(*HostClient).connsCleaner"))
}

// noKeys hides every provider key the environment may have.
func noKeys(t *testing.T) {
	t.Helper()
	for _, p := range bifrostx.Providers() {
		if env := bifrostx.EnvVar(p); env != "" {
			t.Setenv(env, "")
		}
	}
}

func open(t *testing.T, cfg Config) *Runtime {
	t.Helper()
	if cfg.Home == "" {
		cfg.Home = t.TempDir()
	}
	if cfg.CWD == "" {
		cfg.CWD = t.TempDir()
	}
	rt, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	return rt
}

func TestOpenWithMock(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	cwd := t.TempDir()
	rt := open(t, Config{Provider: p, CWD: cwd, NoSession: true})
	if rt.Env().CWD() != cwd || rt.Home() == "" || rt.Session() == nil || !rt.HasModel() || rt.Notice() != "" {
		t.Errorf("runtime: cwd %q home %q", rt.Env().CWD(), rt.Home())
	}
	// The permission layer is there in every front end; with no settings it asks.
	if rt.PermissionMode() != permission.ModeAsk {
		t.Errorf("default permission mode %q", rt.PermissionMode())
	}
	r, err := rt.Agent().PromptText(context.Background(), "hello")
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.FinalMessage.Content.Text() != "hi" {
		t.Errorf("reply %q", res.FinalMessage.Content.Text())
	}
	if out, err := rt.Expand(context.Background(), "plain text"); err != nil || out != "plain text" {
		t.Errorf("Expand = %q, %v", out, err)
	}
	if len(rt.Skills()) != 0 {
		t.Error("skills in an empty directory")
	}
}

func TestOpenErrors(t *testing.T) {
	noKeys(t)
	p := larptest.NewMockProvider()
	for _, c := range []struct {
		cfg  Config
		want string
	}{
		{Config{Continue: true, Resume: "x"}, "either --continue or --resume"},
		{Config{NoSession: true, Continue: true}, "--no-session"},
		{Config{Thinking: "lots"}, "--thinking"},
		{Config{Provider: p, Model: "sonnet"}, "either --mock or --model"},
		{Config{Provider: p, Compactor: "magic"}, "--compactor"},
		{Config{Continue: true, Provider: p}, "no session to continue"},
		{Config{NoSession: true}, "no model"},                                         // print mode needs a model
		{Config{NoSession: true, Interactive: true, Model: "nosuchmodel-x"}, "model"}, // a named model must resolve
		{Config{Mock: filepath.Join(t.TempDir(), "missing.json")}, "missing.json"},
	} {
		c.cfg.Home, c.cfg.CWD = t.TempDir(), t.TempDir()
		_, err := Open(context.Background(), c.cfg)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Open(%+v) = %v, want %q", c.cfg, err, c.want)
		}
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte(`{"permissions":{"mode":"sometimes"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), Config{Home: home, CWD: t.TempDir(), Provider: p, NoSession: true, Interactive: true}); err == nil {
		t.Error("bad permissions.mode accepted")
	}
	if _, err := Open(context.Background(), Config{Home: t.TempDir(), CWD: t.TempDir(), Provider: p, NoSession: true, PermissionMode: "risky"}); err == nil ||
		!strings.Contains(err.Error(), "--permission-mode") {
		t.Errorf("bad PermissionMode: %v", err)
	}
}

func TestNoModelThenLoginAndSwitch(t *testing.T) {
	noKeys(t)
	home := t.TempDir()
	rt := open(t, Config{Home: home, Interactive: true})
	if rt.HasModel() || !strings.Contains(rt.Notice(), "/login") {
		t.Fatalf("HasModel %v, notice %q", rt.HasModel(), rt.Notice())
	}
	// A prompt fails with the hint instead of crashing.
	r, err := rt.Agent().PromptText(context.Background(), "hi")
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); res.Reason != contract.EndError || !strings.Contains(res.FinalMessage.ErrorMessage, "/model") {
		t.Errorf("placeholder run: %s %q", res.Reason, res.FinalMessage.ErrorMessage)
	}

	for _, p := range rt.Providers() {
		if p.Ready() != (p.Source == KeyLocal) {
			t.Errorf("%s ready=%v with source %s", p.Name, p.Ready(), p.Source)
		}
	}
	var need *NeedKeyError
	if _, _, err := rt.SwitchModel("anthropic/claude-opus-5-5"); !errors.As(err, &need) || need.Provider != "anthropic" || !strings.Contains(err.Error(), "ANTHROPIC_API_KEY") {
		t.Fatalf("switch without a key: %v", err)
	}
	if err := rt.SetAPIKey("ollama", "x"); err == nil {
		t.Error("key for a keyless provider accepted")
	}
	if err := rt.SetAPIKey("nosuch", "x"); err == nil {
		t.Error("key for an unknown provider accepted")
	}
	if err := rt.SetAPIKey("anthropic", "sk-test"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rt.CredentialsPath(), home) {
		t.Errorf("credentials at %s", rt.CredentialsPath())
	}
	var anthropic ProviderStatus
	for _, p := range rt.Providers() {
		if p.Name == "anthropic" {
			anthropic = p
		}
	}
	if anthropic.Source != KeyStored || anthropic.Models == 0 {
		t.Errorf("anthropic after login: %+v", anthropic)
	}
	models := rt.Models()
	if len(models) == 0 || models[0].Info.Provider != "anthropic" || !models[0].Ready {
		t.Fatalf("models with a key do not come first: %+v", models[0])
	}

	info, _, err := rt.SwitchModel("anthropic/claude-opus-5-5:high")
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != "claude-opus-5-5" || !rt.HasModel() || rt.Notice() != "" || rt.Agent().Thinking() != contract.ThinkingHigh {
		t.Errorf("after switch: %+v thinking %s", info, rt.Agent().Thinking())
	}
	cur := 0
	for _, m := range rt.Models() {
		if m.Current {
			cur++
			if m.Ref() != "anthropic/claude-opus-5-5" {
				t.Errorf("current model %s", m.Ref())
			}
		}
	}
	if cur != 1 {
		t.Errorf("%d current models", cur)
	}
	st, err := settings.Load(home)
	if err != nil || st.DefaultProvider != "anthropic" || st.DefaultModel != "claude-opus-5-5" {
		t.Errorf("default not saved: %+v %v", st, err)
	}
	if _, _, err := rt.SwitchModel("nosuchmodel-zz"); err == nil {
		t.Error("unknown model accepted")
	}

	removed, err := rt.RemoveAPIKey("anthropic")
	if err != nil || !removed {
		t.Errorf("RemoveAPIKey = %v, %v", removed, err)
	}
}

func TestEnvKeyAndResumeAfterNoModel(t *testing.T) {
	noKeys(t)
	home, cwd := t.TempDir(), t.TempDir()
	// A saved session that never had a model…
	rt, err := Open(context.Background(), Config{Home: home, CWD: cwd, Interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	saySomething(t, rt) // an empty session would be discarded on Close
	rt.Close()
	// …continues on a real model once a key is in the environment.
	t.Setenv("GEMINI_API_KEY", "g-test")
	rt = open(t, Config{Home: home, CWD: cwd, Interactive: true, Continue: true})
	if !rt.HasModel() || rt.Agent().Provider().Info().Provider != "google" {
		t.Errorf("continued on %+v", rt.Agent().Provider().Info())
	}
	for _, p := range rt.Providers() {
		if p.Name == "google" && p.Source != KeyEnv {
			t.Errorf("google key source %s", p.Source)
		}
	}
}

func TestPermissionSettings(t *testing.T) {
	home := t.TempDir()
	p := larptest.NewMockProvider()
	rt := open(t, Config{Home: home, Provider: p, NoSession: true, Interactive: true})
	if rt.PermissionMode() != permission.ModeAsk {
		t.Fatalf("default mode %q", rt.PermissionMode())
	}
	if err := rt.SetPermissionMode(permission.ModeAuto); err != nil {
		t.Fatal(err)
	}
	if err := rt.SetPermissionMode("yolo"); err == nil || rt.PermissionMode() != permission.ModeAuto {
		t.Errorf("unknown mode: %v, mode %q", err, rt.PermissionMode())
	}
	if err := rt.SavePermissionMode(); err != nil {
		t.Fatal(err)
	}
	// New sessions start in the saved mode, unless the configuration names one.
	if m := open(t, Config{Home: home, Provider: p, NoSession: true}).PermissionMode(); m != permission.ModeAuto {
		t.Errorf("saved mode not used: %q", m)
	}
	if m := open(t, Config{Home: home, Provider: p, NoSession: true, PermissionMode: "off"}).PermissionMode(); m != permission.ModeOff {
		t.Errorf("configured mode not used: %q", m)
	}
}

// TestPermissionsJudgeEveryCall: a print-mode runtime with no one to ask refuses a call that
// needs asking, and an Approver given in the configuration is asked (D-081, CORE-098).
func TestPermissionsJudgeEveryCall(t *testing.T) {
	cwd := t.TempDir()
	write := func() *larptest.MockProvider {
		return larptest.NewMockProvider(
			larptest.Turn().ToolCall("write", `{"path":"x.txt","content":"hi"}`).Build(),
			larptest.Turn().Text("done").Build(),
		)
	}
	rt := open(t, Config{Provider: write(), CWD: cwd, NoSession: true})
	r, err := rt.Agent().PromptText(context.Background(), "write x.txt")
	if err != nil {
		t.Fatal(err)
	}
	r.Wait()
	if _, err := os.Stat(filepath.Join(cwd, "x.txt")); err == nil {
		t.Error("print mode with no approver ran a write that needs asking")
	}

	var asked []string
	ap := contract.ApproverFunc(func(_ context.Context, req contract.ApprovalRequest) (contract.ApprovalResponse, error) {
		asked = append(asked, req.ToolName)
		return contract.ApprovalResponse{Choice: contract.AllowOnce}, nil
	})
	rt = open(t, Config{Provider: write(), CWD: cwd, NoSession: true, Approver: ap})
	if r, err = rt.Agent().PromptText(context.Background(), "write x.txt"); err != nil {
		t.Fatal(err)
	}
	r.Wait()
	if len(asked) != 1 || asked[0] != "write" {
		t.Errorf("asked %v", asked)
	}
	if data, err := os.ReadFile(filepath.Join(cwd, "x.txt")); err != nil || string(data) != "hi" {
		t.Errorf("allowed write: %q %v", data, err)
	}
}

// TestRelativeHome: a relative home is made absolute, so its auth.json stays a credential path.
func TestRelativeHome(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	rt := open(t, Config{Home: "larp-home", Provider: larptest.NewMockProvider(larptest.Turn().Text("hi").Build()), NoSession: true})
	if want := filepath.Join(dir, "larp-home"); rt.Home() != want {
		t.Errorf("home %q, want %q", rt.Home(), want)
	}
}

// TestCredentialsDoNotStack: opening a second home must not fall back to the first home's keys.
func TestCredentialsDoNotStack(t *testing.T) {
	noKeys(t)
	env := bifrostx.EnvVar("anthropic")
	first := t.TempDir()
	creds, err := UseCredentials(first)
	if err != nil {
		t.Fatal(err)
	}
	if err := creds.SetKey("anthropic", "sk-first"); err != nil {
		t.Fatal(err)
	}
	if got := bifrostx.Default().Config().Getenv(env); got != "sk-first" {
		t.Fatalf("first home: %s = %q", env, got)
	}
	if _, err := UseCredentials(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if got := bifrostx.Default().Config().Getenv(env); got != "" {
		t.Errorf("second home sees the first home's key: %s = %q", env, got)
	}
	t.Setenv(env, "sk-env")
	if got := bifrostx.Default().Config().Getenv(env); got != "sk-env" {
		t.Errorf("environment not read after the store: %s = %q", env, got)
	}
}

// TestModelTiers: Open resolves settings.json's models.tiers and hands them on; a reference that
// does not resolve fails with the resolver's message naming the tier; ListTiers shows the tiers
// left out as the session's model (CORE-105).
func TestModelTiers(t *testing.T) {
	noKeys(t)
	home := t.TempDir()
	writeSettings := func(body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	writeSettings(`{"models":{"tiers":{"mid":"anthropic/claude-sonnet-5-5:high"}},
		"decide":{"backends":{"local":{"type":"chat","provider":"mock","model":"mock"}}}}`)
	// With a routing hook active, the decision layer warns about each tier it did not get.
	if err := os.WriteFile(filepath.Join(home, "hooks.json"), []byte(`{"hooks":{"escalate":{"mode":"shadow","tiers":["local"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var logged strings.Builder
	rt := open(t, Config{Home: home, Provider: larptest.NewMockProvider(), NoSession: true, Logger: slog.New(slog.NewTextHandler(&logged, nil))})
	if mid := rt.Tiers()[route.Mid]; mid.Info.ID != "claude-sonnet-5-5" || mid.Thinking != contract.ThinkingHigh || len(rt.Tiers()) != 1 {
		t.Errorf("tiers %v", rt.Tiers())
	}
	if !strings.Contains(logged.String(), `model tier \"small\"`) || strings.Contains(logged.String(), `model tier \"mid\"`) {
		t.Errorf("the decision layer did not get the tiers: %s", logged.String())
	}

	tiers, warnings, err := ListTiers(home, "anthropic/claude-opus-5-5")
	if err != nil || len(warnings) != 0 || len(tiers) != 3 {
		t.Fatalf("ListTiers = %v, %v, %v", tiers, warnings, err)
	}
	for _, c := range tiers {
		want, set := "claude-opus-5-5", false
		if c.Tier == route.Mid {
			want, set = "claude-sonnet-5-5", true
		}
		if c.Model.Info.ID != want || c.Set != set || c.Model.Info.ContextWindow == 0 {
			t.Errorf("%s: %+v", c.Tier, c)
		}
	}
	// With no key and no --model, there is no session model to fall back to: a warning, no error.
	tiers, warnings, err = ListTiers(home, "")
	if err != nil || len(warnings) != 1 || tiers[0].Model.Info.ID != "" || tiers[1].Model.Info.ID != "claude-sonnet-5-5" {
		t.Errorf("ListTiers without a session model = %v, %q, %v", tiers, warnings, err)
	}

	writeSettings(`{"models":{"tiers":{"frontier":"anthropic/claude-opsu-5-5"}}}`)
	if _, err := Open(context.Background(), Config{Home: home, CWD: t.TempDir(), Provider: larptest.NewMockProvider(), NoSession: true}); err == nil ||
		!strings.Contains(err.Error(), "models.tiers.frontier") || !strings.Contains(err.Error(), "did you mean") {
		t.Errorf("unresolvable tier: %v", err)
	}
	if _, _, err := ListTiers(home, ""); err == nil || !strings.Contains(err.Error(), "models.tiers.frontier") {
		t.Errorf("ListTiers with an unresolvable tier: %v", err)
	}
	writeSettings(`{"models":{"tiers":{"huge":"x"}}}`)
	if _, _, err := ListTiers(home, ""); err == nil || !strings.Contains(err.Error(), "unknown model tier") {
		t.Errorf("ListTiers with a bad settings file: %v", err)
	}
}

// TestModelFlagNamesATier: --model tier:<name> opens the tier's model.
func TestModelFlagNamesATier(t *testing.T) {
	noKeys(t)
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte(`{"models":{"tiers":{"mid":"anthropic/claude-sonnet-5-5:low"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rt := open(t, Config{Home: home, Model: "tier:mid", NoSession: true})
	if info := rt.Agent().Provider().Info(); info.ID != "claude-sonnet-5-5" || rt.Agent().Thinking() != contract.ThinkingLow {
		t.Errorf("tier:mid opened %s at %s", info.ID, rt.Agent().Thinking())
	}
	if _, err := Open(context.Background(), Config{Home: home, CWD: t.TempDir(), Model: "tier:frontier", NoSession: true}); err == nil || !strings.Contains(err.Error(), "models.tiers.frontier") {
		t.Errorf("unset tier: %v", err)
	}
}

// TestMaxOutputTokens: Config.MaxOutputTokens (larp --max-output-tokens), else settings.json's
// maxOutputTokens, is sent with every request.
func TestMaxOutputTokens(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte(`{"maxOutputTokens":1024}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		flag, want int
	}{{2048, 2048}, {0, 1024}} {
		p := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
		rt := open(t, Config{Home: home, Provider: p, NoSession: true, MaxOutputTokens: c.flag})
		r, err := rt.Agent().PromptText(context.Background(), "go")
		if err != nil {
			t.Fatal(err)
		}
		r.Wait()
		if reqs := p.Requests(); len(reqs) != 1 || reqs[0].MaxOutputTokens != c.want {
			t.Errorf("flag %d: requests %+v, want %d", c.flag, reqs, c.want)
		}
	}
}

// CORE-113: a runtime marks prompt-cache breakpoints by default, and promptCache.enabled=false turns
// them off.
func TestPromptCacheBreakpoints(t *testing.T) {
	marked := func(home string) bool {
		p := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
		rt := open(t, Config{Home: home, Provider: p, NoSession: true})
		r, err := rt.Agent().PromptText(context.Background(), "hello")
		if err != nil {
			t.Fatal(err)
		}
		r.Wait()
		req := p.Requests()[0]
		sm := contract.InitialSystemMessage(req.Messages)
		if sm == nil || len(sm.Sections) == 0 || len(sm.ToolsAdded) == 0 {
			t.Fatalf("leading system message %+v", sm)
		}
		last := sm.Sections[len(sm.Sections)-1].Cache
		tools := sm.ToolsAdded[len(sm.ToolsAdded)-1].Cache
		return last != nil && last.Breakpoint && tools != nil && tools.Breakpoint
	}
	if !marked(t.TempDir()) {
		t.Error("no breakpoints by default")
	}
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"promptCache":{"enabled":false}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if marked(home) {
		t.Error("breakpoints with promptCache.enabled=false")
	}
}

// saySomething appends a user message to the runtime's session, so that it is kept on Close.
func saySomething(t *testing.T, rt *Runtime) {
	t.Helper()
	if _, err := rt.Session().Append(context.Background(), &contract.MessageEntry{Message: &contract.UserMessage{
		ID: "u-test", Timestamp: 1, Content: contract.Blocks{&contract.TextBlock{Text: "hello"}},
	}}); err != nil {
		t.Fatal(err)
	}
}

func TestModelsFetchedFromModelsDev(t *testing.T) {
	noKeys(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"anthropic": {"models": {"claude-app-test": {"name": "App Test", "release_date": "2099-01-01",
			"modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 1000, "output": 100}}}}}`))
	}))
	defer srv.Close()
	t.Setenv("LARP_MODELS_URL", srv.URL)
	home := t.TempDir()

	// Off unless asked for, and off with LARP_NO_MODELS_FETCH.
	open(t, Config{Home: home, Provider: larptest.NewMockProvider()}).Close()
	t.Setenv("LARP_NO_MODELS_FETCH", "1")
	open(t, Config{Home: home, Provider: larptest.NewMockProvider(), FetchModels: true}).Close()
	if hits.Load() != 0 {
		t.Fatalf("fetched %d times while off", hits.Load())
	}

	// On: fetched in the background, cached, and in the model list newest first.
	t.Setenv("LARP_NO_MODELS_FETCH", "")
	rt := open(t, Config{Home: home, Provider: larptest.NewMockProvider(), FetchModels: true})
	cached := filepath.Join(home, "cache", "models.dev.json")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(cached); err == nil {
			break
		}
	}
	rt.Close() // would cancel a fetch still under way: quitting never waits for the network
	if hits.Load() != 1 {
		t.Fatalf("fetched %d times", hits.Load())
	}
	if _, err := os.Stat(filepath.Join(home, "cache", "models.dev.json")); err != nil {
		t.Fatalf("not cached: %v", err)
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	rt = open(t, Config{Home: home, Provider: larptest.NewMockProvider(), FetchModels: true})
	if hits.Load() != 1 {
		t.Error("a fresh cache was fetched again")
	}
	var anthropic []ModelOption
	for _, m := range rt.Models() {
		if m.Info.Provider == "anthropic" {
			anthropic = append(anthropic, m)
		}
	}
	if len(anthropic) == 0 || anthropic[0].Info.ID != "claude-app-test" || anthropic[0].ReleaseDate != "2099-01-01" {
		t.Errorf("newest first: %+v", anthropic[:min(2, len(anthropic))])
	}
}

// TestModelsRefreshedWhileOpen: a runtime that stays open fetches models.dev again once its cached
// copy goes stale (8 hours, or a new day), checked every catalogCheckEvery.
func TestModelsRefreshedWhileOpen(t *testing.T) {
	noKeys(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"anthropic": {"models": {"claude-app-test": {"name": "App Test", "release_date": "2099-01-01",
			"modalities": {"input": ["text"], "output": ["text"]}, "limit": {"context": 1000, "output": 100}}}}}`))
	}))
	defer srv.Close()
	t.Setenv("LARP_MODELS_URL", srv.URL)
	t.Setenv("LARP_NO_MODELS_FETCH", "")
	old := catalogCheckEvery
	catalogCheckEvery = 10 * time.Millisecond
	t.Cleanup(func() { catalogCheckEvery = old })
	home := t.TempDir()
	cached := filepath.Join(home, "cache", "models.dev.json")

	waitHits := func(n int32) {
		t.Helper()
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if hits.Load() >= n {
				return
			}
		}
		t.Fatalf("models.dev fetched %d times, want %d", hits.Load(), n)
	}
	rt := open(t, Config{Home: home, Provider: larptest.NewMockProvider(), FetchModels: true})
	defer rt.Close()
	waitHits(1)
	time.Sleep(50 * time.Millisecond) // several checks: a fresh copy is not fetched again
	if hits.Load() != 1 {
		t.Fatalf("a fresh copy was fetched again: %d", hits.Load())
	}
	stale := time.Now().Add(-9 * time.Hour)
	if err := os.Chtimes(cached, stale, stale); err != nil {
		t.Fatal(err)
	}
	waitHits(2)
}

// TestSummaryCompactorKeepsTheSettingsTail: the summary compactor keeps settings.json's
// keepRecentTokens, as the digest does; it kept its default 20k, so a small history was never
// summarized.
func TestSummaryCompactorKeepsTheSettingsTail(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"compaction":{"keepRecentTokens":200}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("words to fill the context ", 200)
	p := larptest.NewMockProvider(
		larptest.Turn().Text("first: "+long).Build(),
		larptest.Turn().Text("second: "+long).Build(),
		larptest.Turn().Text("A SUMMARY OF IT ALL").Build(),
	)
	rt := open(t, Config{Home: home, Provider: p, NoSession: true, Compactor: "summary"})
	for _, q := range []string{"one", "two"} {
		r, err := rt.Agent().PromptText(context.Background(), q)
		if err != nil {
			t.Fatal(err)
		}
		r.Wait()
	}
	r, err := rt.Agent().Compact(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res := r.Wait(); !res.Compacted || p.Calls() != 3 {
		t.Fatalf("compacted %v after %d model calls; want a summary from the third", res.Compacted, p.Calls())
	}
	var summary string
	for _, m := range rt.Agent().Messages() {
		if s, ok := m.(*contract.CompactionSummaryMessage); ok {
			summary = s.Summary
		}
	}
	if !strings.Contains(summary, "A SUMMARY OF IT ALL") {
		t.Errorf("summary %q", summary)
	}
}

func TestNewCompactor(t *testing.T) {
	cs := compaction.Settings{KeepRecentTokens: 1234}
	for _, name := range []string{"", "digest"} {
		if c, err := NewCompactor(name, cs); c != nil || err != nil {
			t.Errorf("%q: %v %v", name, c, err)
		}
	}
	c, err := NewCompactor("summary", cs)
	if s, ok := c.(*compaction.Summary); err != nil || !ok || s.KeepRecentTokens != 1234 {
		t.Errorf("summary: %#v %v", c, err)
	}
	if _, err := NewCompactor("magic", cs); err == nil || !strings.Contains(err.Error(), `not "magic"`) {
		t.Errorf("unknown: %v", err)
	}
}
