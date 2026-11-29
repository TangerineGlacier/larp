// Command larp-bench measures how well the agent solves small coding tasks.
//
// Each attempt works like an exam:
//
//  1. Copy the broken file into an empty folder.
//  2. Let the agent work on it through headless.RunTask, kept inside that folder.
//  3. Copy only the agent's answer into a second folder, next to a test it never saw.
//  4. The task is solved if that hidden test passes.
//
// Real models must run in a Docker sandbox (-sandbox docker), where the agent may also run
// commands and the answer is marked. Without one, only the scripted fake models run, the
// agent gets file tools only, and marking runs on this machine.
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	_ "github.com/TangerineGlacier/larp/core/bifrostx" // registers the real providers
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/headless"
	"github.com/TangerineGlacier/larp/core/larptest"
)

const (
	modelGood  = "fake-good"  // writes the correct answer: must solve every task
	modelBad   = "fake-bad"   // only claims it fixed the bug: must solve none
	modelQuiet = "fake-quiet" // ends its turn with an empty reply, as round 2's models did: solves none
	modelDown  = "fake-down"  // its provider always fails, as a dropped stream does: every attempt is an error

	// agentTries is how often an attempt whose provider fails is tried before it is recorded as
	// an error; retryWait is the pause between tries.
	agentTries = 3
	retryWait  = 30 * time.Second

	answerFile     = "solution.go"
	goMod          = "module task\n\ngo 1.21\n"
	defaultTimeout = 5 * time.Minute
	markTimeout    = 3 * time.Minute

	passPrefix = "larp-bench-passed "
)

//go:embed tasks
var taskFiles embed.FS

// task is one exam question, loaded from a folder under tasks/. Files are keyed by the name
// they get in the task folder.
type task struct {
	name   string
	prompt string            // what the agent is told
	start  map[string]string // the files it starts with: code, a spec, a visible test
	fixed  map[string]string // files that, written over start, make a correct answer
	hidden map[string]string // the tests that mark it; one of them defines TestHidden
}

// answer returns the files of a folder that marking uses: the Go files that are not tests. An
// answer cannot pass by editing a visible test, which marking leaves out.
func answer(files map[string]string) map[string]string {
	out := map[string]string{}
	for name, text := range files {
		if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
			out[name] = text
		}
	}
	return out
}

// solved returns start with fixed written over it.
func (t task) solved() map[string]string {
	out := maps.Clone(t.start)
	maps.Copy(out, t.fixed)
	return out
}

