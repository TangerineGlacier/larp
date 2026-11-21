package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/session"
)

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
	cmd.SetArgs(append([]string{"--home", home}, args...))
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
		"no -p":             {"--mock", hello, "hi"},
		"bad mode":          {"-p", "--mode", "yaml", "--mock", hello, "hi"},
		"no message":        {"-p", "--mock", hello},
		"continue + resume": {"-p", "-c", "-r", "x", "hi"},
		"no-session + -c":   {"-p", "--no-session", "-c", "hi"},
		"bad thinking":      {"-p", "--thinking", "huge", "hi"},
		"mock + model":      {"-p", "--mock", hello, "--model", "anthropic/claude-sonnet-5-5", "hi"},
		"bad compactor":     {"-p", "--mock", hello, "--compactor", "magic", "hi"},
		"no key":            {"-p", "hi"},
		"typo":              {"-p", "--model", "anthropic/claude-sonet-5-5", "hi"},
		"bad resume":        {"-p", "-r", "does-not-exist", "hi"},
		"bad approve":       {"--approve", "sometimes", "--mock", hello, "hi"},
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
	defer bifrostx.SetDefault(prev)
	defer c.Close()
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

func TestHelpers(t *testing.T) {
	if got := (exitError{130}).Error(); got != "exit status 130" {
		t.Errorf("exitError = %q", got)
	}
	_ = stdinPiped() // a pipe or a terminal, depending on how the tests run; it must not panic
}
