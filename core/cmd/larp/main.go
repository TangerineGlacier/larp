// Command larp runs the L.A.R.P. coding agent from the command line (PLAN M4, CORE-084).
//
//	larp -p "fix the failing test"                 # print the final answer
//	larp -p "…" --mode json                        # stream every event as a JSON line
//	larp -p --model anthropic/claude-sonnet-5-5:high "…"
//	git diff | larp -p "review this diff"          # piped input joins the first message
//	larp -c -p "and now the docs"                  # continue the latest session in this directory
//	larp -r 0193… -p "…"                           # resume a session by ID
//
// Each message is sent in turn, as pi's print mode does. The model comes from --model, else the
// resumed session, else $LARP_HOME/settings.json, else pi's default for the first provider with an
// API key (see the settings package); keys come from $LARP_HOME/auth.json (written by the TUI's
// /login) or the providers' environment variables. Sessions are saved under $LARP_HOME/sessions
// unless --no-session is given. The interactive TUI (internal/tui) runs by default when -p is
// omitted; the agent behind both modes is assembled by the app package. Every tool call is judged
// by the permission layer (--permission-mode, D-081): the TUI asks in its dialog, print mode
// refuses a call that needs asking unless --approve-tty is given.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"

	"charm.land/fang/v2"
	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/app"
	_ "github.com/TangerineGlacier/larp/core/bifrostx" // registers the real providers
	"github.com/TangerineGlacier/larp/core/cmd/larp/internal/tui"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/headless"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/settings"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		// The first ctrl+c (or SIGTERM) stops what is running; from then on the signals act as
		// they normally do, so a second one quits even if something does not let go.
		<-ctx.Done()
		stop()
	}()
	code := 0
	cmd := newRootCmd(io.Reader(os.Stdin), stdinPiped(), os.Stdout, os.Stderr, &code)
	cmd.SetArgs(resumeArgs(os.Args[1:]))
	err := fang.Execute(ctx, cmd, fang.WithVersion(contract.ContractVersion))
	stop()
	switch {
	case err != nil:
		os.Exit(1)
	case code != 0:
		os.Exit(code)
	}
}

// pickSession is --resume's value when it is given none: the interactive UI opens with the list
// of the directory's sessions to choose from, as Claude Code's --resume does.
const pickSession = "\x00pick"

// resumeArgs gives a bare --resume (or -r) the value pickSession, so the flag keeps taking a
// session as its next argument ("-r <id>") and may also be given without one: last, or before
// another flag. Arguments after "--" are left alone.
func resumeArgs(args []string) []string {
	out := slices.Clone(args)
	for i, a := range out {
		if a == "--" {
			break
		}
		if (a == "--resume" || a == "-r") && (i == len(out)-1 || strings.HasPrefix(out[i+1], "-")) {
			out[i] = "--resume=" + pickSession
		}
	}
	return out
}

