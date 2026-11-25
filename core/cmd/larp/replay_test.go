package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/tool"
)

// recordedResult is what the original tool returned; replay must serve it back.
const recordedResult = "recorded-result: the original run said this"

// recordSession runs a two-prompt conversation with a tool and returns the session file.
func recordSession(t *testing.T, home string) string {
	t.Helper()
	ctx := context.Background()
	store := session.NewJSONL(home, session.Options{})
	cwd := t.TempDir()
	sess, err := store.Create(ctx, contract.CreateOptions{CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	type params struct {
		Text string `json:"text"`
	}
	echo := tool.New(contract.ToolSpec{Name: "echo", Description: "Echo.", InputSchema: json.RawMessage(
		`{"type":"object","properties":{"text":{"type":"string"}},"required":["text"]}`)},
		func(_ context.Context, p params, _ *contract.ToolContext) (contract.ToolResult, error) {
			return tool.Text(recordedResult + " " + p.Text), nil
		})
	reg, err := tool.NewRegistry(echo)
	if err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(
		larptest.Turn().Text("looking").ToolCallID("call_a", "echo", `{"text":"one"}`).ToolCallID("call_b", "echo", `{"text":"two"}`).Usage(100, 20).Build(),
		larptest.Turn().Text("first answer").Usage(150, 10).Build(),
		larptest.Turn().ToolCallID("call_c", "echo", `{"text":"three"}`).Build(),
		larptest.Turn().Text("second answer").Build(),
	)
	a, err := agent.New(agent.Options{Provider: p, Tools: reg, Session: sess, CWD: cwd})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, msg := range []string{"first task", "second task"} {
		r, err := a.PromptText(ctx, msg)
		if err != nil {
			t.Fatal(err)
		}
		r.Wait()
	}
	list, err := store.List(ctx, contract.ListFilter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("list %v %v", list, err)
	}
	return list[0].Path
}

// probeBuilders is a permission hook and an errors hook that ask one question each, record the
// decision, and would block if they acted.
func probeBuilders(states *[]string, mu *sync.Mutex) map[policy.Hook]decide.Builder {
	build := func(api contract.ExtensionAPI, d decide.Deps) error {
		decideOn := func(ctx context.Context, state string, subject decisionlog.Subject) {
			req := &contract.ClassifyRequest{
				State: json.RawMessage(state),
				Questions: contract.Questions{"risky": &contract.BoolQuestion{
					Instructions: "Is it risky?", Criteria: contract.BoolCriteria{True: "risky", False: "fine"},
				}},
			}
			res, err := d.Classifier.Classify(ctx, req)
			rec := decisionlog.Record{Hook: string(d.Hook), Action: "allow", Acted: d.Policy.Acts(), Subject: subject, Classification: res}
			if err != nil {
				rec.Action, rec.Acted, rec.Error = "none", false, err.Error()
			}
			_, _ = d.Log.Record(ctx, &rec)
		}
		switch d.Hook {
		case policy.HookPermission:
			api.BeforeToolCall(func(ctx context.Context, c contract.ToolCallInfo) (contract.BeforeDecision, error) {
				decideOn(ctx, `{"tool":"`+c.ToolName+`"}`, decisionlog.Subject{ToolCallID: c.ToolCallID, Turn: c.Turn, RunID: c.RunID})
				if d.Policy.Acts() {
					return contract.BeforeDecision{Block: true, Reason: "an acting hook would block"}, nil
				}
				return contract.BeforeDecision{}, nil
			})
		case policy.HookErrors:
			api.AfterToolCall(func(ctx context.Context, c contract.ToolCallInfo, r contract.ToolResult) (*contract.ResultOverride, error) {
				mu.Lock()
				*states = append(*states, r.Content.Text())
				mu.Unlock()
				state, _ := json.Marshal(map[string]string{"result": r.Content.Text()})
				decideOn(ctx, string(state), decisionlog.Subject{ToolCallID: c.ToolCallID, Turn: c.Turn, RunID: c.RunID})
				return nil, nil
			})
		}
		return nil
	}
	return map[policy.Hook]decide.Builder{policy.HookPermission: build, policy.HookErrors: build}
}

func replayHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"),
		[]byte(`{"decide":{"backends":{"local":{"type":"chat","provider":"ollama","model":"x"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return home
}

func withProbes(t *testing.T, mock contract.Classifier, states *[]string, mu *sync.Mutex) {
	t.Helper()
	oldB, oldO := decideBuilders, decideOpenBackend
	decideBuilders = probeBuilders(states, mu)
	decideOpenBackend = func(classify.BackendConfig) (contract.Classifier, error) { return mock, nil }
	t.Cleanup(func() { decideBuilders, decideOpenBackend = oldB, oldO })
}

func runReplayCmd(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := 0
	cmd := newRootCmd(strings.NewReader(""), false, &out, &errOut, &code)
	cmd.SetArgs(append([]string{"replay"}, args...))
	cmd.SetOut(&errOut)
	cmd.SetErr(&errOut)
	err = cmd.ExecuteContext(context.Background())
	return out.String(), errOut.String(), err
}

func writePolicy(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "hooks.json")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

const replayPolicy = `{"hooks":{
  "permission":{"mode":"on","tiers":["local"]},
  "errors":{"mode":"shadow","tiers":["local"]}
}}`

func TestReplayWritesShadowDecisionsForARecordedSession(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	home := replayHome(t)
	path := recordSession(t, home)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	var mu sync.Mutex
	mock := larptest.NewMockClassifier().Bool("risky", 0.83)
	withProbes(t, mock, &states, &mu)
	outFile := filepath.Join(t.TempDir(), "decisions.jsonl")

	stdout, stderr, err := runReplayCmd(t, path, "--home", home, "--policy", writePolicy(t, replayPolicy), "-o", outFile)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if stdout != "" {
		t.Errorf("stdout %q with -o", stdout)
	}
	if !strings.Contains(stderr, "replayed 2 prompts in 4 turns: 6 decisions (errors=3, permission=3)") {
		t.Errorf("summary:\n%s", stderr)
	}

	// One decision per recorded tool call for each of the two hooks, with the recorded call IDs.
	data, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	perHook := map[string][]string{}
	sc := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(sc) != 6 {
		t.Fatalf("%d lines:\n%s", len(sc), data)
	}
	for _, line := range sc {
		var d struct {
			Hook    string `json:"hook"`
			Acted   bool   `json:"acted"`
			Subject struct {
				ToolCallID string `json:"toolCallId"`
				Turn       int    `json:"turn"`
				RunID      string `json:"runId"`
			} `json:"subject"`
			Classification struct {
				Answers map[string]struct {
					Probability float64 `json:"probability"`
				} `json:"answers"`
			} `json:"classification"`
		}
		if err := json.Unmarshal([]byte(line), &d); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		if d.Acted {
			t.Errorf("a replayed decision acted: %s", line)
		}
		if p := d.Classification.Answers["risky"].Probability; p != 0.83 {
			t.Errorf("probability %v in %s", p, line)
		}
		if d.Subject.RunID == "" {
			t.Errorf("no run ID: %s", line)
		}
		perHook[d.Hook] = append(perHook[d.Hook], d.Subject.ToolCallID)
	}
	for _, h := range []string{"permission", "errors"} {
		if got := strings.Join(perHook[h], ","); got != "call_a,call_b,call_c" && got != "call_b,call_a,call_c" {
			t.Errorf("%s decided about calls %s", h, got)
		}
	}

	// The records plot with the script (the text chart needs only Python).
	// On Windows "python3" may be the Microsoft Store's stand-in, which only offers to install
	// Python, so the interpreter must answer --version first.
	if py, err := exec.LookPath("python3"); err == nil && exec.Command(py, "--version").Run() == nil {
		script := filepath.Join("..", "..", "..", "scripts", "plot-decisions.py")
		out, err := exec.Command(py, "-I", script, "--ascii", outFile).CombinedOutput()
		if err != nil {
			t.Fatalf("plot-decisions.py: %v\n%s", err, out)
		}
		if got := string(out); !strings.Contains(got, "permission") || !strings.Contains(got, "errors") || !strings.Contains(got, "n=3") {
			t.Errorf("chart:\n%s", got)
		}
	}

	// The tools returned what was recorded, and nothing was run or written.
	mu.Lock()
	defer mu.Unlock()
	if len(states) != 3 {
		t.Fatalf("%d results seen", len(states))
	}
	for _, s := range states {
		if !strings.HasPrefix(s, recordedResult) {
			t.Errorf("a replayed tool returned %q, not the recording", s)
		}
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Error("the recorded session was modified")
	}
	// The classifier saw the recorded results, not the original tool's output of a new run.
	var seen bool
	for _, req := range mock.Requests() {
		seen = seen || strings.Contains(string(req.State), recordedResult)
	}
	if !seen {
		t.Error("the classifier never saw a recorded tool result")
	}
}

func TestReplayToStdoutAndDefaultPolicy(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	home := replayHome(t)
	path := recordSession(t, home)
	if err := os.WriteFile(filepath.Join(home, "hooks.json"), []byte(replayPolicy), 0o600); err != nil {
		t.Fatal(err)
	}
	var states []string
	var mu sync.Mutex
	withProbes(t, larptest.NewMockClassifier().Bool("risky", 0.2), &states, &mu)
	stdout, stderr, err := runReplayCmd(t, path, "--home", home)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	if n := strings.Count(strings.TrimSpace(stdout), "\n") + 1; n != 6 {
		t.Errorf("%d decision lines on stdout:\n%s", n, stdout)
	}
}

func TestReplayErrors(t *testing.T) {
	t.Cleanup(func() { verifyNoLeaks(t) })
	home := replayHome(t)
	path := recordSession(t, home)
	var states []string
	var mu sync.Mutex
	withProbes(t, larptest.NewMockClassifier().Bool("risky", 0.2), &states, &mu)

	// A policy that asks nothing has nothing to replay.
	if _, _, err := runReplayCmd(t, path, "--home", home, "--policy", writePolicy(t, `{"hooks":{"permission":{"mode":"shadow"}}}`)); err == nil || !strings.Contains(err.Error(), "nothing to replay") {
		t.Errorf("no tiers: %v", err)
	}
	// A mistake in the policy file is reported with its place.
	if _, _, err := runReplayCmd(t, path, "--home", home, "--policy", writePolicy(t, "{\n\"hooks\": {\"permision\": {}}}")); err == nil || !strings.Contains(err.Error(), "permision") {
		t.Errorf("bad policy: %v", err)
	}
	if _, _, err := runReplayCmd(t, path, "--home", home, "--policy", filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Error("missing policy file")
	}
	if _, _, err := runReplayCmd(t, filepath.Join(t.TempDir(), "gone.jsonl"), "--home", home, "--policy", writePolicy(t, replayPolicy)); err == nil {
		t.Error("missing session")
	}

	// A recording that stops in the middle of a run diverges.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	cut := filepath.Join(t.TempDir(), "cut.jsonl")
	if err := os.WriteFile(cut, []byte(strings.Join(lines[:len(lines)-1], "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err = runReplayCmd(t, cut, "--home", home, "--policy", writePolicy(t, replayPolicy))
	if err == nil || !strings.Contains(err.Error(), "diverged from the recording") {
		t.Errorf("truncated recording: %v", err)
	}

	// A session without user messages has nothing to replay.
	empty, err := session.NewJSONL(home, session.Options{}).Create(context.Background(), contract.CreateOptions{CWD: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	_ = empty
	list, _ := session.NewJSONL(home, session.Options{}).List(context.Background(), contract.ListFilter{})
	for _, s := range list {
		if s.MessageCount == 0 {
			_, _, err = runReplayCmd(t, s.Path, "--home", home, "--policy", writePolicy(t, replayPolicy))
			if err == nil || !strings.Contains(err.Error(), "no user messages") {
				t.Errorf("empty session: %v", err)
			}
		}
	}
}
