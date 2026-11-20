package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/decide"
	"github.com/TangerineGlacier/larp/core/decide/classify"
	"github.com/TangerineGlacier/larp/core/decide/decisionlog"
	"github.com/TangerineGlacier/larp/core/decide/policy"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/rpc"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/settings"
	"github.com/TangerineGlacier/larp/core/tool"
)

// decideBuilders adds decision hook implementations to the ones that ship with larp. It is nil
// in the binary; tests set it.
var decideBuilders map[policy.Hook]decide.Builder

// decideOpenBackend replaces how backends are opened (nil: classify.Open). Tests set it.
var decideOpenBackend func(classify.BackendConfig) (contract.Classifier, error)

// newReplayCmd is `larp replay <session> --policy hooks.json`: try the decision layer on a
// recorded session without calling a model (PLAN D0, CORE-097).
func newReplayCmd(stdout, stderr io.Writer) *cobra.Command {
	var home, policyFile, output string
	cmd := &cobra.Command{
		Use:   "replay <session> --policy hooks.json",
		Short: "Run the decision hooks, in shadow mode, over a recorded session",
		Long: "replay feeds the user messages of a recorded session through the RPC server, with the recorded " +
			"assistant replies as the model (a scripted MockProvider) and the recorded tool results as the tools, " +
			"so no model is called and nothing on disk is touched. Every decision hook of the policy runs in " +
			"shadow mode: it asks its classifier backends (settings.json decide.backends) what it would do and " +
			"logs it, and never acts. The decision records are written as JSON lines, one per decision, for " +
			"scripts/plot-decisions.py. <session> is a session ID or a .jsonl path.",
		Example: "  larp replay ~/.larp/sessions/--repo--/2026-11-20_ses.jsonl --policy hooks.json > decisions.jsonl\n" +
			"  python3 scripts/plot-decisions.py decisions.jsonl",
		Args:         cobra.ExactArgs(1),
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runReplay(cmd.Context(), replayOptions{
				Home: home, Policy: policyFile, Output: output, Session: args[0], Builders: decideBuilders,
			}, stdout, stderr)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&home, "home", "", "L.A.R.P. home for sessions and settings (default $LARP_HOME or ~/.larp)")
	fl.StringVar(&policyFile, "policy", "", "the policy file to try (default: hooks.json in the home directory)")
	fl.StringVarP(&output, "output", "o", "", "write the decision records here (default stdout)")
	return cmd
}

type replayOptions struct {
	Home, Policy, Output, Session string
	Builders                      map[policy.Hook]decide.Builder
}

// recording is what replay takes from a session: the user prompts, the assistant replies as a
// script, and the tool results by call.
type recording struct {
	prompts []contract.Blocks
	scripts []larptest.TurnScript
	results map[string]*contract.ToolResultMessage
	tools   []string
	cwd     string
	model   contract.ModelInfo
}

func runReplay(ctx context.Context, o replayOptions, stdout, stderr io.Writer) error {
	f := flags{home: o.Home}
	home, err := larpHome(f)
	if err != nil {
		return err
	}
	st, err := settings.Load(home)
	if err != nil {
		return err
	}
	backends := st.DecideBackends()
	names := slices.Sorted(maps.Keys(backends))
	var loaded *policy.Loaded
	if o.Policy != "" {
		loaded, err = policy.LoadFile(o.Policy, names)
	} else {
		loaded, err = policy.Load(policy.LoadOptions{Home: home, Backends: names})
	}
	if err != nil {
		return err
	}
	pol := loaded.Policy.Shadowed()
	if !slices.ContainsFunc(policy.Hooks, func(h policy.Hook) bool { return pol.Hook(h).Active() }) {
		return errors.New("the policy has no hook that is on or in shadow mode with a tier to ask: nothing to replay " +
			"(set tiers in the policy file, and define the backends under decide.backends in settings.json)")
	}

	sess, err := openRecorded(ctx, home, o.Session)
	if err != nil {
		return err
	}
	rec, err := readRecording(sess)
	if err != nil {
		return err
	}
	if len(rec.prompts) == 0 {
		return errors.New("the session has no user messages to replay")
	}

	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	layer := decide.Extension(decide.Options{Policy: pol, Backends: backends, Builders: o.Builders, OpenBackend: decideOpenBackend, Logger: logger})
	entries, summary, err := driveReplay(ctx, rec, layer)
	if err != nil {
		return err
	}

	decisions, readErr := decisionlog.Read(entries)
	out := stdout
	if o.Output != "" {
		file, err := os.Create(o.Output)
		if err != nil {
			return err
		}
		defer file.Close()
		out = file
	}
	if err := decisionlog.WriteJSONL(out, decisions); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "replayed %d prompts in %d turns: %s\n", len(rec.prompts), len(rec.scripts), summarize(decisions, summary))
	if readErr != nil {
		return fmt.Errorf("some decision records could not be read: %w", readErr)
	}
	return nil
}