// stdoutIsTerminal reports whether stdout is a terminal, where the interactive UI draws. A
// variable, so tests can say either; under go test stdout is a pipe on every system.
var stdoutIsTerminal = func() bool {
	fi, err := os.Stdout.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

// stdinPiped reports whether stdin is a pipe or file rather than a terminal.
func stdinPiped() bool {
	fi, err := os.Stdin.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice == 0
}

type flags struct {
	print                    bool
	mode, model, thinking    string
	cwd, home, resume, mock  string
	compactor                string
	cont, noSession, verbose bool
	showPolicy, listTiers    bool
	approveTTY               bool
	permissionMode           string
	maxTurns, maxOutput      int
}

// exitError is a failed run: its message has been written already, and the process exits with code.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

func newRootCmd(stdin io.Reader, piped bool, stdout, stderr io.Writer, code *int) *cobra.Command {
	var f flags
	cmd := &cobra.Command{
		Use:   "larp [flags] [message...]",
		Short: "Run the L.A.R.P. coding agent on a task",
		Long: "larp sends each message to the agent in turn and prints the final answer (--mode text) or every " +
			"event as a JSON line (--mode json). Piped stdin is added to the first message.",
		Example: `  larp -p "fix the failing test"
  larp -p --model sonnet:high "explain this repository"
  git diff | larp -p "review this diff" --mode json`,
		SilenceUsage: true,
		// Messages, not subcommands: fang adds "completion", and a root with subcommands would
		// otherwise reject every message as an unknown command.
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := run(cmd.Context(), f, args, stdin, piped, stdout, stderr)
			var ee exitError
			if errors.As(err, &ee) {
				*code = ee.code
				return nil
			}
			return err
		},
	}
	fl := cmd.Flags()
	fl.BoolVarP(&f.print, "print", "p", false, "run non-interactively and exit")
	fl.StringVar(&f.mode, "mode", "text", `output: "text" (the final answer) or "json" (every event as a JSON line)`)
	fl.StringVarP(&f.model, "model", "m", "", `model: "provider/id", a bare id, or part of one, with an optional ":thinking-level"`)
	fl.StringVar(&f.thinking, "thinking", "", "thinking level: off, minimal, low, medium, high, xhigh or max")
	fl.StringVarP(&f.cwd, "cwd", "C", ".", "working directory for the agent's tools")
	fl.BoolVarP(&f.cont, "continue", "c", false, "continue the most recent session in the working directory")
	fl.StringVarP(&f.resume, "resume", "r", "", "resume a session by name, ID (or ID prefix) or .jsonl path; without one, choose from this directory's sessions")
	fl.BoolVar(&f.noSession, "no-session", false, "do not save the session")
	fl.StringVar(&f.home, "home", "", "L.A.R.P. home for sessions and settings (default $LARP_HOME or ~/.larp)")
	fl.IntVar(&f.maxTurns, "max-turns", 0, "maximum turns per message (0 = maxTurns in settings.json, else 50)")
	fl.IntVar(&f.maxOutput, "max-output-tokens", 0, "cap each response's output tokens below the model's limit (0 = maxOutputTokens in settings.json, else the model's limit); providers such as OpenRouter reserve credit for the whole limit")
	fl.StringVar(&f.compactor, "compactor", "summary", `context compaction: "summary" (asks the model to write what was concluded; falls back to the digest) or "digest" (deterministic, no model call)`)
	fl.StringVar(&f.mock, "mock", "", "replay a MockProvider script instead of a real model (testing)")
	fl.BoolVar(&f.approveTTY, "approve-tty", false, "with -p, ask on the controlling terminal before a tool call that needs approval (without it, such calls are refused)")
	fl.StringVar(&f.permissionMode, "permission-mode", "", `which tool calls ask first: "ask" (all but reads, the default), "auto" (a classifier decides) or "off" (none; hard deny rules still apply). Default: permissions.mode in settings.json`)
	fl.BoolVar(&f.showPolicy, "show-policy", false, "print the decision-layer policy (hooks.json) as loaded, and exit")
	fl.BoolVar(&f.listTiers, "list-tiers", false, "print the model tiers (settings.json models.tiers) with context window and prices, and exit")
	fl.BoolVarP(&f.verbose, "verbose", "v", false, "log engine diagnostics to stderr")
	cmd.AddCommand(newDecisionsCmd(stdout))
	cmd.AddCommand(newReplayCmd(stdout, stderr))
	return cmd
}

// larpHome is --home, else $LARP_HOME or ~/.larp.
func larpHome(f flags) (string, error) {
	if f.home != "" {
		return f.home, nil
	}
	return session.DefaultHome()
}

