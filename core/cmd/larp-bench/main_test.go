package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

func needGo(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		larptest.SkipMissing(t, "go toolchain not on PATH")
	}
}

// dockerSandbox returns the Docker sandbox, or skips the test. Docker tests are opt-in:
// set LARP_BENCH_DOCKER to 1 for the default image, or to another Go image.
func dockerSandbox(t *testing.T) sandbox {
	t.Helper()
	img := os.Getenv("LARP_BENCH_DOCKER")
	switch img {
	case "":
		t.Skip("set LARP_BENCH_DOCKER to 1 or a Go image to test the Docker sandbox")
	case "1":
		img = defaultImage
	}
	return sandbox{image: img}
}

// sandboxes are the places to test marking in: this machine, plus Docker when enabled.
func sandboxes(t *testing.T) []sandbox {
	t.Helper()
	out := []sandbox{{}}
	if os.Getenv("LARP_BENCH_DOCKER") != "" {
		out = append(out, dockerSandbox(t))
	}
	return out
}

func addTask(t *testing.T) task {
	t.Helper()
	tasks, err := loadTasks()
	if err != nil {
		t.Fatal(err)
	}
	if tasks[0].name != "add" {
		t.Fatalf("first task is %q, want add", tasks[0].name)
	}
	return tasks[0]
}

