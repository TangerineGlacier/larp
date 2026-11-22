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
// omitted; the agent behind both modes is assembled by the app package.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"charm.land/fang/v2"
	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/approval"
	"github.com/TangerineGlacier/larp/core/background"
	_ "github.com/TangerineGlacier/larp/core/bifrostx" // registers the real providers
	"github.com/TangerineGlacier/larp/core/cmd/larp/internal/tui"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/subagent"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := 0
	err := fang.Execute(ctx, newRootCmd(io.Reader(os.Stdin), stdinPiped(), os.Stdout, os.Stderr, &code), fang.WithVersion(contract.ContractVersion))
	stop()
	switch {
	case err != nil:
		os.Exit(1)
	case code != 0:
		os.Exit(code)
	}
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
	maxTurns                 int
	approve                  string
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
	fl.StringVarP(&f.resume, "resume", "r", "", "resume a session by ID or .jsonl path")
	fl.BoolVar(&f.noSession, "no-session", false, "do not save the session")
	fl.StringVar(&f.home, "home", "", "L.A.R.P. home for sessions and settings (default $LARP_HOME or ~/.larp)")
	fl.IntVar(&f.maxTurns, "max-turns", 0, "maximum turns per message (0 = default)")
	fl.StringVar(&f.compactor, "compactor", "digest", `context compaction: "digest" or "summary"`)
	fl.StringVar(&f.mock, "mock", "", "replay a MockProvider script instead of a real model (testing)")
	fl.StringVar(&f.approve, "approve", "", `interactive mode: when to ask before a tool call runs: "ask" (every change), "risky" (destructive or large changes) or "off" (default: settings' approvalMode, else ask)`)
	fl.BoolVarP(&f.verbose, "verbose", "v", false, "log engine diagnostics to stderr")
	return cmd
}

func run(ctx context.Context, f flags, args []string, stdin io.Reader, piped bool, stdout, stderr io.Writer) error {
	level := log.WarnLevel
	if f.verbose {
		level = log.DebugLevel
	}
	logger := slog.New(log.NewWithOptions(stderr, log.Options{Level: level, Prefix: "larp"}))
	if f.mode != "text" && f.mode != "json" {
		return fmt.Errorf(`--mode must be "text" or "json", not %q`, f.mode)
	}
	var mode approval.Mode
	if f.approve != "" {
		var err error
		if mode, err = approval.ParseMode(f.approve); err != nil {
			return fmt.Errorf("--approve: %w", err)
		}
	}
	messages, err := readMessages(args, stdin, piped, f.print)
	if err != nil {
		return err
	}
	rt, err := app.Open(ctx, app.Config{
		Home: f.home, CWD: f.cwd, Model: f.model, Thinking: contract.ThinkingLevel(f.thinking), Mock: f.mock,
		Continue: f.cont, Resume: f.resume, NoSession: f.noSession, MaxTurns: f.maxTurns, Compactor: f.compactor,
		Logger: logger, Interactive: !f.print, Approval: mode, Extend: func(gate *approval.Gate) []contract.Extension {
		gate.Exempt(subagent.ToolName)
		return []contract.Extension{
			subagent.New(subagent.Options{Gate: gate, Supervise: true}),
			background.New(background.Options{}),
	}},
})
	if err != nil {
		return err
	}
	defer rt.Close()
	if !f.print {
		return tui.Run(ctx, rt, messages)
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
// (or as the only message when there are no arguments).
func readMessages(args []string, stdin io.Reader, piped, requireOne bool) ([]string, error) {
	messages := append([]string(nil), args...)
	if piped && stdin != nil {
		data, err := io.ReadAll(stdin)
		if err != nil {
			return nil, fmt.Errorf("read stdin: %w", err)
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
	return nil
}
