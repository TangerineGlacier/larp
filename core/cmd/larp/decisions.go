package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/session"
)

// newDecisionsCmd is `larp decisions <session>`: the decision-layer records of a session
// (customType "larp.decision" entries, with their outcomes) as JSON lines, for analysis.
func newDecisionsCmd(stdout io.Writer) *cobra.Command {
	var home string
	cmd := &cobra.Command{
		Use:   "decisions <session>",
		Short: "Export a session's decision records as JSON lines",
		Long: "decisions prints one JSON object per decision the decision layer made in a session: the hook, " +
			"what it decided, whether it acted or only logged (shadow), the classifier's answers with their " +
			"probabilities, the latency, and the outcomes learned later. <session> is a session ID or a .jsonl path.",
		Example:      "  larp decisions 7f3a9c1e | jq -c 'select(.hook==\"permission\")'",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return exportDecisions(cmd.Context(), flags{home: home}, args[0], stdout)
		},
	}
	cmd.Flags().StringVar(&home, "home", "", "L.A.R.P. home for sessions (default $LARP_HOME or ~/.larp)")
	return cmd
}

func exportDecisions(ctx context.Context, f flags, id string, stdout io.Writer) error {
	home, err := larpHome(f)
	if err != nil {
		return err
	}
	store := session.NewJSONL(home, session.Options{})
	var entries []contract.SessionEntry
	if strings.HasSuffix(id, ".jsonl") {
		sess, err := store.OpenFile(ctx, id)
		if err != nil {
			return err
		}
		entries = sess.Entries()
	} else {
		sess, err := store.Open(ctx, id)
		if err != nil {
			return err
		}
		entries = sess.Entries()
	}
	decisions, readErr := decisionlog.Read(entries)
	if err := decisionlog.WriteJSONL(stdout, decisions); err != nil {
		return err
	}
	if readErr != nil {
		return fmt.Errorf("some decision records could not be read: %w", readErr)
	}
	return nil
}