// showPolicy prints the decision-layer policy as the agent would load it: $LARP_HOME/hooks.json
// and the working directory's .larp/hooks.json over the defaults, checked against the backends
// in settings.json.
func showPolicy(f flags, stdout io.Writer) error {
	home, err := larpHome(f)
	if err != nil {
		return err
	}
	st, err := settings.Load(home)
	if err != nil {
		return err
	}
	cwd, err := filepath.Abs(f.cwd)
	if err != nil {
		return err
	}
	names := slices.Sorted(maps.Keys(st.DecideBackends()))
	l, err := policy.Load(policy.LoadOptions{Home: home, Project: cwd, Backends: names})
	if err != nil {
		return err
	}
	_, err = io.WriteString(stdout, l.Describe())
	return err
}

// listTiers prints each model tier: its model and thinking level, context window and prices
// from the catalog. A tier settings.json leaves out shows the session's model (--model, else the
// default) it falls back to.
func listTiers(f flags, stdout, stderr io.Writer) error {
	home, err := larpHome(f)
	if err != nil {
		return err
	}
	tiers, warnings, err := app.ListTiers(home, f.model)
	if err != nil {
		return err
	}
	for _, w := range warnings {
		fmt.Fprintln(stderr, "warning:", w)
	}
	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "TIER\tMODEL\tCONTEXT\tINPUT $/MTOK\tOUTPUT $/MTOK\tSOURCE")
	for _, t := range tiers {
		model, window, in, out := "none", "-", "-", "-"
		if t.Model.Info.ID != "" {
			model = t.Model.String()
			if n := t.Model.Info.ContextWindow; n > 0 {
				window = shortTokens(n)
			}
			if p := t.Model.Info.Pricing; p != nil {
				in, out = fmt.Sprintf("%.2f", p.InputPerMTok), fmt.Sprintf("%.2f", p.OutputPerMTok)
			}
		}
		source := "models.tiers." + string(t.Tier)
		if !t.Set {
			source = "not set: the session's model"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", t.Tier, model, window, in, out, source)
	}
	return tw.Flush()
}

// shortTokens writes a token count as 200K or 1M.
func shortTokens(n int) string {
	switch {
	case n >= 1_000_000:
		return strconv.FormatFloat(math.Round(float64(n)/100_000)/10, 'f', -1, 64) + "M"
	case n >= 1000:
		return fmt.Sprintf("%dK", n/1000)
	}
	return strconv.Itoa(n)
}

func run(ctx context.Context, f flags, args []string, stdin io.Reader, piped bool, stdout, stderr io.Writer) error {
	level := log.WarnLevel
	if f.verbose {
		level = log.DebugLevel
	}
	logger := slog.New(log.NewWithOptions(stderr, log.Options{Level: level, Prefix: "larp"}))
	switch {
	case f.mode != "text" && f.mode != "json":
		return fmt.Errorf(`--mode must be "text" or "json", not %q`, f.mode)
	case f.approveTTY && !f.print:
		return errors.New("--approve-tty is for print mode (-p); the interactive terminal UI asks in its own dialog")
	}
	pick := f.resume == pickSession
	if pick {
		switch {
		case f.print:
			return errors.New("--resume without a session ID needs the interactive UI: give print mode (-p) a session ID or .jsonl path")
		case f.cont:
			return errors.New("use either --continue or --resume, not both")
		case f.noSession:
			return errors.New("--no-session cannot continue or resume a session")
		case len(args) > 0 || piped:
			return errors.New("--resume without a session ID cannot take a message: choose the session first, or give its ID (--resume <id> \"message\")")
		}
		f.resume = "" // a new session until one is chosen; it is saved only once something is said
	}
	if f.showPolicy {
		return showPolicy(f, stdout)
	}
	if f.listTiers {
		return listTiers(f, stdout, stderr)
	}
	if !f.print && !stdoutIsTerminal() {
		// Without this the UI would draw into a file or pipe; on Windows it would take over the
		// console even when the output goes elsewhere.
		return errors.New(`the interactive UI needs a terminal: run larp in one, or use print mode (larp -p "your task")`)
	}
	var warnings *tui.Warnings
	if !f.print {
		// The TUI draws on the terminal: logs go to a file, warnings also to the status bar (TUI-007).
		file, path, err := openLog(f.home)
		if err != nil {
			return err
		}
		defer file.Close()
		warnings = tui.NewWarnings(path)
		handler := log.NewWithOptions(file, log.Options{Level: level, Prefix: "larp", ReportTimestamp: true})
		logger = slog.New(warnTee{Handler: handler, warn: warnings.Add})
	}
	messages, err := readMessages(ctx, args, stdin, piped, f.print)
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(stderr, "interrupted while reading stdin")
		return exitError{130}
	}
	if err != nil {
		return err
	}
	cfg := app.Config{
		Home: f.home, CWD: f.cwd, Model: f.model, Thinking: contract.ThinkingLevel(f.thinking), Mock: f.mock,
		Continue: f.cont, Resume: f.resume, NoSession: f.noSession, MaxTurns: f.maxTurns, MaxOutputTokens: f.maxOutput, Compactor: f.compactor,
		Logger: logger, Interactive: !f.print, FetchModels: !f.print, PermissionMode: f.permissionMode, RunTask: headless.RunTask,
	}
	if f.approveTTY {
		// Print mode reads piped stdin as the message, so questions go to the terminal itself.
		tty, err := newTTYApprover()
		if err != nil {
			return err
		}
		defer tty.Close()
		cfg.Approver = tty
	}
	rt, err := app.Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer rt.Close()
	if !f.print {
		return tui.Run(ctx, rt, tui.Options{Initial: messages, Warnings: warnings, PickSession: pick})
	}
	return printMode(ctx, rt, f.mode, messages, stdout, stderr)
}

