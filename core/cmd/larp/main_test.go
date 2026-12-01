package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/session"
)

// Tests do not depend on the local model servers this machine runs (llama.cpp, LM Studio,
// Ollama): discovery is off unless a test turns it on.
func init() { _ = os.Setenv("LARP_NO_LOCAL_DISCOVERY", "1") }

type result struct {
	out, errOut string
	code        int
	err         error
}

// larp runs the command with an isolated home and no provider keys.
func larp(t *testing.T, home, stdin string, args ...string) result {
	t.Helper()
	for _, p := range bifrostx.Providers() {
		if env := bifrostx.EnvVar(p); env != "" {
			t.Setenv(env, "")
		}
	}
	var out, errOut bytes.Buffer
	code := 0
	cmd := newRootCmd(strings.NewReader(stdin), stdin != "", &out, &errOut, &code)
	cmd.SetArgs(resumeArgs(append([]string{"--home", home}, args...)))
	cmd.SetOut(&errOut)
	cmd.SetErr(&errOut)
	err := cmd.ExecuteContext(context.Background())
	return result{out.String(), errOut.String(), code, err}
}

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "script.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const hello = "../../examples/scripts/hello.json"

func TestPrintText(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	r := larp(t, home, "", "-p", "--mock", hello, "-C", cwd, "look around")
	if r.err != nil || r.code != 0 || r.out != "The workspace is ready.\n" {
		t.Fatalf("%+v", r)
	}
	// The session was saved for this directory.
	list, err := session.NewJSONL(home, session.Options{}).List(context.Background(), contract.ListFilter{CWD: cwd})
	if err != nil || len(list) != 1 || list[0].FirstUserText != "look around" {
		t.Errorf("sessions %+v %v", list, err)
	}
}

// fang adds a completion subcommand; a message must still not be taken for a subcommand.
func TestMessageWithSubcommands(t *testing.T) {
	var out, errOut bytes.Buffer
	code := 0
	cmd := newRootCmd(strings.NewReader(""), false, &out, &errOut, &code)
	cmd.AddCommand(&cobra.Command{Use: "completion"})
	cmd.SetArgs([]string{"--home", t.TempDir(), "-p", "--mock", hello, "-C", t.TempDir(), "look around"})
	cmd.SetOut(&errOut)
	cmd.SetErr(&errOut)
	if err := cmd.ExecuteContext(context.Background()); err != nil || out.String() != "The workspace is ready.\n" {
		t.Fatalf("%v %q %q", err, out.String(), errOut.String())
	}
}

func TestPrintJSON(t *testing.T) {
	r := larp(t, t.TempDir(), "", "-p", "--mode", "json", "--mock", hello, "-C", t.TempDir(), "hi")
	if r.err != nil || r.code != 0 {
		t.Fatalf("%+v", r)
	}
	sc := bufio.NewScanner(strings.NewReader(r.out))
	sc.Buffer(nil, 1<<20)
	var types []string
	for sc.Scan() {
		var line struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			t.Fatalf("not JSON: %s", sc.Text())
		}
		types = append(types, line.Type)
	}
	if len(types) < 4 || types[0] != "session" || types[1] != "agent_start" || types[len(types)-1] != "agent_end" {
		t.Errorf("lines %v", types)
	}
	if !strings.Contains(r.out, `"toolName":"ls"`) {
		t.Error("the tool call is not in the event stream")
	}
}