// loadTasks reads every task. A task folder holds prompt.txt and either the single-file form
// (broken.go.txt, fixed.go.txt and hidden_test.go.txt, for solution.go) or the folders start/,
// fixed/ and hidden/. File names drop a final ".txt", which keeps Go sources out of the build.
func loadTasks() ([]task, error) {
	dirs, err := taskFiles.ReadDir("tasks")
	if err != nil {
		return nil, err
	}
	tasks := make([]task, 0, len(dirs))
	for _, d := range dirs {
		t, err := loadTask(d.Name())
		if err != nil {
			return nil, fmt.Errorf("task %s: %w", d.Name(), err)
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}

func loadTask(name string) (task, error) {
	dir := path.Join("tasks", name)
	read := func(file string) (string, error) {
		data, err := taskFiles.ReadFile(path.Join(dir, file))
		return string(data), err
	}
	t := task{name: name}
	var err error
	if t.prompt, err = read("prompt.txt"); err != nil {
		return t, err
	}
	if _, serr := fs.Stat(taskFiles, path.Join(dir, "start")); serr != nil {
		files := map[string]string{}
		for _, f := range []string{"broken.go.txt", "fixed.go.txt", "hidden_test.go.txt"} {
			if files[f], err = read(f); err != nil {
				return t, err
			}
		}
		t.start = map[string]string{answerFile: files["broken.go.txt"]}
		t.fixed = map[string]string{answerFile: files["fixed.go.txt"]}
		t.hidden = map[string]string{"hidden_test.go": files["hidden_test.go.txt"]}
		return t, nil
	}
	for sub, dst := range map[string]*map[string]string{"start": &t.start, "fixed": &t.fixed, "hidden": &t.hidden} {
		entries, err := taskFiles.ReadDir(path.Join(dir, sub))
		if err != nil {
			return t, err
		}
		*dst = map[string]string{}
		for _, e := range entries {
			text, err := read(path.Join(sub, e.Name()))
			if err != nil {
				return t, err
			}
			(*dst)[strings.TrimSuffix(e.Name(), ".txt")] = text
		}
	}
	if len(t.start) == 0 || len(t.fixed) == 0 || len(t.hidden) == 0 {
		return t, errors.New("start/, fixed/ and hidden/ must each hold a file")
	}
	return t, nil
}

// isReal reports whether model names a real provider, as "provider/model".
func isReal(model string) bool { return strings.Contains(model, "/") }

func newModel(name string, t task) (contract.Provider, error) {
	done := larptest.Turn().Text("Done, I fixed it.").Usage(200, 10).Build()
	switch {
	case name == modelGood:
		var turns []larptest.TurnScript
		for _, file := range slices.Sorted(maps.Keys(t.fixed)) {
			if _, existed := t.start[file]; existed {
				// LARP refuses to overwrite a file the agent has not read, so read it first.
				read, _ := json.Marshal(map[string]string{"path": file})
				turns = append(turns, larptest.Turn().ToolCall("read", string(read)).Usage(100, 20).Build())
			}
			args, err := json.Marshal(map[string]string{"path": file, "content": t.fixed[file]})
			if err != nil {
				return nil, err
			}
			turns = append(turns, larptest.Turn().ToolCall("write", string(args)).Usage(100, 50).Build())
		}
		return larptest.NewMockProvider(append(turns, done)...), nil
	case name == modelBad:
		return larptest.NewMockProvider(done), nil
	case name == modelQuiet:
		return larptest.NewMockProvider(larptest.Turn().Usage(200, 0).Build()), nil
	case name == modelDown:
		return larptest.NewMockProvider(larptest.Turn().Error(contract.ErrNetwork,
			"provider closed the stream before sending a completion marker (upstream connection ended mid-stream)").Build()), nil
	case isReal(name):
		provider, id, _ := strings.Cut(name, "/")
		return contract.OpenProvider(provider, id)
	}
	return nil, fmt.Errorf("unknown model %q: use %s, %s, %s or provider/model, such as google/gemini-2.5-flash",
		name, modelGood, modelBad, modelQuiet)
}

// taskFolder lets the agent's tools use files inside one folder only, and run no
// commands, so it cannot read the answer key or anything else on this machine.
type taskFolder struct {
	contract.ExecEnv
	root string // the folder, with symlinks resolved
}

func newTaskFolder(ctx context.Context, dir string) (*taskFolder, error) {
	local, err := execenv.NewLocal(dir)
	if err != nil {
		return nil, err
	}
	root, err := local.Realpath(ctx, local.CWD())
	if err != nil {
		return nil, err
	}
	return &taskFolder{ExecEnv: local, root: root}, nil
}

var errOutside = errors.New("the benchmark only allows files inside the task folder")

// inside fails unless p, with symlinks resolved, is the folder or something in it.
func (f *taskFolder) inside(ctx context.Context, p string) error {
	real, err := f.Realpath(ctx, p)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(f.root, real)
	if err != nil || (rel != "." && !filepath.IsLocal(rel)) {
		return errOutside
	}
	return nil
}

func (f *taskFolder) ReadFile(ctx context.Context, p string) ([]byte, error) {
	if err := f.inside(ctx, p); err != nil {
		return nil, err
	}
	return f.ExecEnv.ReadFile(ctx, p)
}

func (f *taskFolder) OpenFile(ctx context.Context, p string) (io.ReadCloser, error) {
	if err := f.inside(ctx, p); err != nil {
		return nil, err
	}
	return f.ExecEnv.OpenFile(ctx, p)
}

func (f *taskFolder) WriteFile(ctx context.Context, p string, data []byte, opts contract.WriteOptions) error {
	if err := f.inside(ctx, p); err != nil {
		return err
	}
	return f.ExecEnv.WriteFile(ctx, p, data, opts)
}

func (f *taskFolder) Stat(ctx context.Context, p string) (*contract.FileStat, error) {
	if err := f.inside(ctx, p); err != nil {
		return nil, err
	}
	return f.ExecEnv.Stat(ctx, p)
}

func (f *taskFolder) ReadDir(ctx context.Context, p string) ([]contract.DirEntry, error) {
	if err := f.inside(ctx, p); err != nil {
		return nil, err
	}
	return f.ExecEnv.ReadDir(ctx, p)
}

func (f *taskFolder) MkdirAll(ctx context.Context, p string) error {
	if err := f.inside(ctx, p); err != nil {
		return err
	}
	return f.ExecEnv.MkdirAll(ctx, p)
}

func (f *taskFolder) Remove(ctx context.Context, p string) error {
	if err := f.inside(ctx, p); err != nil {
		return err
	}
	return f.ExecEnv.Remove(ctx, p)
}

var errNoCommands = errors.New("the benchmark only allows commands inside a sandbox")

func (f *taskFolder) Exec(context.Context, contract.ExecSpec, contract.ExecOptions) (contract.ExecResult, error) {
	return contract.ExecResult{}, errNoCommands
}

func (f *taskFolder) LookPath(string) (string, error) { return "", errNoCommands }

func (f *taskFolder) CreateTemp(context.Context, string) (contract.TempFile, error) {
	return nil, errOutside
}

// runAgent lets the agent work on dir, kept inside it by the sandbox. Tools and the turn limit
// are left to LARP's defaults (every built-in tool, headless.DefaultMaxTurns), so the benchmark
// measures LARP as it really runs.
func runAgent(ctx context.Context, sb sandbox, dir, prompt string, provider contract.Provider, timeout time.Duration) (contract.TaskResult, error) {
	env, cleanup, err := sb.agentPlace(ctx, dir)
	if err != nil {
		return contract.TaskResult{}, err
	}
	defer cleanup()
	return headless.RunTask(ctx, contract.TaskOptions{
		Prompt: prompt, CWD: env.CWD(), Env: env, Provider: provider, Timeout: timeout,
	}), nil
}

// outcome is everything about one attempt, as saved by -log.
type outcome struct {
	Task     string              `json:"task"`
	Run      int                 `json:"run"`
	Model    string              `json:"model"`
	Solved   bool                `json:"solved"`
	Friction friction            `json:"friction"`
	Tries    int                 `json:"tries"`           // how many times the attempt ran (more after provider errors)
	Error    string              `json:"error,omitempty"` // the provider error of the last try, when every try failed
	Files    map[string]string   `json:"files"`           // the task folder at the end
	Result   contract.TaskResult `json:"result"`          // every event, usage, and how it ended
}

// friction counts what went wrong between the model and LARP's tools in one attempt.
type friction struct {
	// FailedTools is how many tool calls returned an error.
	FailedTools int `json:"failedTools"`
	// WhitespaceEdits is how many edits were refused because oldText matched only if
	// whitespace was ignored (round 2's finding B).
	WhitespaceEdits int `json:"whitespaceEdits"`
	// EmptyStops is how many replies ended the turn with no text and no tool call, thinking
	// at most (round 2's finding A).
	EmptyStops int `json:"emptyStops"`
}

// whitespaceRefusal is part of the edit tool's error when oldText matches only if whitespace
// is ignored (internal/textedit).
const whitespaceRefusal = "only if whitespace is ignored"

func frictionOf(res contract.TaskResult) friction {
	var f friction
	for _, e := range res.Events {
		switch e := e.(type) {
		case *contract.ToolExecutionEnd:
			if e.Result.IsError {
				f.FailedTools++
				if e.ToolName == "edit" && strings.Contains(e.Result.Content.Text(), whitespaceRefusal) {
					f.WhitespaceEdits++
				}
			}
		case *contract.MessageEnd:
			m, ok := e.Message.(*contract.AssistantMessage)
			if !ok || m.StopReason != contract.StopEndTurn || strings.TrimSpace(m.Content.Text()) != "" {
				continue
			}
			calls := slices.ContainsFunc(m.Content, func(b contract.Block) bool { _, ok := b.(*contract.ToolCallBlock); return ok })
			if !calls {
				f.EmptyStops++
			}
		}
	}
	return f
}

// attempt runs one task in a fresh folder and reports whether it was really solved.
func attempt(ctx context.Context, cfg config, t task) (o outcome, err error) {
	sb, model := cfg.sb, cfg.model
	o.Task, o.Model = t.name, model
	provider, err := newModel(model, t)
	if err != nil {
		return o, err
	}
	dir, err := os.MkdirTemp("", "larp-bench-work-")
	if err != nil {
		return o, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	files := maps.Clone(t.start)
	files["go.mod"] = goMod
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return o, err
		}
	}
	o.Result, err = runAgent(ctx, sb, dir, t.prompt, provider, cfg.timeout)
	if err != nil {
		return o, err
	}
	o.Friction = frictionOf(o.Result)
	if o.Result.EndReason == contract.EndError {
		return o, &agentError{msg: o.Result.Error}
	}

	if o.Files, err = readFolder(dir); err != nil {
		return o, err
	}
	ans := answer(o.Files)
	if len(ans) == 0 {
		return o, nil // nothing to mark: every Go file was deleted
	}
	o.Solved, err = mark(ctx, sb, ans, t.hidden)
	return o, err
}

// readFolder returns the regular files at the top of dir, by name.
func readFolder(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		out[e.Name()] = string(data)
	}
	return out, nil
}

