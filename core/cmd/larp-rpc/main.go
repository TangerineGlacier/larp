// Command larp-rpc serves the L.A.R.P. engine over a JSON-lines RPC protocol on
// stdin/stdout, so another process (such as the web UI) can drive it. The protocol is
// documented in docs/rpc.md.
//
//	larp-rpc --mock script.json --cwd ./repo          # scripted model, no API key
//	larp-rpc --provider anthropic --model claude-x    # a registered provider
//
// Providers register themselves (contract.RegisterProvider); a binary that should offer
// real models blank-imports their packages and calls rpc.Serve, like this one does.
package main

import (
	"context"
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

	"github.com/sreevatsansridhar/larp/core/compaction"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/rpc"
	"github.com/sreevatsansridhar/larp/core/session"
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
	maxTurns                         int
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
	fl.StringVar(&f.provider, "provider", "", "registered provider name (see contract.RegisterProvider)")
	fl.StringVar(&f.model, "model", "", "model ID for --provider")
	fl.StringVar(&f.cwd, "cwd", ".", "working directory for tools")
	fl.StringVar(&f.home, "home", "", "L.A.R.P. home for sessions (default $LARP_HOME or ~/.larp)")
	fl.BoolVar(&f.memory, "memory", false, "keep sessions in memory instead of writing JSONL files")
	fl.IntVar(&f.maxTurns, "max-turns", 0, "maximum turns per run (0 = default)")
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

	provider, err := openProvider(f)
	if err != nil {
		return err
	}
	var rec *larptest.Recorder
	if f.record != "" {
		rec = larptest.Record(provider, f.record)
		provider = rec
	}
	opts := rpc.Options{Provider: provider, CWD: f.cwd, MaxTurns: f.maxTurns, Logger: logger}
	home := f.home
	if home == "" {
		if home, err = session.DefaultHome(); err != nil {
			return err
		}
	}
	opts.GlobalDir = home
	switch f.compactor {
	case "digest":
	case "summary":
		opts.Compactor = &compaction.Summary{}
	default:
		return fmt.Errorf(`--compactor must be "digest" or "summary", not %q`, f.compactor)
	}
	if !f.memory {
		opts.Store = session.NewJSONL(home, session.Options{})
	}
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

func openProvider(f flags) (contract.Provider, error) {
	switch {
	case f.mock != "" && f.provider != "":
		return nil, errors.New("use either --mock or --provider, not both")
	case f.mock != "":
		return larptest.LoadScript(f.mock)
	case f.provider != "":
		if f.model == "" {
			return nil, errors.New("--provider needs --model")
		}
		return contract.OpenProvider(f.provider, f.model)
	}
	names := contract.Providers()
	if len(names) == 0 {
		return nil, errors.New("no model: pass --mock script.json (no providers are registered in this binary)")
	}
	return nil, fmt.Errorf("no model: pass --provider (one of: %s) and --model", strings.Join(names, ", "))
}