// printMode sends each message in turn and reports the last run, as pi's print mode does.
func printMode(ctx context.Context, rt *app.Runtime, mode string, messages []string, stdout, stderr io.Writer) error {
	enc := json.NewEncoder(stdout)
	if mode == "json" {
		if err := enc.Encode(rt.Session().Header()); err != nil {
			return err
		}
	}
	var last agent.RunResult
	for _, msg := range messages {
		// "/skill:<name> args" sends the skill's instructions, as in pi.
		msg, err := rt.Expand(ctx, msg)
		if err != nil {
			return err
		}
		r, err := rt.Agent().PromptText(ctx, msg)
		if err != nil {
			return err
		}
		for e := range r.Events() {
			if mode == "json" {
				if err := enc.Encode(e); err != nil {
					return err
				}
			}
		}
		last = r.Wait()
		if last.Reason == contract.EndError || last.Reason == contract.EndAborted {
			break
		}
	}
	return report(mode, last, stdout, stderr)
}

// readMessages returns the messages to send: the arguments, with piped stdin added to the first
// (or as the only message when there are no arguments). It returns context.Canceled when ctx
// ends first (ctrl+c while a pipe that never closes is read).
func readMessages(ctx context.Context, args []string, stdin io.Reader, piped, requireOne bool) ([]string, error) {
	messages := append([]string(nil), args...)
	if piped && stdin != nil {
		data, err := readAll(ctx, stdin)
		if err != nil {
			return nil, err
		}
		if in := strings.TrimRight(string(data), "\n"); strings.TrimSpace(in) != "" {
			if len(messages) == 0 {
				messages = []string{in}
			} else {
				messages[0] += "\n\n" + in
			}
		}
	}
	if requireOne && len(messages) == 0 {
		return nil, errors.New(`no message: larp -p "your task" (or pipe it on stdin)`)
	}
	return messages, nil
}