// openRecorded opens a session by ID or .jsonl path.
func openRecorded(ctx context.Context, home, ref string) (contract.Session, error) {
	store := session.NewJSONL(home, session.Options{})
	if strings.HasSuffix(ref, ".jsonl") {
		return store.OpenFile(ctx, ref)
	}
	return store.Open(ctx, ref)
}

// readRecording takes the conversation along the session's current branch.
func readRecording(sess contract.Session) (*recording, error) {
	path, err := sess.PathTo("")
	if err != nil {
		return nil, err
	}
	rec := &recording{results: map[string]*contract.ToolResultMessage{}, cwd: sess.Header().CWD}
	toolSet := map[string]bool{}
	for _, e := range path {
		switch e := e.(type) {
		case *contract.ModelChangeEntry:
			rec.model = contract.ModelInfo{ID: e.Model, Provider: e.Provider, API: "replay", DisplayName: e.Model}
		case *contract.MessageEntry:
			switch m := e.Message.(type) {
			case *contract.UserMessage:
				if m.Origin == contract.OriginExtension || len(m.Content) == 0 {
					continue // a hook injected it, and a replay of hooks must not need it
				}
				rec.prompts = append(rec.prompts, m.Content)
			case *contract.AssistantMessage:
				b := larptest.Turn().Chunk(1 << 20)
				if m.Usage != nil && (m.Usage.InputTokens != 0 || m.Usage.OutputTokens != 0) {
					b.Usage(m.Usage.InputTokens, m.Usage.OutputTokens)
				}
				for _, blk := range m.Content {
					switch blk := blk.(type) {
					case *contract.TextBlock:
						b.Text(blk.Text)
					case *contract.ThinkingBlock:
						if blk.Redacted {
							b.RedactedThinking(blk.Signature)
						} else {
							b.Thinking(blk.Thinking, blk.Signature)
						}
					case *contract.ToolCallBlock:
						args := string(blk.Args)
						if args == "" {
							args = "{}"
						}
						b.ToolCallID(blk.ID, blk.Name, args)
						toolSet[blk.Name] = true
					}
				}
				rec.scripts = append(rec.scripts, b.Build())
			case *contract.ToolResultMessage:
				rec.results[m.ToolCallID] = m
			}
		}
	}
	rec.tools = slices.Sorted(maps.Keys(toolSet))
	if rec.cwd == "" {
		rec.cwd = os.TempDir()
	} else if fi, err := os.Stat(rec.cwd); err != nil || !fi.IsDir() {
		rec.cwd = os.TempDir() // the project is gone; the replayed tools do not touch it anyway
	}
	if rec.model.ID == "" {
		rec.model = contract.ModelInfo{ID: "recorded", Provider: "replay", API: "replay", DisplayName: "recorded"}
	}
	return rec, nil
}

// replayTool answers a call with the result recorded for it, instead of running anything.
type replayTool struct {
	name    string
	results map[string]*contract.ToolResultMessage
}