// Messages are sent in turn; piped stdin joins the first; -c continues the latest session in the
// directory; -r resumes by ID.
func TestMessagesContinueResume(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	twice := script(t, `{"turns":[{"text":"one"},{"text":"two"},{"text":"three"}]}`)
	r := larp(t, home, "piped context\n", "-p", "--mock", twice, "-C", cwd, "first", "second")
	if r.err != nil || r.out != "two\n" {
		t.Fatalf("%+v", r)
	}
	store := session.NewJSONL(home, session.Options{})
	list, _ := store.List(context.Background(), contract.ListFilter{CWD: cwd})
	if len(list) != 1 {
		t.Fatalf("sessions %+v", list)
	}
	first, err := store.Open(context.Background(), list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	fm, _, _ := first.BuildContext()
	if u := firstUser(fm); u != "first\n\npiped context" {
		t.Errorf("first message %q", u)
	}
	r = larp(t, home, "", "-p", "-c", "--mock", twice, "-C", cwd, "again")
	if r.err != nil || r.out != "one\n" {
		t.Fatalf("continue: %+v", r)
	}
	s, err := store.Open(context.Background(), list[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	msgs, _, _ := s.BuildContext()
	if users := countUsers(msgs); users != 3 {
		t.Errorf("the continued session has %d user messages, want 3", users)
	}
	if r := larp(t, home, "", "-p", "-r", list[0].ID, "--mock", twice, "-C", cwd, "more"); r.err != nil || r.out != "one\n" {
		t.Errorf("resume: %+v", r)
	}
	if r := larp(t, home, "", "-p", "-r", list[0].Path, "--mock", twice, "-C", cwd, "by path"); r.err != nil {
		t.Errorf("resume by path: %+v", r)
	}
	if r := larp(t, home, "", "-p", "-c", "--mock", twice, "-C", t.TempDir(), "x"); r.err == nil || !strings.Contains(r.err.Error(), "no session") {
		t.Errorf("continue with nothing to continue: %+v", r)
	}
	// --no-session writes nothing.
	other := t.TempDir()
	if r := larp(t, home, "", "-p", "--no-session", "--mock", twice, "-C", other, "x"); r.err != nil {
		t.Fatalf("no session: %+v", r)
	}
	if list, _ := store.List(context.Background(), contract.ListFilter{CWD: other}); len(list) != 0 {
		t.Errorf("--no-session saved %d sessions", len(list))
	}
}

func countUsers(msgs contract.Messages) int {
	n := 0
	for _, m := range msgs {
		if _, ok := m.(*contract.UserMessage); ok {
			n++
		}
	}
	return n
}

func TestFailedRunExitsNonZero(t *testing.T) {
	failing := script(t, `{"turns":[{"error":{"message":"overloaded","code":"overloaded"}}]}`)
	r := larp(t, t.TempDir(), "", "-p", "--mock", failing, "-C", t.TempDir(), "hi")
	if r.err != nil || r.code != 1 || r.out != "" || !strings.Contains(r.errOut, "overloaded") {
		t.Errorf("%+v", r)
	}
	// In JSON mode the error is in the event stream, and the exit code still says it failed.
	r = larp(t, t.TempDir(), "", "-p", "--mode", "json", "--mock", failing, "-C", t.TempDir(), "hi")
	if r.code != 1 || !strings.Contains(r.out, `"agent_end"`) {
		t.Errorf("json: %+v", r)
	}
}

func TestFlagErrors(t *testing.T) {
	home := t.TempDir()
	cases := map[string][]string{
		"no -p":              {"--mock", hello, "hi"},
		"bad mode":           {"-p", "--mode", "yaml", "--mock", hello, "hi"},
		"no message":         {"-p", "--mock", hello},
		"continue + resume":  {"-p", "-c", "-r", "x", "hi"},
		"no-session + -c":    {"-p", "--no-session", "-c", "hi"},
		"bad thinking":       {"-p", "--thinking", "huge", "hi"},
		"mock + model":       {"-p", "--mock", hello, "--model", "anthropic/claude-sonnet-5-5", "hi"},
		"bad compactor":      {"-p", "--mock", hello, "--compactor", "magic", "hi"},
		"no key":             {"-p", "hi"},
		"typo":               {"-p", "--model", "anthropic/claude-sonet-5-5", "hi"},
		"bad resume":         {"-p", "-r", "does-not-exist", "hi"},
		"pick in print mode": {"-p", "--mock", hello, "hi", "--resume"},
		"pick + continue":    {"-c", "-r", "--mock", hello},
		"pick + no-session":  {"--no-session", "--resume", "--mock", hello},
		"pick + message":     {"--mock", hello, "hi", "-r"},
		"bad permission":     {"-p", "--permission-mode", "risky", "--mock", hello, "hi"},
		"approve-tty in TUI": {"--approve-tty", "--mock", hello, "hi"},
	}
	for name, args := range cases {
		if r := larp(t, home, "", append(args, "-C", t.TempDir())...); r.err == nil {
			t.Errorf("%s: no error (%+v)", name, r)
		}
	}
	if r := larp(t, home, "", "-p", "--model", "anthropic/claude-sonet-5-5", "hi"); r.err == nil || !strings.Contains(r.err.Error(), "did you mean") {
		t.Errorf("typo message: %+v", r)
	}
}

// TestInteractiveNeedsATerminal: without -p and with stdout not a terminal, larp refuses before
// starting the UI. Under go test stdout is a pipe, so the "no -p" case of TestFlagErrors used to
// rely on the UI failing to start, which on Windows it does not: it took over the CI console and
// hung the job (CORE-109).
func TestInteractiveNeedsATerminal(t *testing.T) {
	if stdoutIsTerminal() {
		t.Skip("stdout is a terminal")
	}
	home := t.TempDir()
	r := larp(t, home, "", "--mock", hello, "-C", t.TempDir(), "hi")
	if r.err == nil || !strings.Contains(r.err.Error(), "needs a terminal") || !strings.Contains(r.err.Error(), "larp -p") {
		t.Errorf("no terminal: %+v", r)
	}
	// Commands that only print still work when redirected.
	if r := larp(t, home, "", "--show-policy", "-C", t.TempDir()); r.err != nil {
		t.Errorf("--show-policy: %v", r.err)
	}
	if r := larp(t, home, "", "--list-tiers"); r.err != nil {
		t.Errorf("--list-tiers: %v", r.err)
	}
}

// With a key, a real model is chosen and opened; the run then fails at the request (no network
// here: the base URL is unreachable), which is reported like any provider error.
func TestRealModelIsResolved(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"defaultThinkingLevel":"low"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := bifrostx.New(bifrostx.Config{Keys: map[string]string{"anthropic": "sk-test"}, BaseURLs: map[string]string{"anthropic": "http://127.0.0.1:1"}})
	prev := bifrostx.Default()
	bifrostx.SetDefault(c)
	defer c.Close()
	defer func() {
		// The run's app.UseCredentials made its own client from c's configuration; close it too.
		if d := bifrostx.Default(); d != c && d != prev {
			d.Close()
		}
		bifrostx.SetDefault(prev)
	}()
	for _, p := range bifrostx.Providers() {
		if env := bifrostx.EnvVar(p); env != "" {
			t.Setenv(env, "")
		}
	}
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	var out, errOut bytes.Buffer
	code := 0
	cmd := newRootCmd(strings.NewReader(""), false, &out, &errOut, &code)
	cmd.SetArgs([]string{"--home", home, "-p", "--mode", "json", "-C", t.TempDir(), "hi"})
	cmd.SetErr(&errOut)
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code != 1 || !strings.Contains(out.String(), `"model":"claude-opus-5-5"`) || !strings.Contains(out.String(), `"provider":"anthropic"`) {
		t.Errorf("code %d, output %s", code, out.String())
	}
}

func firstUser(msgs contract.Messages) string {
	for _, m := range msgs {
		if u, ok := m.(*contract.UserMessage); ok {
			return u.Content.Text()
		}
	}
	return ""
}

func TestShowPolicy(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	r := larp(t, home, "", "--show-policy", "-C", cwd)
	if r.err != nil || !strings.Contains(r.out, "built-in defaults") || !strings.Contains(r.out, `"permission"`) {
		t.Fatalf("defaults: %+v", r)
	}

	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, "settings.json"), `{"decide":{"backends":{"local":{"type":"chat","provider":"ollama","model":"qwen3.5"}}}}`)
	write(filepath.Join(home, "hooks.json"), `{"hooks":{"permission":{"mode":"on","tiers":["local"],"timeout":"2s"}}}`)
	write(filepath.Join(cwd, ".larp", "hooks.json"), `{"hooks":{"permission":{"mode":"shadow"},"route":{"mode":"on"}}}`)
	r = larp(t, home, "", "--show-policy", "-C", cwd)
	if r.err != nil {
		t.Fatalf("%+v", r)
	}
	for _, want := range []string{
		filepath.Join(home, "hooks.json"), filepath.Join(cwd, ".larp", "hooks.json"),
		`"local"`, `"timeout": "2s"`, "# warning: ", `mode "on" is looser than the user's "shadow"`,
	} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	// The project's shadow replaced the user's on.
	var body strings.Builder
	for _, line := range strings.Split(r.out, "\n") {
		if !strings.HasPrefix(line, "#") {
			body.WriteString(line + "\n")
		}
	}
	var got struct {
		Hooks map[string]struct{ Mode string } `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(body.String()), &got); err != nil || got.Hooks["permission"].Mode != "shadow" || got.Hooks["route"].Mode != "shadow" {
		t.Errorf("%+v %v", got, err)
	}

	// An unknown backend name in the policy is an error.
	write(filepath.Join(home, "hooks.json"), `{"hooks":{"permission":{"tiers":["ghost"]}}}`)
	if r := larp(t, home, "", "--show-policy", "-C", cwd); r.err == nil || !strings.Contains(r.err.Error(), "ghost") {
		t.Errorf("unknown backend: %+v", r)
	}
	// And so is an invalid backend in settings.json.
	write(filepath.Join(home, "settings.json"), `{"decide":{"backends":{"bad":{"type":"system-one"}}}}`)
	if r := larp(t, home, "", "--show-policy"); r.err == nil || !strings.Contains(r.err.Error(), "decide.backends.bad") {
		t.Errorf("invalid backend: %+v", r)
	}
}

func TestDecisionsExport(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	store := session.NewJSONL(home, session.Options{})
	s, err := store.Create(context.Background(), contract.CreateOptions{CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	log := decisionlog.New(s)
	id, err := log.Record(context.Background(), &decisionlog.Record{Hook: "permission", Action: "ask", Reason: "external", Subject: decisionlog.Subject{ToolCallID: "c1"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := log.Outcome(context.Background(), decisionlog.Outcome{DecisionID: id, Kind: decisionlog.OutcomeUserApproved}); err != nil {
		t.Fatal(err)
	}

	check := func(r result) {
		t.Helper()
		if r.err != nil {
			t.Fatalf("%+v", r)
		}
		lines := strings.Split(strings.TrimSpace(r.out), "\n")
		var got struct {
			ID, Hook, Action string
			Subject          struct{ ToolCallID string }
			Outcomes         []struct{ Kind string }
		}
		if len(lines) != 1 || json.Unmarshal([]byte(lines[0]), &got) != nil || got.ID != id || got.Hook != "permission" ||
			got.Subject.ToolCallID != "c1" || len(got.Outcomes) != 1 || got.Outcomes[0].Kind != "user_approved" {
			t.Errorf("output %q", r.out)
		}
	}
	check(larp(t, home, "", "decisions", s.Header().ID))
	check(larp(t, home, "", "decisions", session.Path(s)))

	for name, args := range map[string][]string{
		"no argument":     {"decisions"},
		"unknown session": {"decisions", "no-such-session"},
		"missing file":    {"decisions", filepath.Join(home, "missing.jsonl")},
	} {
		if r := larp(t, home, "", args...); r.err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestDecisionLayerWiring(t *testing.T) {
	cwd := t.TempDir()

	// A policy file with a mistake stops the run, with the file and line.
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "hooks.json"), []byte("{\n  \"hooks\": {\n    \"permision\": {}\n  }\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := larp(t, home, "", "-p", "--mock", hello, "-C", cwd, "hi")
	if r.err == nil || !strings.Contains(r.err.Error(), "hooks.json:3") || !strings.Contains(r.err.Error(), "permision") {
		t.Errorf("bad policy: %+v", r)
	}

	// A configured hook in shadow mode runs and changes nothing. Every hook has an implementation
	// now (the tools hook since CORE-117), so none is reported as missing.
	home = t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "hooks.json"), []byte(`{"hooks":{"tools":{"mode":"shadow","tiers":["local"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"decide":{"backends":{"local":{"type":"chat","provider":"ollama","model":"x"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = larp(t, home, "", "-p", "--mode", "json", "--mock", hello, "-C", cwd, "hi")
	if r.err != nil || r.code != 0 || !strings.Contains(r.out, `"type":"agent_end"`) {
		t.Fatalf("run with a configured hook: %+v", r)
	}
	if strings.Contains(r.errOut, "configured but not implemented") {
		t.Errorf("the tools hook was reported as missing:\n%s", r.errOut)
	}

	// A tier that names no backend is an error, as in --show-policy.
	home = t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "hooks.json"), []byte(`{"hooks":{"permission":{"mode":"shadow","tiers":["nowhere"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r = larp(t, home, "", "-p", "--mock", hello, "-C", cwd, "hi")
	if r.err == nil || !strings.Contains(r.err.Error(), "nowhere") {
		t.Errorf("unknown tier: %+v", r)
	}
}

// permissionScript makes the model run a command that changes a file, then a command that no
// mode may run.
func permissionScript(t *testing.T) string {
	t.Helper()
	return script(t, `{"turns":[
		{"text":"writing","toolCalls":[
			{"name":"bash","args":{"command":"echo hi > made.txt"}},
			{"name":"bash","args":{"command":"rm -rf ~"}}]},
		{"text":"done"}]}`)
}

func TestPermissionModes(t *testing.T) {
	// By default a call that changes things asks, and print mode has no one to ask: the call
	// is refused and the model is told so. Whatever the mode, the hard deny rule holds.
	for _, tc := range []struct {
		name      string
		args      []string
		settings  string
		wantFile  bool
		wantAsked bool
	}{
		{"default is ask", nil, "", false, true},
		{"explicit ask", []string{"--permission-mode", "ask"}, "", false, true},
		{"off", []string{"--permission-mode", "off"}, "", true, false},
		{"off in settings", nil, `{"permissions":{"mode":"off"}}`, true, false},
		{"the flag wins over settings", []string{"--permission-mode", "ask"}, `{"permissions":{"mode":"off"}}`, false, true},
		{"a rule covers the command", nil, `{"permissions":{"allow":["bash(echo)"]}}`, true, false}, // its redirect is inside the directory
	} {
		t.Run(tc.name, func(t *testing.T) {
			home, cwd := t.TempDir(), t.TempDir()
			if tc.settings != "" {
				if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(tc.settings), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			args := append([]string{"-p", "--mode", "json", "--mock", permissionScript(t), "-C", cwd}, tc.args...)
			r := larp(t, home, "", append(args, "go")...)
			if r.err != nil || r.code != 0 {
				t.Fatalf("%+v", r)
			}
			_, err := os.Stat(filepath.Join(cwd, "made.txt"))
			if (err == nil) != tc.wantFile {
				t.Errorf("made.txt exists=%v, want %v", err == nil, tc.wantFile)
			}
			if got := strings.Contains(r.out, "no one can be asked"); got != tc.wantAsked {
				t.Errorf("the call was refused for want of an approver = %v, want %v", got, tc.wantAsked)
			}
			if !strings.Contains(r.out, "recursive removal of the home directory") || !strings.Contains(r.out, "every permission mode") {
				t.Error("rm -rf ~ must be refused in every mode")
			}
		})
	}
}

func TestPermissionFlagAndSettingsErrors(t *testing.T) {
	r := larp(t, t.TempDir(), "", "-p", "--mock", hello, "-C", t.TempDir(), "--permission-mode", "yolo", "hi")
	if r.err == nil || !strings.Contains(r.err.Error(), "ask, auto or off") {
		t.Errorf("bad flag: %+v", r)
	}
	home := t.TempDir()
	for _, bad := range []string{`{"permissions":{"mode":"yolo"}}`, `{"permissions":{"allow":["bash(x"]}}`, `{"permissions":{"deny":["edit(x)"]}}`} {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if r := larp(t, home, "", "-p", "--mock", hello, "-C", t.TempDir(), "hi"); r.err == nil || !strings.Contains(r.err.Error(), "permissions") {
			t.Errorf("%s: %+v", bad, r)
		}
	}
}

func TestProjectDenyRulesAndWarnings(t *testing.T) {
	cwd := t.TempDir()
	if err := os.MkdirAll(filepath.Join(cwd, ".larp"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A project can deny, and cannot loosen: its mode and allow rules are ignored.
	proj := `{"permissions":{"deny":["bash(echo)"],"mode":"off","allow":["bash"]}}`
	if err := os.WriteFile(filepath.Join(cwd, ".larp", "settings.json"), []byte(proj), 0o600); err != nil {
		t.Fatal(err)
	}
	r := larp(t, t.TempDir(), "", "-p", "--mode", "json", "--mock", permissionScript(t), "-C", cwd, "-v", "go")
	if r.err != nil || r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if !strings.Contains(r.out, `permission rule \"bash(echo)\" in the project's settings`) {
		t.Errorf("the project's deny rule did not apply:\n%s", r.out)
	}
	if !strings.Contains(r.errOut, "permissions.mode is ignored") || !strings.Contains(r.errOut, "permissions.allow is ignored") {
		t.Errorf("no warning about the ignored keys: %s", r.errOut)
	}
	if _, err := os.Stat(filepath.Join(cwd, "made.txt")); err == nil {
		t.Error("the project's allow rule was obeyed")
	}
}

func TestAutoModeWithAnUnreachableClassifierAsks(t *testing.T) {
	// The permission hook is on and asks a llama-server that is not there. A classifier that fails
	// must never allow anything: the call is asked about, nobody can be asked in print mode, and the
	// failure is on record.
	home, cwd := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "hooks.json"), []byte(`{"hooks":{"permission":{"mode":"on","tiers":["down"],"timeout":"3s"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"decide":{"backends":{"down":{"type":"llama-server","url":"http://127.0.0.1:1","model":"x"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := larp(t, home, "", "-p", "--mode", "json", "--permission-mode", "auto", "--mock", permissionScript(t), "-C", cwd, "go")
	if r.err != nil || r.code != 0 {
		t.Fatalf("%+v", r)
	}
	if _, err := os.Stat(filepath.Join(cwd, "made.txt")); err == nil {
		t.Error("the call ran with no classifier to approve it")
	}
	if !strings.Contains(r.out, "no one can be asked") {
		t.Error("the call was not put to the user")
	}
	var found bool
	for _, line := range strings.Split(r.out, "\n") {
		if !strings.Contains(line, `"type":"decision"`) {
			continue
		}
		var d contract.DecisionMade
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Fatal(err)
		}
		if d.Hook == "permission" && d.Action == "ask" && !d.Acted && d.Error != "" {
			found = true
		}
	}
	if !found {
		t.Errorf("no decision event with the classifier's failure:\n%s", r.out)
	}
}

func TestHelpers(t *testing.T) {
	if got := (exitError{130}).Error(); got != "exit status 130" {
		t.Errorf("exitError = %q", got)
	}
	_ = stdinPiped() // a pipe or a terminal, depending on how the tests run; it must not panic
}

// TestListTiers: --list-tiers shows each tier's model with its context window and prices from
// the catalog, and the session's model for a tier settings.json leaves out (CORE-105).
func TestListTiers(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"models":{"tiers":{"small":"anthropic/claude-sonnet-5-5:low","frontier":"anthropic/claude-opus-5-5:high"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	r := larp(t, home, "", "--list-tiers", "--model", "anthropic/claude-opus-5-5")
	if r.err != nil || r.errOut != "" {
		t.Fatalf("%+v", r)
	}
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[0], "TIER") || !strings.Contains(lines[0], "CONTEXT") {
		t.Fatalf("output:\n%s", r.out)
	}
	sonnet, _ := catalog.Lookup("anthropic", "claude-sonnet-5-5")
	price := fmt.Sprintf("%.2f", sonnet.Pricing.InputPerMTok)
	for i, want := range [][]string{
		{"small", "anthropic/claude-sonnet-5-5:low", shortTokens(sonnet.ContextWindow), price, "models.tiers.small"},
		{"mid", "anthropic/claude-opus-5-5", "not set: the session's model"},
		{"frontier", "anthropic/claude-opus-5-5:high", "models.tiers.frontier"},
	} {
		for _, w := range want {
			if !strings.Contains(lines[i+1], w) {
				t.Errorf("line %d lacks %q: %s", i+1, w, lines[i+1])
			}
		}
	}
	// No session model (no key, no --model): the unset tier says so, with a warning.
	r = larp(t, home, "", "--list-tiers")
	if r.err != nil || !strings.Contains(r.errOut, "warning: no session model") || !strings.Contains(r.out, "mid       none") {
		t.Errorf("%+v", r)
	}
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"models":{"tiers":{"mid":"anthropic/claude-sonet-5-5"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if r = larp(t, home, "", "--list-tiers"); r.err == nil || !strings.Contains(r.err.Error(), "models.tiers.mid") {
		t.Errorf("bad tier: %+v", r)
	}
}

func TestShortTokens(t *testing.T) {
	for n, want := range map[int]string{999: "999", 200_000: "200K", 1_000_000: "1M", 1_048_576: "1M", 2_500_000: "2.5M"} {
		if got := shortTokens(n); got != want {
			t.Errorf("shortTokens(%d) = %q, want %q", n, got, want)
		}
	}
}

// CORE-114: --mode json ends each run with agent_end carrying the run's cache statistics.
func TestPrintJSONReportsCacheStats(t *testing.T) {
	s := script(t, `{"turns":[
		{"text":"one","toolCalls":[{"name":"ls","args":{}}],"usage":{"input":100,"output":5,"cacheWrite":900}},
		{"text":"two","usage":{"input":100,"output":5,"cacheRead":900}}]}`)
	r := larp(t, t.TempDir(), "", "-p", "--mode", "json", "--mock", s, "-C", t.TempDir(), "go")
	if r.err != nil || r.code != 0 {
		t.Fatalf("%+v", r)
	}
	lines := strings.Split(strings.TrimSpace(r.out), "\n")
	var end contract.AgentEnd
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &end); err != nil || end.Reason != contract.EndCompleted {
		t.Fatalf("last line %q: %v", lines[len(lines)-1], err)
	}
	want := contract.CacheStats{PromptTokens: 2000, ReadTokens: 900, WriteTokens: 900, HitRatio: 0.45}
	if end.Cache == nil || *end.Cache != want {
		t.Errorf("agent_end cache %+v, want %+v", end.Cache, want)
	}
}

func TestOpenLogRotates(t *testing.T) {
	home := t.TempDir()
	f, path, err := openLog(home)
	if err != nil || path != filepath.Join(home, "logs", "larp.log") {
		t.Fatalf("openLog: %q %v", path, err)
	}
	if _, err := f.WriteString(strings.Repeat("x", maxLogBytes+1)); err != nil {
		t.Fatal(err)
	}
	f.Close()
	f, _, err = openLog(home) // over the limit: moved to larp.log.1, a new one started
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if st, err := os.Stat(path + ".1"); err != nil || st.Size() <= maxLogBytes {
		t.Errorf("rotated file: %v", err)
	}
	if st, err := os.Stat(path); err != nil || st.Size() != 0 {
		t.Errorf("new log: %v", err)
	}
	t.Setenv("LARP_HOME", t.TempDir())
	if f, p, err := openLog(""); err != nil || !strings.HasPrefix(p, os.Getenv("LARP_HOME")) {
		t.Errorf("default home: %q %v", p, err)
	} else {
		f.Close()
	}
}

func TestWarnTee(t *testing.T) {
	var buf strings.Builder
	var warned []string
	logger := slog.New(warnTee{Handler: slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}), warn: func(s string) { warned = append(warned, s) }})
	logger.Debug("quiet")
	logger.Info("also quiet")
	logger.With("skill", "x").Warn("bad skill", "line", 3)
	logger.WithGroup("g").Error("broken")
	if len(warned) != 2 || warned[0] != "bad skill skill=x line=3" && warned[0] != "bad skill line=3" || warned[1] != "broken" {
		t.Errorf("warned %q", warned)
	}
	for _, want := range []string{"quiet", "also quiet", "bad skill", "broken"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log lacks %q:\n%s", want, buf.String())
		}
	}
}

// TestResumeArgs: a bare --resume or -r (last, or before another flag) means "choose"; one
// followed by a value keeps it; arguments after "--" are left alone.
func TestResumeArgs(t *testing.T) {
	pick := "--resume=" + pickSession
	cases := []struct{ in, want []string }{
		{[]string{"--resume"}, []string{pick}},
		{[]string{"-r", "-m", "x"}, []string{pick, "-m", "x"}},
		{[]string{"--resume", "abc"}, []string{"--resume", "abc"}},
		{[]string{"-r", "abc", "hi"}, []string{"-r", "abc", "hi"}},
		{[]string{"--resume=abc"}, []string{"--resume=abc"}},
		{[]string{"hi", "--", "-r"}, []string{"hi", "--", "-r"}},
	}
	for _, c := range cases {
		if got := resumeArgs(c.in); !slices.Equal(got, c.want) {
			t.Errorf("resumeArgs(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestPickSessionErrors: the bare --resume's refusals say why.
func TestPickSessionErrors(t *testing.T) {
	home := t.TempDir()
	for args, want := range map[string]string{
		"-p --mock " + hello + " hi --resume": "needs the interactive UI",
		"--mock " + hello + " hi -r":          "cannot take a message",
	} {
		r := larp(t, home, "", append(strings.Fields(args), "-C", t.TempDir())...)
		if r.err == nil || !strings.Contains(r.err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, r.err, want)
		}
	}
}

// TestReadMessagesStopsOnInterrupt: ctrl+c while print mode reads a pipe that never closes ends
// the read (larp exits 130) instead of waiting on the pipe forever.
func TestReadMessagesStopsOnInterrupt(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close() // open: the pipe never ends
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := readMessages(ctx, []string{"hi"}, r, true, true)
		done <- err
	}()
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	// A pipe that ends is read as before.
	msgs, err := readMessages(context.Background(), []string{"task"}, strings.NewReader("piped\n"), true, true)
	if err != nil || len(msgs) != 1 || msgs[0] != "task\n\npiped" {
		t.Errorf("%q %v", msgs, err)
	}
}
