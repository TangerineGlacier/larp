// Command larp-rpc serves the L.A.R.P. engine over a JSON-lines RPC protocol on
// stdin/stdout, so another process (such as the web UI) can drive it. The protocol is
// documented in docs/rpc.md.
//
//	larp-rpc --mock script.json --cwd ./repo             # scripted model, no API key
//	larp-rpc --model anthropic/claude-sonnet-5-5:high     # a real model (key from ANTHROPIC_API_KEY)
//	larp-rpc                                             # the model from $LARP_HOME/settings.json
//
// Providers register themselves (contract.RegisterProvider); this binary blank-imports bifrostx,
// which registers the real ones. Model references are resolved by the settings package, as in larp.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"charm.land/fang/v2"
	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/app"
	_ "github.com/TangerineGlacier/larp/core/bifrostx" // registers the real providers
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/headless"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/rpc"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/settings"
	"github.com/TangerineGlacier/larp/core/tool/builtin"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := fang.Execute(ctx, newRootCmd(os.Stdin, os.Stdout, os.Stderr), fang.WithVersion(contract.ContractVersion))
	stop()
	if err != nil {
		os.Exit(1)
	}
}

type flags struct {
	mock, provider, model, cwd, home string
	compactor, record                string
	memory, verbose                  bool
	maxTurns, maxOutput              int
	approvalTimeout                  time.Duration
	permissionMode                   string
}

func newRootCmd(stdin io.Reader, stdout, stderr io.Writer) *cobra.Command {
	var f flags
	cmd := &cobra.Command{
		Use:   "larp-rpc",
		Short: "Drive the L.A.R.P. engine over JSON lines on stdin/stdout",
		Long: "larp-rpc reads one JSON command per line on stdin and writes responses and engine " +
			"events as JSON lines on stdout. Logs go to stderr. See docs/rpc.md.",
		Example:      "  larp-rpc --mock script.json --cwd ./repo < commands.jsonl",
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serve(cmd.Context(), f, stdin, stdout, stderr)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&f.mock, "mock", "", "replay a MockProvider script (JSON) instead of a real model")
	fl.StringVar(&f.provider, "provider", "", "registered provider name; with it, --model is that provider's exact model ID")
	fl.StringVar(&f.model, "model", "", `model: "provider/id", a bare id, or part of one, with an optional ":thinking-level" (default: settings.json)`)
	fl.StringVar(&f.cwd, "cwd", ".", "working directory for tools")
	fl.StringVar(&f.home, "home", "", "L.A.R.P. home for sessions (default $LARP_HOME or ~/.larp)")
	fl.BoolVar(&f.memory, "memory", false, "keep sessions in memory instead of writing JSONL files")
	fl.IntVar(&f.maxTurns, "max-turns", 0, "maximum turns per run (0 = default)")
	fl.IntVar(&f.maxOutput, "max-output-tokens", 0, "cap each response's output tokens below the model's limit (0 = maxOutputTokens in settings.json, else the model's limit); providers such as OpenRouter reserve credit for the whole limit")
	fl.StringVar(&f.permissionMode, "permission-mode", "", `which tool calls ask the client first: "ask" (all but reads, the default), "auto" (a classifier decides) or "off" (none; hard deny rules still apply). Default: permissions.mode in settings.json. Clients can change it with set_permission_mode`)
	fl.DurationVar(&f.approvalTimeout, "approval-timeout", 0, "how long the client has to answer a question about a tool call before it is denied (0 = 5m, negative = no limit)")
	fl.StringVar(&f.record, "record", "", "record the model's streamed replies to a script file replayable with --mock")
	fl.StringVar(&f.compactor, "compactor", "digest", `context compaction: "digest" (deterministic) or "summary" (asks the model; falls back to digest)`)
	fl.BoolVarP(&f.verbose, "verbose", "v", false, "log engine diagnostics to stderr")
	return cmd
}