// saveOutcome writes one attempt to dir as <task>-<run>.json.
func saveOutcome(dir string, o outcome) error {
	data, err := json.MarshalIndent(o, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%d.json", o.Task, o.Run)), data, 0o600)
}

// markerTest reports a pass only after every test has run and passed. The code word is
// new for each marking, so an answer cannot print it.
const markerTest = `package task

import (
	"fmt"
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 {
		fmt.Println(%q)
	}
	os.Exit(code)
}
`

// mark runs the hidden tests against an answer's Go files. A wrong answer is not an error;
// being unable to mark is.
func mark(ctx context.Context, sb sandbox, answer, hidden map[string]string) (bool, error) {
	dir, err := os.MkdirTemp("", "larp-bench-mark-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	passLine := passPrefix + rand.Text()
	sources := maps.Clone(answer)
	maps.Copy(sources, hidden) // a hidden test with the name of an answer file wins
	sources["go.mod"] = goMod
	sources["marker_test.go"] = fmt.Sprintf(markerTest, passLine)
	for name, text := range sources {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return false, err
		}
	}

	markCtx, cancel := context.WithTimeout(ctx, markTimeout)
	defer cancel()
	p, err := sb.open(markCtx, dir, "/mark")
	if err != nil {
		return false, err
	}
	defer p.close()
	bin := p.join("task.test.exe")
	out, err := p.run(markCtx, "go", "test", "-c", "-o", bin, ".")
	if ctxErr := markCtx.Err(); ctxErr != nil {
		return false, fmt.Errorf("marking did not finish: %w", ctxErr)
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		// Compile errors name a source file. Anything else means Go itself is not working.
		namesAnswer := strings.Contains(string(out), ".go:") // a compile error points at a line
		for name := range answer {
			namesAnswer = namesAnswer || strings.Contains(string(out), name) // "found packages task and other (x.go)"
		}
		if p.alive(markCtx) && namesAnswer {
			return false, nil
		}
		return false, fmt.Errorf("cannot build the hidden test: %s", strings.TrimSpace(string(out)))
	} else if err != nil {
		return false, fmt.Errorf("cannot run go: %w", err)
	}

	// Delete the sources first, so the answer cannot read the code word while it runs.
	for name := range sources {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			return false, err
		}
	}
	out, err = p.run(markCtx, bin, "-test.v", "-test.run=^TestHidden$", "-test.timeout=20s")
	if ctxErr := markCtx.Err(); ctxErr != nil {
		return false, fmt.Errorf("marking did not finish: %w", ctxErr)
	}
	if errors.As(err, &exit) {
		if !p.alive(markCtx) {
			return false, errors.New("the sandbox stopped while marking")
		}
		return false, nil // the test failed, panicked or timed out
	} else if err != nil {
		return false, fmt.Errorf("cannot run the hidden test: %w", err)
	}
	// Exit code 0 is not enough: an answer can call os.Exit(0) before the test finishes.
	text := string(out)
	return strings.Contains(text, "--- PASS: TestHidden") && hasLine(text, passLine), nil
}