func (t replayTool) Spec() contract.ToolSpec {
	return contract.ToolSpec{Name: t.name, Description: "Replayed from a recording.", InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (replayTool) Concurrency(json.RawMessage, *contract.ToolContext) contract.Concurrency {
	return tool.Shared()
}

func (t replayTool) Execute(_ context.Context, _ json.RawMessage, tc *contract.ToolContext) (contract.ToolResult, error) {
	r, ok := t.results[tc.ToolCallID]
	if !ok {
		return tool.Fail("no result was recorded for this call"), nil
	}
	return contract.ToolResult{Content: r.Content, Details: r.Details, IsError: r.IsError}, nil
}

// replaySummary counts what the stream showed while replaying.
type replaySummary struct{ hookErrors int }

// driveReplay runs the recording through an in-process RPC server and returns the session's
// entries (read with get_entries) once every prompt has been answered.
func driveReplay(ctx context.Context, rec *recording, layer *decide.Layer) ([]contract.SessionEntry, replaySummary, error) {
	var sum replaySummary
	tools := make([]contract.Tool, len(rec.tools))
	for i, name := range rec.tools {
		tools[i] = replayTool{name: name, results: rec.results}
	}
	provider := larptest.NewMockProvider(rec.scripts...).WithInfo(rec.model)

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	served := make(chan error, 1)
	go func() {
		served <- rpc.Serve(ctx, inR, outW, rpc.Options{
			Provider: provider, CWD: rec.cwd, Tools: tools, Extensions: []contract.Extension{layer},
			System: []contract.Section{{Name: "replay", Text: "This is a replay of a recorded session."}},
		})
		_ = outW.Close()
	}()
	lines := make(chan contract.RPCOutLine, 256)
	var readErr error
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(lines)
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<26)
		for sc.Scan() {
			l, err := contract.UnmarshalRPCOutLine(sc.Bytes())
			if err != nil {
				readErr = err
				return
			}
			lines <- l
		}
	}()
	finish := func(err error) error {
		_ = inW.Close()
		cancel()
		_ = outR.Close()
		wg.Wait()
		if serr := <-served; err == nil {
			err = serr
		}
		if err == nil {
			err = readErr
		}
		return err
	}

	send := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		_, err = inW.Write(append(b, '\n'))
		return err
	}
	// next reads lines until one satisfies done.
	next := func(done func(contract.RPCOutLine) bool) error {
		for l := range lines {
			if l.Event != nil {
				if e, ok := l.Event.Event.(*contract.ErrorEvent); ok && e.Source == contract.SourceHook {
					sum.hookErrors++
				}
			}
			if done(l) {
				return nil
			}
		}
		return errors.New("the replay server stopped")
	}
	respond := func(id string, into any) error {
		var resp *contract.RPCResponse
		if err := next(func(l contract.RPCOutLine) bool {
			if l.Response != nil && l.Response.ID == id {
				resp = l.Response
				return true
			}
			return false
		}); err != nil {
			return err
		}
		if !resp.Success {
			return fmt.Errorf("%s: %s", resp.Command, resp.Error)
		}
		if into != nil {
			return json.Unmarshal(resp.Data, into)
		}
		return nil
	}

	if err := next(func(l contract.RPCOutLine) bool { return l.Ready != nil }); err != nil {
		return nil, sum, finish(err)
	}
	for i, blocks := range rec.prompts {
		cmd := map[string]any{"id": fmt.Sprint("p", i+1), "type": contract.RPCPrompt}
		var images []*contract.ImageBlock
		var text []string
		for _, b := range blocks {
			switch b := b.(type) {
			case *contract.TextBlock:
				text = append(text, b.Text)
			case *contract.ImageBlock:
				images = append(images, b)
			}
		}
		cmd["message"] = strings.Join(text, "\n")
		if len(images) > 0 {
			cmd["images"] = images
		}
		if err := send(cmd); err != nil {
			return nil, sum, finish(err)
		}
		if err := respond(fmt.Sprint("p", i+1), nil); err != nil {
			return nil, sum, finish(fmt.Errorf("prompt %d: %w", i+1, err))
		}
		var end *contract.AgentEnd
		if err := next(func(l contract.RPCOutLine) bool {
			if l.Event != nil {
				end, _ = l.Event.Event.(*contract.AgentEnd)
			}
			return end != nil
		}); err != nil {
			return nil, sum, finish(err)
		}
		if end.Reason != contract.EndCompleted {
			return nil, sum, finish(fmt.Errorf("prompt %d ended %s: the replay diverged from the recording (the recorded reply or tool result did not fit)", i+1, end.Reason))
		}
	}

	if err := send(map[string]any{"id": "entries", "type": contract.RPCGetEntries}); err != nil {
		return nil, sum, finish(err)
	}
	var data struct {
		Entries []json.RawMessage `json:"entries"`
	}
	if err := respond("entries", &data); err != nil {
		return nil, sum, finish(err)
	}
	entries := make([]contract.SessionEntry, 0, len(data.Entries))
	for _, raw := range data.Entries {
		e, err := contract.UnmarshalEntry(raw)
		if err != nil {
			return nil, sum, finish(err)
		}
		entries = append(entries, e)
	}
	_ = send(map[string]any{"id": "bye", "type": contract.RPCShutdown})
	return entries, sum, finish(nil)
}

// summarize is the one line replay prints: decisions per hook, how many were shadow, and failures.
func summarize(decisions []decisionlog.Decision, sum replaySummary) string {
	if len(decisions) == 0 {
		return "no decisions (no hook implementation is active for this policy yet)"
	}
	perHook := map[string]int{}
	failed := 0
	for _, d := range decisions {
		perHook[d.Hook]++
		if d.Error != "" {
			failed++
		}
	}
	var parts []string
	for _, h := range slices.Sorted(maps.Keys(perHook)) {
		parts = append(parts, fmt.Sprintf("%s=%d", h, perHook[h]))
	}
	s := fmt.Sprintf("%d decisions (%s)", len(decisions), strings.Join(parts, ", "))
	if failed > 0 {
		s += fmt.Sprintf(", %d with a backend failure", failed)
	}
	if sum.hookErrors > 0 {
		s += fmt.Sprintf(", %d hook errors", sum.hookErrors)
	}
	return s
}