func serve(ctx context.Context, f flags, stdin io.Reader, stdout, stderr io.Writer) error {
	level := log.WarnLevel
	if f.verbose {
		level = log.DebugLevel
	}
	logger := slog.New(log.NewWithOptions(stderr, log.Options{Level: level, Prefix: "larp-rpc"}))

	home := f.home
	if home == "" {
		var err error
		if home, err = session.DefaultHome(); err != nil {
			return err
		}
	}
	// An absolute home keeps its auth.json a credential path for the permission layer (D-089).
	home, err := filepath.Abs(home)
	if err != nil {
		return err
	}
	st, err := settings.Load(home)
	if err != nil {
		return err
	}
	app.UseCatalog(home, logger)                       // the models.dev copy larp's TUI cached (CORE-129); no fetch here
	if err := app.UseCustomProviders(st); err != nil { // settings.json's providers (TUI-014)
		return err
	}
	if f.mock == "" {
		app.UseLocalProviders(ctx, st, logger) // llama-server, LM Studio, Ollama: their models
	}
	creds, err := app.UseCredentials(home) // keys stored by larp's /login, then the environment
	if err != nil {
		return err
	}
	usable := func(provider string) bool { return app.Source(creds, provider) != app.KeyNone }
	provider, thinking, err := openProvider(f, st, usable, logger)
	if err != nil {
		return err
	}
	var rec *larptest.Recorder
	if f.record != "" {
		rec = larptest.Record(provider, f.record)
		provider = rec
	}
	cs := st.CompactionSettings()
	opts := rpc.Options{Provider: provider, CWD: f.cwd, MaxTurns: cmp.Or(f.maxTurns, st.MaxTurns), MaxOutputTokens: cmp.Or(f.maxOutput, st.MaxOutputTokens), Logger: logger, Compaction: &cs, Thinking: thinking, ApprovalTimeout: f.approvalTimeout}
	opts.GlobalDir = home
	cwd, err := filepath.Abs(f.cwd)
	if err != nil {
		return err
	}
	var store contract.SessionStore
	if !f.memory {
		store = session.NewJSONL(home, session.Options{})
	}
	// The same extensions as the TUI's (TUI-012): the permission and decision layers, background
	// jobs, subagents (on the session's model, or the one their agent names; saved as sessions of
	// their own when sessions are), and the cache breakpoints.
	x, err := app.BuildExtensions(app.ExtensionConfig{
		Home: home, CWD: cwd, Settings: st, PermissionMode: f.permissionMode, HasKey: usable,
		RunTask: headless.RunTask, NewSession: childSessions(store), Logger: logger,
	})
	if err != nil {
		return err
	}
	opts.Extensions = append(opts.Extensions, x.List...)
	opts.Permissions = x.Perms
	if st.PermissionConfig().AllowWritesOutsideCWD {
		opts.Tools = builtin.All(builtin.Options{AllowWritesOutsideCWD: true})
	}
	if opts.Compactor, err = app.NewCompactor(f.compactor, cs); err != nil { // keeps settings.json's keepRecentTokens
		return err
	}
	opts.Store = store
	logger.Debug("serving", "cwd", f.cwd, "model", provider.Info().ID)
	err = rpc.Serve(ctx, stdin, stdout, opts)
	if rec != nil {
		if rerr := rec.Wait(); rerr != nil {
			logger.Error("recording", "err", rerr)
			err = errors.Join(err, rerr)
		}
	}
	return err
}

// childSessions creates subagents' sessions in store (nil when sessions are kept in memory: the
// children then run unsaved). An RPC server serves several sessions, so a child's session does
// not name its parent.
func childSessions(store contract.SessionStore) func(ctx context.Context, cwd, name string) (contract.Session, error) {
	if store == nil {
		return nil
	}
	return func(ctx context.Context, cwd, name string) (contract.Session, error) {
		s, err := store.Create(ctx, contract.CreateOptions{CWD: cwd})
		if err != nil {
			return nil, err
		}
		if _, err := s.Append(ctx, &contract.SessionInfoEntry{Name: name}); err != nil {
			return nil, err
		}
		return s, nil
	}
}

// openProvider opens the model the flags and settings choose, and returns the thinking level for
// new sessions ("" for a mock or an exact --provider/--model, which keep the engine default).
func openProvider(f flags, st settings.Settings, usable func(string) bool, logger *slog.Logger) (contract.Provider, contract.ThinkingLevel, error) {
	switch {
	case f.mock != "" && (f.provider != "" || f.model != ""):
		return nil, "", errors.New("use either --mock or --provider/--model, not both")
	case f.mock != "":
		p, err := larptest.LoadScript(f.mock)
		return p, "", err
	case f.provider != "":
		if f.model == "" {
			return nil, "", errors.New("--provider needs --model")
		}
		p, err := contract.OpenProvider(f.provider, f.model)
		return p, st.DefaultThinkingLevel, err
	}
	c, err := settings.NewResolver(contract.Providers(), usable).Pick(f.model, st)
	if err != nil {
		return nil, "", fmt.Errorf("%w (registered providers: %s)", err, strings.Join(contract.Providers(), ", "))
	}
	if c.Warning != "" {
		logger.Warn(c.Warning)
	}
	p, err := contract.OpenProvider(c.Model.Provider, c.Model.ID)
	return p, c.Thinking, err
}