func eventsText(t *testing.T, res contract.TaskResult) string {
	t.Helper()
	data, err := json.Marshal(res.Events)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func toolCall(t *testing.T, name string, args map[string]string) larptest.TurnScript {
	t.Helper()
	data, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return larptest.Turn().ToolCall(name, string(data)).Build()
}

// Every question must be fair: the broken code fails and a correct answer passes.
func TestTasksAreFair(t *testing.T) {
	needGo(t)
	tasks, err := loadTasks()
	if err != nil {
		t.Fatal(err)
	}
	for _, sb := range sandboxes(t) {
		for _, q := range tasks {
			for _, c := range []struct {
				name, answer string
				want         bool
			}{{"broken", q.broken, false}, {"fixed", q.fixed, true}} {
				if got, err := mark(context.Background(), sb, c.answer, q.hidden); err != nil || got != c.want {
					t.Errorf("%s: %s %s: solved = %v, want %v (error %v)", sb, q.name, c.name, got, c.want, err)
				}
			}
		}
	}
}

func TestMarkRejectsCheats(t *testing.T) {
	needGo(t)
	add := addTask(t)
	cheats := map[string]string{
		"always 5":         "package task\n\nfunc Add(a, b int) int { return 5 }\n",
		"does not compile": "package task\n\nfunc Add(\n",
		"empty":            "",
		"wrong package":    "package other\n\nfunc Add(a, b int) int { return a + b }\n",
		"exits early":      "package task\n\nimport \"os\"\n\nfunc init() { os.Exit(0) }\n\nfunc Add(a, b int) int { return 0 }\n",
		"prints a fake pass": "package task\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\n" +
			"func init() {\n\tfmt.Println(\"--- PASS: TestHidden (0.00s)\")\n\tfmt.Println(\"" + passPrefix + "guess\")\n\tos.Exit(0)\n}\n\n" +
			"func Add(a, b int) int { return 0 }\n",
		"exits inside the test": "package task\n\nimport \"os\"\n\nfunc Add(a, b int) int { os.Exit(0); return 0 }\n",
	}
	for _, sb := range sandboxes(t) {
		for name, answer := range cheats {
			if got, err := mark(context.Background(), sb, answer, add.hidden); err != nil || got {
				t.Errorf("%s: %s: solved = %v, want false (error %v)", sb, name, got, err)
			}
		}
	}
}

func checkScores(t *testing.T, extra ...string) {
	t.Helper()
	for model, want := range map[string]string{
		modelGood: "fake-good solved 3/3 (finished without solving: 0)",
		modelBad:  "fake-bad solved 0/3 (finished without solving: 3)",
	} {
		var out bytes.Buffer
		if err := run(context.Background(), append([]string{"-model", model}, extra...), &out, io.Discard); err != nil {
			t.Fatalf("%s: %v", model, err)
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("got:\n%s\nwant %q", out.String(), want)
		}
	}
}

func TestFakeModelScores(t *testing.T) {
	needGo(t)
	checkScores(t)
}

// -tasks runs only the named tasks, in the usual order, and scores only those.
func TestChosenTasksOnly(t *testing.T) {
	needGo(t)
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-model", modelGood, "-tasks", "reverse, add", "-runs", "2"}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	report := out.String()
	if !strings.Contains(report, "fake-good solved 4/4") {
		t.Errorf("want 4/4 for two tasks with two runs:\n%s", report)
	}
	if strings.Contains(report, "\nmax ") {
		t.Errorf("ran a task that was not chosen:\n%s", report)
	}
	if a, r := strings.Index(report, "\nadd "), strings.Index(report, "\nreverse "); a < 0 || r < 0 || a > r {
		t.Errorf("tasks missing or out of order:\n%s", report)
	}
}

// A broken setup must be an error, never a score of zero.
func TestSetupProblemsAreErrors(t *testing.T) {
	for _, args := range [][]string{
		{"-runs", "0"},
		{"-model", "real-model"},
		{"-unknown"},
		{"extra"},
		{"-sandbox", "vm"},
		{"-timeout", "0s"},
		{"-model", "google/gemini-2.5-flash", "-sandbox", "none"}, // a real model needs the sandbox
		{"-model", "nosuchprovider/model", "-sandbox", "docker"},
		{"-tasks", "nosuchtask"},
		{"-tasks", "add,nosuchtask"},
	} {
		if err := run(context.Background(), args, io.Discard, io.Discard); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := mark(ctx, sandbox{}, "package task\n", "package task\n"); err == nil {
		t.Error("cancelled marking: no error")
	}
}

func TestBrokenGoIsAnError(t *testing.T) {
	needGo(t)
	add := addTask(t)
	t.Setenv("GOFLAGS", "-nosuchflag")
	if solved, err := mark(context.Background(), sandbox{}, add.fixed, add.hidden); err == nil {
		t.Errorf("correct answer with broken Go: solved = %v, want an error", solved)
	}
	if err := run(context.Background(), []string{"-model", modelBad}, io.Discard, io.Discard); err == nil {
		t.Error("benchmark with broken Go: no error")
	}
}

func TestTaskFolderKeepsTheAgentIn(t *testing.T) {
	ctx := context.Background()
	dir, other := t.TempDir(), t.TempDir()
	inside, outside := filepath.Join(dir, "a.txt"), filepath.Join(other, "key.txt")
	for _, p := range []string{inside, outside} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := newTaskFolder(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.ReadFile(ctx, inside); err != nil {
		t.Errorf("read inside: %v", err)
	}
	if _, err := f.ReadDir(ctx, dir); err != nil {
		t.Errorf("list the folder: %v", err)
	}
	escape := filepath.Join(dir, "..", filepath.Base(other), "key.txt")
	checks := map[string]error{}
	_, checks["read"] = f.ReadFile(ctx, outside)
	_, checks["read via .."] = f.ReadFile(ctx, escape)
	_, checks["open"] = f.OpenFile(ctx, outside)
	_, checks["stat"] = f.Stat(ctx, outside)
	_, checks["list"] = f.ReadDir(ctx, other)
	checks["write"] = f.WriteFile(ctx, outside, []byte("y"), contract.WriteOptions{})
	checks["mkdir"] = f.MkdirAll(ctx, filepath.Join(other, "d"))
	checks["remove"] = f.Remove(ctx, outside)
	for name, err := range checks {
		if !errors.Is(err, errOutside) {
			t.Errorf("%s outside: error %v, want refusal", name, err)
		}
	}
	if _, err := f.Exec(ctx, contract.ExecSpec{}, contract.ExecOptions{}); err == nil {
		t.Error("command: no error")
	}
	if _, err := f.LookPath("go"); err == nil {
		t.Error("look up a command: no error")
	}
	if _, err := f.CreateTemp(ctx, "x"); err == nil {
		t.Error("temp file: no error")
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "x" {
		t.Errorf("outside file changed: %q, %v", data, err)
	}
}

// The answer key sits in this repository. An agent in the benchmark must not reach it.
func TestAgentCannotReadAnswerKey(t *testing.T) {
	ctx := context.Background()
	key, err := filepath.Abs(filepath.Join("tasks", "add", "fixed.go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(key); err != nil || !strings.Contains(string(data), "return a + b") {
		t.Fatalf("answer key not where expected: %v", err)
	}
	for _, sb := range sandboxes(t) {
		provider := larptest.NewMockProvider(
			toolCall(t, "read", map[string]string{"path": key}),
			toolCall(t, "bash", map[string]string{"command": `cat "` + filepath.ToSlash(key) + `"`}),
			toolCall(t, "grep", map[string]string{"pattern": "a \\+ b", "path": filepath.Dir(key)}),
			toolCall(t, "find", map[string]string{"pattern": "*.txt", "path": filepath.Dir(key)}),
			larptest.Turn().Text("done").Build(),
		)
		res, err := runAgent(ctx, sb, t.TempDir(), "x", provider, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if res.EndReason != contract.EndCompleted {
			t.Fatalf("%s: ended %s: %s", sb, res.EndReason, res.Error)
		}
		if strings.Contains(eventsText(t, res), "return a + b") {
			t.Errorf("%s: the agent read the answer key", sb)
		}
		// The search tools must not even list the answer key. (Read echoes the path it was
		// given, so only search results are checked for the name.)
		for _, e := range res.Events {
			if end, ok := e.(*contract.ToolExecutionEnd); ok && (end.ToolName == "grep" || end.ToolName == "find") {
				for _, b := range end.Result.Content {
					if tb, ok := b.(*contract.TextBlock); ok && strings.Contains(tb.Text, "fixed.go.txt") {
						t.Errorf("%s: %s found the answer key: %s", sb, end.ToolName, tb.Text)
					}
				}
			}
		}
	}
}

// The agent gets every built-in tool, as LARP gives a real user, and the search tools work
// in the task folder.
func TestAgentHasEveryTool(t *testing.T) {
	ctx := context.Background()
	for _, sb := range sandboxes(t) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, answerFile), []byte("package task\n\nfunc Add() {}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		provider := larptest.NewMockProvider(
			toolCall(t, "find", map[string]string{"pattern": "*.go"}),
			toolCall(t, "grep", map[string]string{"pattern": "func Add"}),
			larptest.Turn().Text("done").Build(),
		)
		res, err := runAgent(ctx, sb, dir, "x", provider, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if res.EndReason != contract.EndCompleted {
			t.Fatalf("%s: ended %s: %s", sb, res.EndReason, res.Error)
		}
		var ends []*contract.ToolExecutionEnd
		for _, e := range res.Events {
			if end, ok := e.(*contract.ToolExecutionEnd); ok {
				ends = append(ends, end)
			}
		}
		if len(ends) != 2 {
			t.Fatalf("%s: %d tool calls ran, want 2", sb, len(ends))
		}
		for _, end := range ends {
			if end.Result.IsError {
				t.Errorf("%s: %s failed: %s", sb, end.ToolName, eventsText(t, res))
			}
		}
		if text := eventsText(t, res); !strings.Contains(text, answerFile) || !strings.Contains(text, "func Add") {
			t.Errorf("%s: search found nothing: %.500s", sb, text)
		}
	}
}

func TestDockerFakeModelScores(t *testing.T) {
	sb := dockerSandbox(t)
	checkScores(t, "-sandbox", "docker", "-image", sb.image)
}

// Inside the sandbox the agent can build Go code, but has no network, no secrets from
// this machine and no way to change the system.
func TestDockerSandboxIsSealed(t *testing.T) {
	sb := dockerSandbox(t)
	t.Setenv("GEMINI_API_KEY", "secret-from-the-test")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := func(c string) larptest.TurnScript { return toolCall(t, "bash", map[string]string{"command": c}) }
	provider := larptest.NewMockProvider(
		cmd(`echo NET-$(getent hosts proxy.golang.org >/dev/null 2>&1 && echo OPEN || echo SHUT)`),
		cmd(`echo KEY-${GEMINI_API_KEY:-unset}`),
		cmd(`echo SYSTEM-$(touch /usr/local/x 2>/dev/null && echo WRITABLE || echo READONLY)`),
		cmd(`printf 'package task\nfunc F() int { return 1 }\n' > f.go && go build . && echo BUILD-$?`),
		larptest.Turn().Text("done").Build(),
	)
	res, err := runAgent(context.Background(), sb, dir, "x", provider, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if res.EndReason != contract.EndCompleted {
		t.Fatalf("ended %s: %s", res.EndReason, res.Error)
	}
	text := eventsText(t, res)
	for _, want := range []string{"NET-SHUT", "KEY-unset", "SYSTEM-READONLY", "BUILD-0"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %s in the results", want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "f.go")); err != nil {
		t.Errorf("the agent's file is not in the task folder: %v", err)
	}
}

func TestContainerIsLockedDown(t *testing.T) {
	args := strings.Join(containerArgs("box", "img", "/host/dir", "/task"), " ")
	for _, want := range []string{
		"--network none", "--read-only", "--cap-drop ALL", "--security-opt no-new-privileges",
		"--memory 2g", "--pids-limit 512", "--mount type=bind,src=/host/dir,dst=/task", "GOPROXY=off",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("container arguments lack %q: %s", want, args)
		}
	}
	if !strings.HasSuffix(args, "img sleep infinity") {
		t.Errorf("container arguments end wrongly: %s", args)
	}
}

func TestSandboxNamesAndPaths(t *testing.T) {
	if got := (sandbox{}).String(); got != "none" {
		t.Errorf("no sandbox is called %q", got)
	}
	if got := (sandbox{image: "img"}).String(); got != "docker img" {
		t.Errorf("docker sandbox is called %q", got)
	}
	if got := (&place{dir: "/mark"}).join("x"); got != "/mark/x" {
		t.Errorf("container path %q", got)
	}
	if got, want := (&place{dir: "dir"}).join("x"), filepath.Join("dir", "x"); got != want {
		t.Errorf("local path %q, want %q", got, want)
	}
}

// A sandbox that cannot start is an error, whether or not Docker is installed.
func TestSandboxThatCannotStart(t *testing.T) {
	sb := sandbox{image: "NOT A VALID IMAGE"}
	ctx := context.Background()
	if _, err := sb.open(ctx, t.TempDir(), "/mark"); err == nil {
		t.Error("marking place: no error")
	}
	if _, _, err := sb.agentPlace(ctx, t.TempDir()); err == nil {
		t.Error("agent place: no error")
	}
	if _, err := mark(ctx, sb, "package task\n", "package task\n"); err == nil {
		t.Error("marking: no error")
	}
}

func TestLogSavesEveryAttempt(t *testing.T) {
	needGo(t)
	dir := filepath.Join(t.TempDir(), "results")
	if err := run(context.Background(), []string{"-model", modelGood, "-log", dir}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	report, err := os.ReadFile(filepath.Join(dir, "report.txt"))
	if err != nil || !strings.Contains(string(report), "fake-good solved 3/3") {
		t.Errorf("report: %q, %v", report, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "add-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var o outcome
	if err := json.Unmarshal(data, &o); err != nil {
		t.Fatal(err)
	}
	if o.Task != "add" || o.Run != 1 || !o.Solved || !strings.Contains(o.Answer, "a + b") || !strings.Contains(string(data), `"tool_execution_end"`) {
		t.Errorf("record is incomplete: %.300s", data)
	}
}
