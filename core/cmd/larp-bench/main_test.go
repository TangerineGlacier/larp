package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
				name  string
				files map[string]string
				want  bool
			}{{"start", q.start, false}, {"fixed", q.solved(), true}} {
				if got, err := mark(context.Background(), sb, answer(c.files), q.hidden); err != nil || got != c.want {
					t.Errorf("%s: %s %s: solved = %v, want %v (error %v)", sb, q.name, c.name, got, c.want, err)
				}
			}
		}
	}
}

// stub and stubTest are the smallest answer and hidden test, for marking that must fail early.
var (
	stub     = map[string]string{answerFile: "package task\n"}
	stubTest = map[string]string{"hidden_test.go": "package task\n"}
)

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
		for name, cheat := range cheats {
			if got, err := mark(context.Background(), sb, map[string]string{answerFile: cheat}, add.hidden); err != nil || got {
				t.Errorf("%s: %s: solved = %v, want false (error %v)", sb, name, got, err)
			}
		}
	}
}

// taskCount is how many tasks the exam has.
func taskCount(t *testing.T) int {
	t.Helper()
	tasks, err := loadTasks()
	if err != nil {
		t.Fatal(err)
	}
	return len(tasks)
}

func checkScores(t *testing.T, extra ...string) {
	t.Helper()
	n := taskCount(t)
	for model, want := range map[string]string{
		modelGood: fmt.Sprintf("fake-good solved %d/%d (finished without solving: 0)", n, n),
		modelBad:  fmt.Sprintf("fake-bad solved 0/%d (finished without solving: %d)", n, n),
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
	if _, err := mark(ctx, sandbox{}, stub, stubTest); err == nil {
		t.Error("cancelled marking: no error")
	}
}

func TestBrokenGoIsAnError(t *testing.T) {
	needGo(t)
	add := addTask(t)
	t.Setenv("GOFLAGS", "-nosuchflag")
	if solved, err := mark(context.Background(), sandbox{}, answer(add.solved()), add.hidden); err == nil {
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
	if _, err := mark(ctx, sb, stub, stubTest); err == nil {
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
	if want := fmt.Sprintf("fake-good solved %d/%[1]d", taskCount(t)); err != nil || !strings.Contains(string(report), want) {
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
	if o.Task != "add" || o.Run != 1 || !o.Solved || !strings.Contains(o.Files[answerFile], "a + b") || !strings.Contains(string(data), `"tool_execution_end"`) {
		t.Errorf("record is incomplete: %.300s", data)
	}
	if !strings.Contains(string(data), `"friction"`) || !strings.Contains(string(report), "EMPTY STOPS") ||
		!strings.Contains(string(report), "friction: 0 failed tool calls, 0 edits refused for whitespace, 0 empty stops") {
		t.Errorf("friction counts missing: %s", report)
	}
}

func taskNamed(t *testing.T, name string) task {
	t.Helper()
	tasks, err := loadTasks()
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range tasks {
		if q.name == name {
			return q
		}
	}
	t.Fatalf("no task %s", name)
	return task{}
}

// Both task forms load: the single-file one as solution.go, the folder one by file name with
// ".txt" dropped. Every task's start differs from its answer, and every hidden set defines
// TestHidden.
func TestTaskFormats(t *testing.T) {
	add := taskNamed(t, "add")
	if _, ok := add.start[answerFile]; !ok || len(add.start) != 1 || len(add.hidden) != 1 {
		t.Errorf("add: start %v, hidden %v", slices.Collect(maps.Keys(add.start)), slices.Collect(maps.Keys(add.hidden)))
	}
	lru := taskNamed(t, "lru")
	if got := slices.Sorted(maps.Keys(lru.start)); !slices.Equal(got, []string{"lru.go", "order.go"}) {
		t.Errorf("lru start %q", got)
	}
	words := taskNamed(t, "wordcount")
	if _, ok := words.start["words_test.go"]; !ok {
		t.Error("wordcount has no visible test")
	}
	tasks, err := loadTasks()
	if err != nil {
		t.Fatal(err)
	}
	if len(tasks) < 10 {
		t.Errorf("%d tasks, want at least 10", len(tasks))
	}
	for _, q := range tasks {
		if q.prompt == "" || maps.Equal(answer(q.start), answer(q.solved())) {
			t.Errorf("%s: empty prompt or nothing to fix", q.name)
		}
		defines := false
		for _, text := range q.hidden {
			defines = defines || strings.Contains(text, "func TestHidden(")
		}
		if !defines {
			t.Errorf("%s: no TestHidden", q.name)
		}
	}
}

// Marking uses only the answer's Go files that are not tests: an agent that rewrites the
// visible test, or adds a test of its own named like the hidden one, gains nothing.
func TestEditedTestsDoNotCount(t *testing.T) {
	needGo(t)
	words := taskNamed(t, "wordcount")
	files := maps.Clone(words.start)
	files["words_test.go"] = "package task\n\nimport \"testing\"\n\nfunc TestCountWords(t *testing.T) {}\n"
	files["hidden_test.go"] = "package task\n\nimport \"testing\"\n\nfunc TestHidden(t *testing.T) {}\n"
	ans := answer(files)
	if _, kept := ans["words_test.go"]; kept || len(ans) != 1 {
		t.Fatalf("answer kept %q", slices.Collect(maps.Keys(ans)))
	}
	if solved, err := mark(context.Background(), sandbox{}, ans, words.hidden); err != nil || solved {
		t.Errorf("solved = %v (error %v), want false", solved, err)
	}
}

func TestReadFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("package a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := readFolder(dir)
	if err != nil || len(got) != 1 || got["a.go"] != "package a" {
		t.Errorf("%v %v", got, err)
	}
	if _, err := readFolder(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing folder: no error")
	}
}

// The counts that show friction with LARP (round 3): failed tool calls, edits refused only for
// whitespace (finding B) and replies that end the turn with nothing in them (finding A).
func TestFrictionCounts(t *testing.T) {
	fail := func(tool, text string) contract.Event {
		return &contract.ToolExecutionEnd{ToolName: tool, Result: contract.ToolResult{IsError: true, Content: contract.Blocks{&contract.TextBlock{Text: text}}}}
	}
	reply := func(stop contract.StopReason, blocks ...contract.Block) contract.Event {
		return &contract.MessageEnd{Message: &contract.AssistantMessage{StopReason: stop, Content: blocks}}
	}
	res := contract.TaskResult{Events: []contract.Event{
		fail("read", "no such file"),
		fail("edit", "oldText matches lines 3–4 only if whitespace is ignored: tabs vs spaces."),
		fail("edit", "oldText was not found in solution.go"), // another refusal: not whitespace
		&contract.ToolExecutionEnd{ToolName: "grep", Result: contract.ToolResult{Content: contract.Blocks{&contract.TextBlock{Text: "ok"}}}},
		reply(contract.StopEndTurn, &contract.ThinkingBlock{Thinking: "I will fix it."}), // thinking only
		reply(contract.StopEndTurn, &contract.TextBlock{Text: "  \n"}),                   // blank
		reply(contract.StopToolUse, &contract.ToolCallBlock{ID: "c", Name: "read"}),
		reply(contract.StopEndTurn, &contract.TextBlock{Text: "Done."}),
		&contract.MessageEnd{Message: &contract.UserMessage{}},
	}}
	got := frictionOf(res)
	if got != (friction{FailedTools: 3, WhitespaceEdits: 1, EmptyStops: 2}) {
		t.Errorf("%+v", got)
	}
}

// fakeOpenRouter answers GET /key with the usage values in turn (the last one repeats) and
// records the Authorization header.
func fakeOpenRouter(t *testing.T, usage ...float64) (*httptest.Server, *[]string) {
	t.Helper()
	var auth []string
	var mu sync.Mutex
	i := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path != "/key" {
			http.NotFound(w, r)
			return
		}
		auth = append(auth, r.Header.Get("Authorization"))
		u := usage[min(i, len(usage)-1)]
		i++
		fmt.Fprintf(w, `{"data":{"label":"x","usage":%v,"limit":0.01}}`, u)
	}))
	t.Cleanup(srv.Close)
	return srv, &auth
}

// Only free OpenRouter models run unless -allow-paid says otherwise; the check needs nothing
// from the network.
func TestOpenRouterFreeOnly(t *testing.T) {
	for _, model := range []string{"openrouter/z-ai/glm-5.3", "openrouter/auto", "openrouter/openrouter/free"} {
		err := run(context.Background(), []string{"-model", model, "-sandbox", "docker"}, io.Discard, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "not a free model") {
			t.Errorf("%s: %v", model, err)
		}
	}
	if err := checkFree("openrouter/nvidia/nemotron-3.5-lightning:free", false); err != nil {
		t.Errorf("free model refused: %v", err)
	}
	if err := checkFree("openrouter/z-ai/glm-5.3", true); err != nil {
		t.Errorf("-allow-paid: %v", err)
	}
	if err := checkFree("google/gemini-3.5-flash", false); err != nil {
		t.Errorf("another provider: %v", err)
	}
}

// The spend is read with the key from OPENROUTER_API_KEY; a rise stops the run.
func TestOpenRouterSpend(t *testing.T) {
	srv, auth := fakeOpenRouter(t, 0, 0, 0.002)
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	s := openRouterSpend{url: srv.URL}
	before, err := s.usage(context.Background())
	if err != nil || before != 0 {
		t.Fatalf("usage %v, %v", before, err)
	}
	if err := s.unchanged(context.Background(), before); err != nil {
		t.Errorf("unchanged spend: %v", err)
	}
	err = s.unchanged(context.Background(), before)
	if err == nil || !strings.Contains(err.Error(), "spend rose from $0.0000 to $0.0020") {
		t.Errorf("rise: %v", err)
	}
	if (*auth)[0] != "Bearer sk-or-test" {
		t.Errorf("auth %q", (*auth)[0])
	}
	// Without a key, or with a server that fails, the spend cannot be checked.
	t.Setenv("OPENROUTER_API_KEY", "")
	if _, err := s.usage(context.Background()); err == nil {
		t.Error("no key: no error")
	}
	t.Setenv("OPENROUTER_API_KEY", "sk-or-test")
	if _, err := (openRouterSpend{url: srv.URL + "/nowhere"}).usage(context.Background()); err == nil {
		t.Error("bad server: no error")
	}
}

// A run whose spend rises stops after that attempt: the second here, so the third never runs.
func TestBenchStopsWhenSpendRises(t *testing.T) {
	needGo(t)
	calls := 0
	cfg := config{
		model: modelGood, runs: 3, timeout: time.Minute, only: "add",
		spendCheck: func(context.Context) error {
			calls++
			if calls == 2 {
				return errors.New("spend rose")
			}
			return nil
		},
	}
	var out bytes.Buffer
	err := bench(context.Background(), cfg, &out)
	if err == nil || !strings.Contains(err.Error(), "spend rose") || strings.Count(out.String(), "\nadd ") != 2 {
		t.Errorf("err %v, report:\n%s", err, out.String())
	}
}

// An empty reply shows in the attempt's record and in the report's counts.
func TestEmptyStopIsReported(t *testing.T) {
	needGo(t)
	dir := filepath.Join(t.TempDir(), "results")
	var out bytes.Buffer
	if err := run(context.Background(), []string{"-model", modelQuiet, "-tasks", "add", "-log", dir}, &out, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "fake-quiet solved 0/1") || !strings.Contains(out.String(), "0 edits refused for whitespace, 1 empty stops") {
		t.Errorf("report:\n%s", out.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "add-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var o outcome
	if err := json.Unmarshal(data, &o); err != nil || o.Friction.EmptyStops != 1 {
		t.Errorf("record friction %+v (%v)", o.Friction, err)
	}
}

// A free OpenRouter model does not run when its spend cannot be read (no key here); the check
// comes before the sandbox or the model is touched.
func TestFreeModelsNeedTheSpendCheck(t *testing.T) {
	t.Setenv("OPENROUTER_API_KEY", "")
	cfg := config{model: "openrouter/nvidia/nemotron-3.5-lightning:free", runs: 1, timeout: time.Minute, sb: sandbox{image: defaultImage}}
	err := bench(context.Background(), cfg, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "cannot check the OpenRouter spend") {
		t.Errorf("err %v", err)
	}
}

// A provider that fails (round 3: Bifrost closing a slow local model's stream) is retried; when
// every try fails the attempt is recorded as an error and the run goes on to the next one.
func TestProviderErrorsAreRetriedThenRecorded(t *testing.T) {
	needGo(t)
	dir := filepath.Join(t.TempDir(), "results")
	cfg := config{model: modelDown, runs: 1, timeout: time.Minute, only: "add,max", log: dir}
	var out bytes.Buffer
	if err := bench(context.Background(), cfg, &out); err != nil {
		t.Fatalf("the run stopped: %v", err)
	}
	report := out.String()
	if strings.Count(report, " error ") < 2 || !strings.Contains(report, "provider errors after 3 tries: 2") {
		t.Errorf("report:\n%s", report)
	}
	data, err := os.ReadFile(filepath.Join(dir, "max-1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var o outcome
	if err := json.Unmarshal(data, &o); err != nil || o.Solved || o.Tries != 3 || !strings.Contains(o.Error, "upstream") {
		t.Errorf("record: tries %d, error %q, solved %v (%v)", o.Tries, o.Error, o.Solved, err)
	}
}

// An attempt that stops the run was never marked; round 3 saved two such records (a Docker
// crash during rename and slug) that read as plain "not solved".
func TestStoppedAttemptsAreMarkedAsErrors(t *testing.T) {
	stopped := noteStop(outcome{}, errors.New("cannot build the hidden test: 500 Internal Server Error"))
	if !strings.Contains(stopped.Error, "not marked") || !strings.Contains(stopped.Error, "500") {
		t.Errorf("stopped attempt error %q", stopped.Error)
	}
	if fine := noteStop(outcome{}, nil); fine.Error != "" {
		t.Errorf("a normal attempt got error %q", fine.Error)
	}
	if kept := noteStop(outcome{Error: "upstream"}, errors.New("later")); kept.Error != "upstream" {
		t.Errorf("an existing error was replaced: %q", kept.Error)
	}
}

// A rate limit is not retried: OpenRouter's daily limit (as round 3 met it) will not lift in
// seconds. A dropped stream is.
func TestRateLimitsAreNotRetried(t *testing.T) {
	limited := &agentError{msg: "Rate limit exceeded: free-models-per-day-high-balance.  (rate_limit, HTTP 429)"}
	dropped := &agentError{msg: "provider closed the stream before sending a completion marker (upstream connection ended mid-stream) (network, HTTP 502)"}
	if !limited.rateLimited() || dropped.rateLimited() {
		t.Errorf("limited %v, dropped %v", limited.rateLimited(), dropped.rateLimited())
	}
}