func hasLine(text, line string) bool {
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimRight(l, "\r") == line {
			return true
		}
	}
	return false
}

// checkMarking proves that marking works here before anything is scored: every task's
// correct answer must pass.
func checkMarking(ctx context.Context, sb sandbox, tasks []task) error {
	for _, t := range tasks {
		solved, err := mark(ctx, sb, answer(t.solved()), t.hidden)
		if err != nil {
			return fmt.Errorf("marking does not work here (%s): %w", t.name, err)
		}
		if !solved {
			return fmt.Errorf("marking does not work here: the correct answer to %s failed", t.name)
		}
	}
	return nil
}

// config is one benchmark run.
type config struct {
	model   string
	runs    int
	sb      sandbox
	pause   time.Duration // wait between attempts, for providers with request limits
	timeout time.Duration // time limit for the agent on one task
	log     string        // folder for the report and every attempt's record; "" saves nothing
	only    string        // comma-separated task names to run; "" runs every task
	// allowPaid lets OpenRouter models that are not ":free" run, without the spend check.
	allowPaid bool
	// spendCheck, when set, runs after every attempt; an error stops the run (the OpenRouter
	// spend check, or a test's).
	spendCheck func(context.Context) error
	// retryWait is the pause before trying an attempt again after a provider error.
	retryWait time.Duration
}