// readAll reads r to its end, or returns ctx's error when ctx ends first. A read blocked on a
// pipe cannot be interrupted, so it goes on in the background; the process exits right after.
func readAll(ctx context.Context, r io.Reader) ([]byte, error) {
	type result struct {
		data []byte
		err  error
	}
	done := make(chan result, 1)
	go func() {
		data, err := io.ReadAll(r)
		done <- result{data, err}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			return nil, fmt.Errorf("read stdin: %w", res.err)
		}
		return res.data, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// report prints the result in text mode and turns a failed run into an exit code (1, or 130 after
// an interrupt), as pi's print mode does.
func report(mode string, res agent.RunResult, stdout, stderr io.Writer) error {
	msg := res.FinalMessage
	failed := res.Reason == contract.EndError || res.Reason == contract.EndAborted ||
		(msg != nil && (msg.StopReason == contract.StopError || msg.StopReason == contract.StopAborted))
	if failed {
		why := ""
		switch {
		case msg != nil && msg.ErrorMessage != "":
			why = msg.ErrorMessage
		case res.Err != nil:
			why = res.Err.Error()
		default:
			why = "the run ended: " + string(res.Reason)
		}
		if mode == "text" {
			fmt.Fprintln(stderr, why)
		}
		if res.Reason == contract.EndAborted {
			return exitError{130}
		}
		return exitError{1}
	}
	if mode == "text" && msg != nil {
		if text := msg.Content.Text(); text != "" {
			fmt.Fprintln(stdout, text)
		}
	}
	if mode == "text" {
		if note := stopNote(res); note != "" {
			fmt.Fprintln(stderr, "larp: "+note)
		}
	}
	return nil
}

// stopNote says why a run that did not fail still stopped short, or "": a reply cut off at the
// output limit, an empty reply, or the turn limit. Without it the reply just ended, or nothing
// was printed at all.
func stopNote(res agent.RunResult) string {
	msg := res.FinalMessage
	switch {
	case res.Reason == contract.EndMaxTurns:
		turns := fmt.Sprintf("%d turns", res.Turns)
		if res.Turns == 1 {
			turns = "1 turn"
		}
		return "stopped after " + turns + ", the turn limit; raise it with --max-turns or maxTurns in settings.json"
	case msg == nil:
		return ""
	case msg.StopReason == contract.StopMaxTokens:
		return "the reply was cut off at the model's output limit; raise it with --max-output-tokens or maxOutputTokens in settings.json"
	case (msg.StopReason == contract.StopEndTurn || msg.StopReason == "") && len(msg.ToolCalls()) == 0 && strings.TrimSpace(msg.Content.Text()) == "":
		return "the model sent an empty reply (no text and no tool calls); try again or another model"
	}
	return ""
}

// maxLogBytes is how large larp.log grows before it is moved to larp.log.1.
const maxLogBytes = 5 << 20

// openLog opens $LARP_HOME/logs/larp.log for appending, first moving it to larp.log.1 (replacing
// the one there) when it is over maxLogBytes.
func openLog(home string) (*os.File, string, error) {
	if home == "" {
		var err error
		if home, err = session.DefaultHome(); err != nil {
			return nil, "", err
		}
	}
	dir := filepath.Join(home, "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, "", fmt.Errorf("log: %w", err)
	}
	path := filepath.Join(dir, "larp.log")
	if st, err := os.Stat(path); err == nil && st.Size() > maxLogBytes {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("log: %w", err)
	}
	return f, path, nil
}

// warnTee is a log handler that also hands each warning (and error) to warn, as one line.
type warnTee struct {
	slog.Handler
	warn func(string)
}

func (h warnTee) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelWarn {
		var b strings.Builder
		b.WriteString(r.Message)
		r.Attrs(func(a slog.Attr) bool {
			fmt.Fprintf(&b, " %s=%v", a.Key, a.Value)
			return true
		})
		h.warn(b.String())
	}
	return h.Handler.Handle(ctx, r)
}

func (h warnTee) WithAttrs(attrs []slog.Attr) slog.Handler {
	return warnTee{Handler: h.Handler.WithAttrs(attrs), warn: h.warn}
}

func (h warnTee) WithGroup(name string) slog.Handler {
	return warnTee{Handler: h.Handler.WithGroup(name), warn: h.warn}
}
