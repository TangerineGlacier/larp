// Command larp-rpc serves the L.A.R.P. engine over a JSON-lines RPC protocol on
// stdin/stdout, so another process (such as the web UI) can drive it.
//
// The protocol is documented in docs/rpc.md. The server itself lands in CORE-039.
package main

import (
	"context"
	"errors"
	"os"

	"charm.land/fang/v2"
	"charm.land/log/v2"
	"github.com/spf13/cobra"

	"github.com/sreevatsansridhar/larp/core/contract"
)

// errNotImplemented is returned until the RPC server lands in CORE-039.
var errNotImplemented = errors.New("the RPC server is not implemented yet (CORE-039)")

func main() {
	logger := log.NewWithOptions(os.Stderr, log.Options{Prefix: "larp-rpc"})
	if err := fang.Execute(context.Background(), newRootCmd(), fang.WithVersion(contract.ContractVersion)); err != nil {
		logger.Debug("exiting", "err", err)
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	var mockScript, cwd string
	cmd := &cobra.Command{
		Use:   "larp-rpc",
		Short: "Drive the L.A.R.P. engine over JSON lines on stdin/stdout",
		Long: "larp-rpc reads one JSON command per line on stdin and writes responses and engine " +
			"events as JSON lines on stdout. Logs go to stderr. See docs/rpc.md.",
		Example: "  larp-rpc --mock script.json --cwd ./repo < commands.jsonl",
		RunE: func(*cobra.Command, []string) error {
			return errNotImplemented
		},
	}
	cmd.Flags().StringVar(&mockScript, "mock", "", "replay a MockProvider script (JSON) instead of a real model")
	cmd.Flags().StringVar(&cwd, "cwd", ".", "working directory for tools")
	return cmd
}