// pickTasks keeps the tasks named in only, in the usual order. An empty only keeps them all.
func pickTasks(tasks []task, only string) ([]task, error) {
	if only == "" {
		return tasks, nil
	}
	want := map[string]bool{}
	for _, name := range strings.Split(only, ",") {
		want[strings.TrimSpace(name)] = true
	}
	var names []string
	var out []task
	for _, t := range tasks {
		names = append(names, t.name)
		if want[t.name] {
			out = append(out, t)
			delete(want, t.name)
		}
	}
	for name := range want {
		return nil, fmt.Errorf("no task called %q (tasks: %s)", name, strings.Join(names, ", "))
	}
	return out, nil
}

// noteStop marks the record of an attempt that stopped the run (a sandbox that would not
// start, a hidden test that could not be built, a rate limit). Its answer was never
// marked, so the record must not read as an ordinary "not solved".
func noteStop(o outcome, err error) outcome {
	if err != nil && o.Error == "" {
		o.Error = "not marked, the run stopped: " + err.Error()
	}
	return o
}

// bench runs every task and prints the report card.
func bench(ctx context.Context, cfg config, out io.Writer) error {
	if cfg.runs < 1 {
		return errors.New("-runs must be at least 1")
	}
	if cfg.timeout <= 0 {
		return errors.New("-timeout must be more than 0")
	}
	if err := checkFree(cfg.model, cfg.allowPaid); err != nil {
		return err
	}
	if isReal(cfg.model) && cfg.sb.image == "" {
		return errors.New("real models only run with -sandbox docker")
	}
	spendNote := ""
	if strings.HasPrefix(cfg.model, "openrouter/") && !cfg.allowPaid && cfg.spendCheck == nil {
		// A free model must spend nothing: read the key's spend now, and check it after each attempt.
		s := openRouterSpend{url: openRouterURL}
		before, err := s.usage(ctx)
		if err != nil {
			return fmt.Errorf("cannot check the OpenRouter spend, so free models do not run: %w", err)
		}
		cfg.spendCheck = func(ctx context.Context) error { return s.unchanged(ctx, before) }
		spendNote = fmt.Sprintf("OpenRouter spend checked after every attempt: $%.4f at the start, unchanged at the end\n", before)
	}
	tasks, err := loadTasks()
	if err != nil {
		return err
	}
	if tasks, err = pickTasks(tasks, cfg.only); err != nil {
		return err
	}
	if _, err := newModel(cfg.model, tasks[0]); err != nil {
		return err
	}
	if cfg.log != "" {
		if err := os.MkdirAll(cfg.log, 0o755); err != nil {
			return err
		}
		report, err := os.Create(filepath.Join(cfg.log, "report.txt"))
		if err != nil {
			return err
		}
		defer func() { _ = report.Close() }()
		out = io.MultiWriter(out, report)
	}
	if err := checkMarking(ctx, cfg.sb, tasks); err != nil {
		return err
	}
	fmt.Fprintf(out, "model %s, sandbox %s, %d runs per task, started %s\n\n",
		cfg.model, cfg.sb, cfg.runs, time.Now().Format("2006-01-02 15:04"))
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "TASK\tRUN\tSOLVED\tENDED\tAGENT MS\tTOKENS IN\tTOKENS OUT\tCOST USD\tTOOL CALLS\tFAILED CALLS\tWS EDITS\tEMPTY STOPS")
	passed, falseDone, providerErrors, first := 0, 0, 0, true
	var total friction
	for _, t := range tasks {
		for attemptNo := 1; attemptNo <= cfg.runs; attemptNo++ {
			if !first && cfg.pause > 0 {
				select {
				case <-time.After(cfg.pause):
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			first = false
			o, err := attemptWithRetries(ctx, cfg, t)
			o.Run = attemptNo
			var agentErr *agentError
			if errors.As(err, &agentErr) && !agentErr.rateLimited() {
				o.Error, err = agentErr.msg, nil // recorded as an error attempt; the run goes on
				providerErrors++
			}
			o = noteStop(o, err)
			if cfg.log != "" {
				if lerr := saveOutcome(cfg.log, o); lerr != nil && err == nil {
					err = lerr
				}
			}
			if err != nil {
				_ = table.Flush() // keep the rows done so far
				return fmt.Errorf("%s, run %d: %w", t.name, attemptNo, err)
			}
			res, answer := o.Result, "no"
			switch {
			case o.Solved:
				answer = "yes"
				passed++
			case res.EndReason == contract.EndCompleted:
				falseDone++
			}
			u, cost := res.Usage, 0.0
			if u.Cost != nil {
				cost = u.Cost.Total
			}
			f := o.Friction
			total.FailedTools += f.FailedTools
			total.WhitespaceEdits += f.WhitespaceEdits
			total.EmptyStops += f.EmptyStops
			fmt.Fprintf(table, "%s\t%d\t%s\t%s\t%d\t%d\t%d\t%.4f\t%d\t%d\t%d\t%d\n",
				t.name, attemptNo, answer, res.EndReason, res.DurationMs,
				u.InputTokens+u.CacheReadTokens+u.CacheWriteTokens, u.OutputTokens, cost, res.ToolCallCount,
				f.FailedTools, f.WhitespaceEdits, f.EmptyStops)
			if cfg.spendCheck != nil {
				if err := cfg.spendCheck(ctx); err != nil {
					_ = table.Flush() // keep the rows done so far
					return err
				}
			}
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "\n%s solved %d/%d (finished without solving: %d)\nfriction: %d failed tool calls, %d edits refused for whitespace, %d empty stops\n",
		cfg.model, passed, len(tasks)*cfg.runs, falseDone, total.FailedTools, total.WhitespaceEdits, total.EmptyStops)
	if err == nil && providerErrors > 0 {
		_, err = fmt.Fprintf(out, "provider errors after %d tries: %d (counted as not solved)\n", agentTries, providerErrors)
	}
	if err == nil && spendNote != "" {
		_, err = fmt.Fprint(out, spendNote)
	}
	return err
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("larp-bench", flag.ContinueOnError)
	flags.SetOutput(errOut)
	model := flags.String("model", modelGood, modelGood+", "+modelBad+", "+modelQuiet+" or provider/model")
	runs := flags.Int("runs", 1, "attempts per task")
	sandboxKind := flags.String("sandbox", "", "none or docker (default: docker for real models, none otherwise)")
	image := flags.String("image", defaultImage, "Docker image for the sandbox")
	pause := flags.Duration("pause", 0, "wait between attempts, such as 10s, for request limits")
	timeout := flags.Duration("timeout", defaultTimeout, "time limit for the agent on one task")
	logDir := flags.String("log", "", "folder to save the report and a record of every attempt")
	only := flags.String("tasks", "", "comma-separated tasks to run, such as reverse (default: all)")
	allowPaid := flags.Bool("allow-paid", false, "let OpenRouter models that are not :free run (without the spend check)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	cfg := config{model: *model, runs: *runs, pause: *pause, timeout: *timeout, log: *logDir, only: *only, allowPaid: *allowPaid, retryWait: retryWait}
	switch {
	case *sandboxKind == "docker", *sandboxKind == "" && isReal(*model):
		cfg.sb = sandbox{image: *image}
	case *sandboxKind == "none", *sandboxKind == "":
	default:
		return fmt.Errorf("-sandbox must be none or docker, not %q", *sandboxKind)
	}
	return bench(ctx, cfg, out)
}

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "larp-bench:", err)
		os.Exit(1)
	}
}

// agentError is an attempt whose agent could not run, almost always because the provider failed.
type agentError struct{ msg string }

func (e *agentError) Error() string { return "the agent could not run: " + e.msg }

// rateLimited reports a provider's request limit: trying again soon will not help (OpenRouter's
// daily free-model limit, for example), so the run stops instead.
func (e *agentError) rateLimited() bool {
	return strings.Contains(e.msg, "rate_limit") || strings.Contains(e.msg, "HTTP 429") || strings.Contains(strings.ToLower(e.msg), "rate limit")
}

// attemptWithRetries runs an attempt, and runs it again (up to agentTries in all) while its
// provider fails, pausing cfg.retryWait between tries. A rate limit is not retried.
func attemptWithRetries(ctx context.Context, cfg config, t task) (outcome, error) {
	var o outcome
	var err error
	for try := 1; try <= agentTries; try++ {
		o, err = attempt(ctx, cfg, t)
		o.Tries = try
		var agentErr *agentError
		if !errors.As(err, &agentErr) || agentErr.rateLimited() || try == agentTries {
			return o, err
		}
		select {
		case <-time.After(cfg.retryWait):
		case <-ctx.Done():
			return o, ctx.Err()
		}
	}
	return o, err
}
