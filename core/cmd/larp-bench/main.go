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
	"os"
	"os/exec"
	"path"
	"path/filepath"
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
	modelGood = "fake-good" // writes the correct answer: must solve every task
	modelBad  = "fake-bad"  // only claims it fixed the bug: must solve none

	answerFile     = "solution.go"
	goMod          = "module task\n\ngo 1.21\n"
	defaultTimeout = 5 * time.Minute
	markTimeout    = 3 * time.Minute

	passPrefix = "larp-bench-passed "
)

//go:embed tasks
var taskFiles embed.FS

// task is one exam question, loaded from a folder under tasks/.
type task struct {
	name   string
	prompt string // what the agent is told
	broken string // the code it starts with
	fixed  string // a correct answer, for fake-good and the setup check
	hidden string // the test that marks it
}

func loadTasks() ([]task, error) {
	dirs, err := taskFiles.ReadDir("tasks")
	if err != nil {
		return nil, err
	}
	tasks := make([]task, 0, len(dirs))
	for _, d := range dirs {
		t := task{name: d.Name()}
		for file, field := range map[string]*string{
			"prompt.txt":         &t.prompt,
			"broken.go.txt":      &t.broken,
			"fixed.go.txt":       &t.fixed,
			"hidden_test.go.txt": &t.hidden,
		} {
			data, err := taskFiles.ReadFile(path.Join("tasks", t.name, file))
			if err != nil {
				return nil, fmt.Errorf("task %s: %w", t.name, err)
			}
			*field = string(data)
		}
		tasks = append(tasks, t)
	}
	return tasks, nil
}

// isReal reports whether model names a real provider, as "provider/model".
func isReal(model string) bool { return strings.Contains(model, "/") }

func newModel(name string, t task) (contract.Provider, error) {
	done := larptest.Turn().Text("Done, I fixed it.").Usage(200, 10).Build()
	switch {
	case name == modelGood:
		args, err := json.Marshal(map[string]string{"path": answerFile, "content": t.fixed})
		if err != nil {
			return nil, err
		}
		// LARP refuses to overwrite a file the agent has not read, so read it first.
		read := larptest.Turn().ToolCall("read", `{"path":"`+answerFile+`"}`).Usage(100, 20).Build()
		write := larptest.Turn().ToolCall("write", string(args)).Usage(100, 50).Build()
		return larptest.NewMockProvider(read, write, done), nil
	case name == modelBad:
		return larptest.NewMockProvider(done), nil
	case isReal(name):
		provider, id, _ := strings.Cut(name, "/")
		return contract.OpenProvider(provider, id)
	}
	return nil, fmt.Errorf("unknown model %q: use %s, %s or provider/model, such as google/gemini-2.5-flash",
		name, modelGood, modelBad)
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
	Task   string              `json:"task"`
	Run    int                 `json:"run"`
	Model  string              `json:"model"`
	Solved bool                `json:"solved"`
	Answer string              `json:"answer"` // the agent's solution.go at the end
	Result contract.TaskResult `json:"result"` // every event, usage, and how it ended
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
	for name, text := range map[string]string{answerFile: t.broken, "go.mod": goMod} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			return o, err
		}
	}
	o.Result, err = runAgent(ctx, sb, dir, t.prompt, provider, cfg.timeout)
	if err != nil {
		return o, err
	}
	if o.Result.EndReason == contract.EndError {
		return o, fmt.Errorf("the agent could not run: %s", o.Result.Error)
	}

	answer, err := os.ReadFile(filepath.Join(dir, answerFile))
	if errors.Is(err, os.ErrNotExist) {
		return o, nil
	} else if err != nil {
		return o, err
	}
	o.Answer = string(answer)
	o.Solved, err = mark(ctx, sb, o.Answer, t.hidden)
	return o, err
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

// mark runs the hidden test against an answer. A wrong answer is not an error; being
// unable to mark is.
func mark(ctx context.Context, sb sandbox, answer, hidden string) (bool, error) {
	dir, err := os.MkdirTemp("", "larp-bench-mark-")
	if err != nil {
		return false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	passLine := passPrefix + rand.Text()
	sources := map[string]string{
		"go.mod":         goMod,
		answerFile:       answer,
		"hidden_test.go": hidden,
		"marker_test.go": fmt.Sprintf(markerTest, passLine),
	}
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
		if p.alive(markCtx) && (strings.Contains(string(out), ".go:") || strings.Contains(string(out), answerFile)) {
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
		solved, err := mark(ctx, sb, t.fixed, t.hidden)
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

// bench runs every task and prints the report card.
func bench(ctx context.Context, cfg config, out io.Writer) error {
	if cfg.runs < 1 {
		return errors.New("-runs must be at least 1")
	}
	if cfg.timeout <= 0 {
		return errors.New("-timeout must be more than 0")
	}
	if isReal(cfg.model) && cfg.sb.image == "" {
		return errors.New("real models only run with -sandbox docker")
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
	fmt.Fprintln(table, "TASK\tRUN\tSOLVED\tENDED\tAGENT MS\tTOKENS IN\tTOKENS OUT\tCOST USD\tTOOL CALLS")
	passed, falseDone, first := 0, 0, true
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
			o, err := attempt(ctx, cfg, t)
			o.Run = attemptNo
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
			fmt.Fprintf(table, "%s\t%d\t%s\t%s\t%d\t%d\t%d\t%.4f\t%d\n",
				t.name, attemptNo, answer, res.EndReason, res.DurationMs,
				u.InputTokens+u.CacheReadTokens+u.CacheWriteTokens, u.OutputTokens, cost, res.ToolCallCount)
		}
	}
	if err := table.Flush(); err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "\n%s solved %d/%d (finished without solving: %d)\n",
		cfg.model, passed, len(tasks)*cfg.runs, falseDone)
	return err
}

func run(ctx context.Context, args []string, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("larp-bench", flag.ContinueOnError)
	flags.SetOutput(errOut)
	model := flags.String("model", modelGood, modelGood+", "+modelBad+" or provider/model")
	runs := flags.Int("runs", 1, "attempts per task")
	sandboxKind := flags.String("sandbox", "", "none or docker (default: docker for real models, none otherwise)")
	image := flags.String("image", defaultImage, "Docker image for the sandbox")
	pause := flags.Duration("pause", 0, "wait between attempts, such as 10s, for request limits")
	timeout := flags.Duration("timeout", defaultTimeout, "time limit for the agent on one task")
	logDir := flags.String("log", "", "folder to save the report and a record of every attempt")
	only := flags.String("tasks", "", "comma-separated tasks to run, such as reverse (default: all)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flags.Arg(0))
	}
	cfg := config{model: *model, runs: *runs, pause: *pause, timeout: *timeout, log: *logDir, only: *only}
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
