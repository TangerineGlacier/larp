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
// API key (see the settings package). Sessions are saved under $LARP_HOME/sessions unless
// --no-session is given. The interactive TUI runs by default when -p is omitted.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"charm.land/fang/v2"
	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/permission"
	"github.com/TangerineGlacier/larp/core/prompt"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/settings"
	"github.com/TangerineGlacier/larp/core/tool"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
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
	showPolicy               bool
	approveTTY               bool
	permissionMode           string
	maxTurns                 int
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
	fl.BoolVar(&f.approveTTY, "approve-tty", false, "with -p, ask on the controlling terminal before a tool call that needs approval (without it, such calls are refused)")
	fl.StringVar(&f.permissionMode, "permission-mode", "", `which tool calls ask first: "ask" (all but reads, the default), "auto" (a classifier decides) or "off" (none; hard deny rules still apply). Default: permissions.mode in settings.json`)
	fl.BoolVar(&f.showPolicy, "show-policy", false, "print the decision-layer policy (hooks.json) as loaded, and exit")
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

func run(ctx context.Context, f flags, args []string, stdin io.Reader, piped bool, stdout, stderr io.Writer) error {
	level := log.WarnLevel
	if f.verbose {
		level = log.DebugLevel
	}
	logger := slog.New(log.NewWithOptions(stderr, log.Options{Level: level, Prefix: "larp"}))
	switch {
	case f.mode != "text" && f.mode != "json":
		return fmt.Errorf(`--mode must be "text" or "json", not %q`, f.mode)
	case f.cont && f.resume != "":
		return errors.New("use either --continue or --resume, not both")
	case f.noSession && (f.cont || f.resume != ""):
		return errors.New("--no-session cannot continue or resume a session")
	case f.thinking != "" && !contract.ValidThinkingLevel(contract.ThinkingLevel(f.thinking)):
		return fmt.Errorf("unknown --thinking level %q", f.thinking)
	case f.approveTTY && !f.print:
		return errors.New("--approve-tty is for print mode (-p); the interactive terminal UI asks in its own dialog")
	}
	if f.showPolicy {
		return showPolicy(f, stdout)
	}
	messages, err := readMessages(args, stdin, piped, f.print)
	if err != nil {
		return err
	}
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
	env, err := execenv.NewLocal(cwd)
	if err != nil {
		return err
	}

	sess, resumed, err := openSession(ctx, f, home, cwd)
	if err != nil {
		return err
	}
	opts, err := agentOptions(f, st, env, home, logger)
	if err != nil {
		return err
	}
	layer, err := decide.Load(decide.LoadOptions{Home: home, Project: cwd, Backends: st.DecideBackends(), Logger: logger})
	if err != nil {
		return err
	}
	// The permission layer goes first: a call it refuses never reaches the decision hooks.
	perms, err := permission.Load(permission.LoadOptions{Config: st.PermissionConfig(), Mode: f.permissionMode, Project: cwd, Auto: layer.PermissionDecider(), Logger: logger})
	if err != nil {
		return err
	}
	opts.Extensions = append(opts.Extensions, perms, layer)
	opts.Session = sess
	if f.approveTTY {
		// Print mode reads piped stdin as the message, so questions go to the terminal itself.
		tty, err := newTTYApprover()
		if err != nil {
			return err
		}
		defer tty.Close()
		opts.Approver = tty
	}
	if err := chooseModel(f, st, &opts, resumed, logger); err != nil {
		return err
	}
	var a *agent.Agent
	if resumed {
		a, err = agent.FromSession(ctx, sess, opts)
	} else {
		a, err = agent.New(opts)
	}
	if err != nil {
		return err
	}
	defer a.Close()

	skills := prompt.DiscoverSkills(ctx, contract.PromptContext{Env: env, CWD: env.CWD(), GlobalDir: home}, func(msg string) { logger.Warn(msg) })
	if !f.print {
		return runTUI(ctx, a, skills, env, messages)
	}
	enc := json.NewEncoder(stdout)
	if f.mode == "json" {
		if err := enc.Encode(sess.Header()); err != nil {
			return err
		}
	}
	var last agent.RunResult
	for _, msg := range messages {
		// "/skill:<name> args" sends the skill's instructions, as in pi.
		if msg, _, err = prompt.ExpandSkillCommand(ctx, msg, skills, env); err != nil {
			return err
		}
		r, err := a.PromptText(ctx, msg)
		if err != nil {
			return err
		}
		for e := range r.Events() {
			if f.mode == "json" {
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
	return report(f.mode, last, stdout, stderr)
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

// openSession returns the session to write to: a resumed one (resumed=true), a new one in home, or a
// new in-memory one with --no-session.
func openSession(ctx context.Context, f flags, home, cwd string) (contract.Session, bool, error) {
	if f.noSession {
		s, err := session.NewMemory(session.Options{}).Create(ctx, contract.CreateOptions{CWD: cwd})
		return s, false, err
	}
	store := session.NewJSONL(home, session.Options{})
	switch {
	case f.resume != "" && strings.HasSuffix(f.resume, ".jsonl"):
		s, err := store.OpenFile(ctx, f.resume)
		return s, true, err
	case f.resume != "":
		s, err := store.Open(ctx, f.resume)
		return s, true, err
	case f.cont:
		list, err := store.List(ctx, contract.ListFilter{CWD: cwd, Limit: 1})
		if err != nil {
			return nil, false, err
		}
		if len(list) == 0 {
			return nil, false, fmt.Errorf("no session to continue in %s", cwd)
		}
		s, err := store.Open(ctx, list[0].ID)
		return s, true, err
	}
	s, err := store.Create(ctx, contract.CreateOptions{CWD: cwd})
	return s, false, err
}

func agentOptions(f flags, st settings.Settings, env *execenv.Local, home string, logger *slog.Logger) (agent.Options, error) {
	reg, err := tool.NewRegistry(builtin.All(builtin.Options{AllowWritesOutsideCWD: st.PermissionConfig().AllowWritesOutsideCWD})...)
	if err != nil {
		return agent.Options{}, err
	}
	prompts := prompt.NewCache(prompt.Options{Warn: func(msg string) { logger.Warn(msg) }})
	cs := st.CompactionSettings()
	opts := agent.Options{
		Tools: reg, Env: env, Files: execenv.NewTracker(), CWD: env.CWD(), MaxTurns: f.maxTurns,
		Logger: logger, Compaction: &cs,
		SystemBuilder: func(ctx context.Context, pc contract.PromptContext) ([]contract.Section, error) {
			pc.GlobalDir = home
			return prompts.Build(ctx, pc)
		},
	}
	switch f.compactor {
	case "digest":
	case "summary":
		opts.Compactor = &compaction.Summary{}
	default:
		return agent.Options{}, fmt.Errorf(`--compactor must be "digest" or "summary", not %q`, f.compactor)
	}
	return opts, nil
}

// chooseModel sets the provider and thinking level. A resumed session keeps its own model and level
// unless the flags name others.
func chooseModel(f flags, st settings.Settings, opts *agent.Options, resumed bool, logger *slog.Logger) error {
	var level contract.ThinkingLevel
	switch {
	case f.mock != "":
		if f.model != "" {
			return errors.New("use either --mock or --model, not both")
		}
		p, err := larptest.LoadScript(f.mock)
		if err != nil {
			return err
		}
		opts.Provider = p
	case resumed && f.model == "":
		// agent.FromSession opens the session's model.
	default:
		c, err := settings.NewResolver(contract.Providers(), hasKey).Pick(f.model, st)
		if err != nil {
			return err
		}
		if c.Warning != "" {
			logger.Warn(c.Warning)
		}
		p, err := contract.OpenProvider(c.Model.Provider, c.Model.ID)
		if err != nil {
			return err
		}
		opts.Provider = p
		if !resumed || strings.Contains(f.model, ":") {
			level = c.Thinking
		}
	}
	if f.thinking != "" {
		level = contract.ThinkingLevel(f.thinking)
	}
	if level != "" && opts.Provider != nil {
		level = contract.ClampThinkingLevel(opts.Provider.Info(), level)
	}
	opts.Thinking = level
	return nil
}

// hasKey reports whether a provider's API key is set in the environment, or it needs none.
func hasKey(provider string) bool {
	if bifrostx.Keyless(provider) {
		return true
	}
	env := bifrostx.EnvVar(provider)
	return env != "" && os.Getenv(env) != ""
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
