package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/goleak"

	"github.com/TangerineGlacier/larp/core/approval"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/settings"
)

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
	// Not interactive: nobody is asked, and the mode cannot be changed.
	if rt.Approvals() != nil || rt.ApprovalMode() != approval.ModeOff {
		t.Error("print-mode runtime has an approval prompter")
	}
	rt.SetApprovalMode(approval.ModeAsk)
	if rt.ApprovalMode() != approval.ModeOff {
		t.Error("SetApprovalMode changed a non-interactive runtime")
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
	if err := os.WriteFile(filepath.Join(home, settings.FileName), []byte(`{"approvalMode":"sometimes"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(context.Background(), Config{Home: home, CWD: t.TempDir(), Provider: p, NoSession: true, Interactive: true}); err == nil {
		t.Error("bad approvalMode accepted")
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

func TestApprovalSettings(t *testing.T) {
	home := t.TempDir()
	p := larptest.NewMockProvider()
	rt := open(t, Config{Home: home, Provider: p, NoSession: true, Interactive: true})
	if rt.Approvals() == nil || rt.ApprovalMode() != approval.ModeAsk {
		t.Fatalf("interactive default mode %q", rt.ApprovalMode())
	}
	rt.SetApprovalMode(approval.ModeRisky)
	if err := rt.SaveApprovalMode(); err != nil {
		t.Fatal(err)
	}
	rt.ResetApprovals()
	// New sessions start in the saved mode, unless the configuration names one.
	if m := open(t, Config{Home: home, Provider: p, NoSession: true, Interactive: true}).ApprovalMode(); m != approval.ModeRisky {
		t.Errorf("saved mode not used: %q", m)
	}
	if m := open(t, Config{Home: home, Provider: p, NoSession: true, Interactive: true, Approval: approval.ModeOff}).ApprovalMode(); m != approval.ModeOff {
		t.Errorf("configured mode not used: %q", m)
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
