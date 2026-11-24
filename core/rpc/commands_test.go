package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
	"github.com/TangerineGlacier/larp/core/subagent"
)

var registerCmdOnce sync.Once

// registerCmdProviders registers "rpc-cmd" models: "think" reasons, "plain" does not.
func registerCmdProviders() {
	registerCmdOnce.Do(func() {
		contract.RegisterProvider("rpc-cmd", func(model string) (contract.Provider, error) {
			return larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: model, Provider: "rpc-cmd", SupportsThinking: model == "think"}), nil
		})
	})
}

func call[T any](t *testing.T, c *client, cmd map[string]any) T {
	t.Helper()
	r, _ := c.response(c.send(cmd))
	return data[T](t, r)
}

func fail(t *testing.T, c *client, cmd map[string]any, code string) {
	t.Helper()
	if r, _ := c.response(c.send(cmd)); r.Success || r.Code != code || r.Error == "" {
		t.Errorf("%v: %+v", cmd, r)
	}
}

func TestModelCommands(t *testing.T) {
	registerCmdProviders()
	think := contract.ModelInfo{ID: "think", Provider: "rpc-cmd", SupportsThinking: true}
	plain := contract.ModelInfo{ID: "plain", Provider: "rpc-cmd"}
	c := startServer(t, Options{Provider: larptest.NewMockProvider().WithInfo(think), Models: []contract.ModelInfo{think, plain}})
	c.next()

	if m := call[map[string][]contract.ModelInfo](t, c, map[string]any{"type": "get_available_models"})["models"]; len(m) != 2 || m[1].ID != "plain" {
		t.Errorf("models %+v", m)
	}
	levels := func() []contract.ThinkingLevel {
		return call[map[string][]contract.ThinkingLevel](t, c, map[string]any{"type": "get_available_thinking_levels"})["levels"]
	}
	if got := levels(); len(got) != 5 || got[0] != contract.ThinkingOff || got[4] != contract.ThinkingHigh {
		t.Errorf("levels %v", got)
	}
	stateLevel := func() contract.ThinkingLevel {
		return call[contract.AgentState](t, c, map[string]any{"type": "get_state"}).ThinkingLevel
	}

	// set_thinking_level, and cycling through the levels the model supports.
	if r, _ := c.response(c.send(map[string]any{"type": "set_thinking_level", "level": "medium"})); !r.Success || r.Data != nil {
		t.Errorf("set_thinking_level %+v", r)
	}
	if stateLevel() != contract.ThinkingMedium {
		t.Errorf("level %s", stateLevel())
	}
	if d := call[map[string]contract.ThinkingLevel](t, c, map[string]any{"type": "cycle_thinking_level"}); d["level"] != contract.ThinkingHigh {
		t.Errorf("cycle %v", d)
	}
	if d := call[map[string]contract.ThinkingLevel](t, c, map[string]any{"type": "cycle_thinking_level"}); d["level"] != contract.ThinkingOff {
		t.Errorf("cycle wraps to %v", d)
	}
	fail(t, c, map[string]any{"type": "set_thinking_level", "level": "turbo"}, contract.RPCErrInvalidParams)
	fail(t, c, map[string]any{"type": "set_thinking_level"}, contract.RPCErrInvalidParams)

	// cycle_model moves to the next model and clamps the level to it.
	c.response(c.send(map[string]any{"type": "set_thinking_level", "level": "high"}))
	res := call[contract.ModelCycleResult](t, c, map[string]any{"type": "cycle_model"})
	if res.Model.ID != "plain" || res.ThinkingLevel != contract.ThinkingOff || res.IsScoped {
		t.Errorf("cycle_model %+v", res)
	}
	if stateLevel() != contract.ThinkingOff || len(levels()) != 1 {
		t.Error("the new model should only support off")
	}
	// A model that does not reason has nothing to cycle (null), and a level is clamped to off.
	if r, _ := c.response(c.send(map[string]any{"type": "cycle_thinking_level"})); !r.Success || string(r.Data) != "null" {
		t.Errorf("cycle_thinking_level on a plain model: %+v", r)
	}
	c.response(c.send(map[string]any{"type": "set_thinking_level", "level": "high"}))
	if stateLevel() != contract.ThinkingOff {
		t.Error("level not clamped")
	}
	if res := call[contract.ModelCycleResult](t, c, map[string]any{"type": "cycle_model"}); res.Model.ID != "think" {
		t.Errorf("cycle wraps to %+v", res)
	}

	// With one model there is nothing to cycle to.
	c2 := startServer(t, Options{Provider: larptest.NewMockProvider()})
	c2.next()
	if r, _ := c2.response(c2.send(map[string]any{"type": "cycle_model"})); !r.Success || string(r.Data) != "null" {
		t.Errorf("cycle_model with one model: %+v", r)
	}
	if m := call[map[string][]contract.ModelInfo](t, c2, map[string]any{"type": "get_available_models"})["models"]; len(m) != 1 || m[0].ID != "mock-1" {
		t.Errorf("default models %+v", m)
	}
}

// The thinking level is a session entry, so it survives a resume.
func TestThinkingLevelPersists(t *testing.T) {
	store := session.NewJSONL(t.TempDir(), session.Options{})
	c := startServer(t, Options{Provider: larptest.NewMockProvider(), Store: store})
	c.next()
	st := call[contract.AgentState](t, c, map[string]any{"type": "get_state"})
	c.response(c.send(map[string]any{"type": "set_thinking_level", "level": "low"}))
	c.response(c.send(map[string]any{"type": "set_thinking_level", "level": "low"})) // no change, no entry
	sess := mustOpen(t, store, st.SessionID)
	n := 0
	for _, e := range sess.Entries() {
		if tc, ok := e.(*contract.ThinkingLevelChangeEntry); ok && tc.ThinkingLevel == "low" {
			n++
		}
	}
	if sc, _ := sess.Context(); sc.ThinkingLevel != "low" || n != 1 {
		t.Errorf("session level %q, %d entries", sc.ThinkingLevel, n)
	}
	c.response(c.send(map[string]any{"type": "new_session"}))
	c.response(c.send(map[string]any{"type": "switch_session", "sessionPath": st.SessionID}))
	if got := call[contract.AgentState](t, c, map[string]any{"type": "get_state"}).ThinkingLevel; got != contract.ThinkingLow {
		t.Errorf("level after resume %s", got)
	}
}

// converse runs two prompts so the session has messages, usage and a tool-free tree.
func converse(t *testing.T, store contract.SessionStore) *client {
	p := larptest.NewMockProvider(
		larptest.Turn().Text("first answer").Usage(900, 40).Build(),
		larptest.Turn().Text("second answer").Usage(1000, 50).Build(),
	)
	c := startServer(t, Options{Provider: p, Store: store})
	c.next()
	for _, m := range []string{"one", "two"} {
		c.response(c.send(map[string]any{"type": "prompt", "message": m}))
		c.until(contract.EventAgentEnd)
	}
	return c
}

func TestSessionStatsAndText(t *testing.T) {
	c := converse(t, session.NewJSONL(t.TempDir(), session.Options{}))
	st := call[contract.SessionStats](t, c, map[string]any{"type": "get_session_stats"})
	if st.UserMessages != 2 || st.AssistantMessages != 2 || st.TotalMessages != 5 || // the system message counts, as in pi
		st.ToolCalls != 0 || st.ToolResults != 0 ||
		st.Tokens.Input != 1900 || st.Tokens.Output != 90 || st.Tokens.Total != 1990 || st.SessionFile == "" || st.SessionID == "" {
		t.Errorf("stats %+v", st)
	}
	if st.ContextUsage == nil || st.ContextUsage.ContextWindow != 200000 || st.ContextUsage.Tokens <= 0 || st.ContextUsage.Percent <= 0 {
		t.Errorf("context usage %+v", st.ContextUsage)
	}
	if got := call[map[string]*string](t, c, map[string]any{"type": "get_last_assistant_text"})["text"]; got == nil || *got != "second answer" {
		t.Errorf("last text %v", got)
	}
	// Nothing said yet: null.
	c.response(c.send(map[string]any{"type": "new_session"}))
	if r, _ := c.response(c.send(map[string]any{"type": "get_last_assistant_text"})); string(r.Data) != `{"text":null}` {
		t.Errorf("empty session: %s", r.Data)
	}
}

func TestSessionNameAndCommands(t *testing.T) {
	c := converse(t, session.NewJSONL(t.TempDir(), session.Options{}))
	c.response(c.send(map[string]any{"type": "set_session_name", "name": "  fix the build  "}))
	st := call[contract.AgentState](t, c, map[string]any{"type": "get_state"})
	if st.SessionName != "fix the build" {
		t.Errorf("name %q", st.SessionName)
	}
	if l := call[map[string][]contract.SessionSummary](t, c, map[string]any{"type": "list_sessions"})["sessions"]; len(l) != 1 || l[0].Name != "fix the build" {
		t.Errorf("listing %+v", l)
	}
	fail(t, c, map[string]any{"type": "set_session_name", "name": "  "}, contract.RPCErrInvalidParams)
	if cmds := call[map[string][]contract.RPCSlashCommand](t, c, map[string]any{"type": "get_commands"})["commands"]; cmds == nil || len(cmds) != 0 {
		t.Errorf("commands %v", cmds)
	}
}

func TestEntriesTreeAndForkMessages(t *testing.T) {
	store := session.NewJSONL(t.TempDir(), session.Options{})
	c := converse(t, store)
	all := call[struct {
		Entries []json.RawMessage `json:"entries"`
		LeafID  *string           `json:"leafId"`
	}](t, c, map[string]any{"type": "get_entries"})
	if len(all.Entries) < 4 || all.LeafID == nil {
		t.Fatalf("entries %d, leaf %v", len(all.Entries), all.LeafID)
	}
	var ids []string
	for _, raw := range all.Entries {
		var e struct{ ID string }
		_ = json.Unmarshal(raw, &e)
		ids = append(ids, e.ID)
	}
	if ids[len(ids)-1] != *all.LeafID {
		t.Errorf("leaf %s is not the last entry %s", *all.LeafID, ids[len(ids)-1])
	}
	since := call[struct{ Entries []json.RawMessage }](t, c, map[string]any{"type": "get_entries", "since": ids[len(ids)-3]})
	if len(since.Entries) != 2 {
		t.Errorf("since: %d entries, want 2", len(since.Entries))
	}
	if r, _ := c.response(c.send(map[string]any{"type": "get_entries", "since": ids[len(ids)-1]})); !strings.Contains(string(r.Data), `"entries":[]`) {
		t.Errorf("since the leaf: %s", r.Data)
	}
	fail(t, c, map[string]any{"type": "get_entries", "since": "nope"}, contract.RPCErrNotFound)

	fm := call[map[string][]contract.ForkMessage](t, c, map[string]any{"type": "get_fork_messages"})["messages"]
	if len(fm) != 2 || fm[0].Text != "one" || fm[1].Text != "two" || fm[0].EntryID == "" {
		t.Errorf("fork messages %+v", fm)
	}

	// Branch back to the first answer and answer again: the tree forks there, and a label shows.
	sess := mustOpen(t, store, call[contract.AgentState](t, c, map[string]any{"type": "get_state"}).SessionID)
	var firstAnswer string
	for _, e := range sess.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok && me.Message.Role() == contract.RoleAssistant && firstAnswer == "" {
			firstAnswer = e.Base().ID
		}
	}
	if _, err := sess.Append(context.Background(), &contract.LabelEntry{TargetID: firstAnswer, Label: "checkpoint"}); err != nil {
		t.Fatal(err)
	}
	// The label went to the file; reload the session so the server sees it.
	c.response(c.send(map[string]any{"type": "new_session"}))
	c.response(c.send(map[string]any{"type": "switch_session", "sessionPath": sess.Header().ID}))
	type node struct {
		Entry    struct{ ID string }
		Children []*node
		Label    string
		LabelTS  string `json:"labelTimestamp"`
	}
	tree := call[struct {
		Tree   []*node `json:"tree"`
		LeafID *string `json:"leafId"`
	}](t, c, map[string]any{"type": "get_tree"})
	if len(tree.Tree) != 1 || tree.LeafID == nil {
		t.Fatalf("tree roots %d", len(tree.Tree))
	}
	var walk func(n *node) (depth int, labelled *node)
	walk = func(n *node) (int, *node) {
		best, lab := 0, (*node)(nil)
		if n.Label != "" {
			lab = n
		}
		for _, ch := range n.Children {
			d, l := walk(ch)
			best = max(best, d)
			if l != nil {
				lab = l
			}
		}
		return best + 1, lab
	}
	depth, labelled := walk(tree.Tree[0])
	if depth < 5 || labelled == nil || labelled.Entry.ID != firstAnswer || labelled.Label != "checkpoint" || labelled.LabelTS == "" {
		t.Errorf("tree depth %d, labelled %+v", depth, labelled)
	}
}

func TestSessionTreeShape(t *testing.T) {
	id := func(s string) *string { return &s }
	msg := func(i string, parent *string, ts int64) contract.SessionEntry {
		e := &contract.SessionInfoEntry{Name: i}
		e.SetBase(contract.EntryBase{ID: i, ParentID: parent, Timestamp: contract.EntryTime(ts)})
		return e
	}
	label := &contract.LabelEntry{TargetID: "a", Label: "x"}
	label.SetBase(contract.EntryBase{ID: "l1", ParentID: id("c"), Timestamp: 50})
	unlabel := &contract.LabelEntry{TargetID: "a", Label: ""}
	unlabel.SetBase(contract.EntryBase{ID: "l2", ParentID: id("l1"), Timestamp: 60})
	entries := []contract.SessionEntry{
		msg("a", nil, 1), msg("late", id("a"), 30), msg("early", id("a"), 10), msg("orphan", id("missing"), 5), msg("c", id("early"), 40), label,
	}
	tree := sessionTree(entries)
	if len(tree) != 2 || tree[0].Entry.Base().ID != "a" || tree[1].Entry.Base().ID != "orphan" {
		t.Fatalf("roots %v", tree)
	}
	if ch := tree[0].Children; len(ch) != 2 || ch[0].Entry.Base().ID != "early" || ch[1].Entry.Base().ID != "late" {
		t.Errorf("children are not oldest first: %v", ch)
	}
	if tree[0].Label != "x" || tree[0].LabelTimestamp != 50 {
		t.Errorf("label %q at %d", tree[0].Label, tree[0].LabelTimestamp)
	}
	if tree = sessionTree(append(entries, unlabel)); tree[0].Label != "" || tree[0].LabelTimestamp != 0 {
		t.Errorf("a later empty label should clear it: %q", tree[0].Label)
	}
}

func TestClone(t *testing.T) {
	store := session.NewJSONL(t.TempDir(), session.Options{})
	c := converse(t, store)
	before := call[contract.AgentState](t, c, map[string]any{"type": "get_state"})
	d := call[map[string]any](t, c, map[string]any{"type": "clone"})
	after := call[contract.AgentState](t, c, map[string]any{"type": "get_state"})
	if d["cancelled"] != false || after.SessionID == before.SessionID || after.MessageCount != 4 || d["sessionId"] != after.SessionID {
		t.Errorf("clone %+v: %+v -> %+v", d, before, after)
	}
	if got := mustOpen(t, store, after.SessionID).Header().ParentSession; got != before.SessionFile {
		t.Errorf("clone parentSession %q, want %q", got, before.SessionFile)
	}
}

func TestNewCommandsRefuseWhileRunning(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("slow answer").Build())
	pause := p.PauseAt(contract.StreamTypeTextDelta, 2)
	c := startServer(t, Options{Provider: p})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
	<-pause.Reached()
	for _, cmd := range []map[string]any{{"type": "cycle_model"}, {"type": "set_thinking_level", "level": "low"}, {"type": "cycle_thinking_level"}, {"type": "clone"}} {
		fail(t, c, cmd, contract.RPCErrBusy)
	}
	// Reads and the name are allowed while a run is active.
	for _, cmd := range []map[string]any{{"type": "get_session_stats"}, {"type": "get_tree"}, {"type": "get_entries"}, {"type": "get_available_models"}, {"type": "get_fork_messages"}} {
		if r, _ := c.response(c.send(cmd)); !r.Success {
			t.Errorf("%v: %+v", cmd, r)
		}
	}
	pause.Resume()
	c.until(contract.EventAgentEnd)
}

func state(t *testing.T, c *client) contract.AgentState {
	t.Helper()
	return call[contract.AgentState](t, c, map[string]any{"type": "get_state"})
}

func TestQueueModesAndClearQueue(t *testing.T) {
	run := func(mode string) (turns int, st contract.AgentState) {
		p := larptest.NewMockProvider(
			larptest.Turn().Chunk(1).Text("slow answer").Build(),
			larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build(), larptest.Turn().Text("three").Build(),
		)
		pause := p.PauseAt(contract.StreamTypeTextDelta, 2)
		c := startServer(t, Options{Provider: p})
		c.next()
		st = state(t, c)
		if mode != "" {
			c.response(c.send(map[string]any{"type": "set_steering_mode", "mode": mode}))
		}
		c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
		<-pause.Reached()
		for _, m := range []string{"first", "second"} {
			c.response(c.send(map[string]any{"type": "steer", "message": m}))
		}
		pause.Resume()
		events := c.until(contract.EventAgentEnd)
		return events[len(events)-1].(*contract.AgentEnd).Turns, st
	}
	if turns, st := run(""); turns != 3 || st.SteeringMode != contract.QueueOneAtATime || st.FollowUpMode != contract.QueueOneAtATime {
		t.Errorf("default (one-at-a-time): %d turns, state %+v", turns, st)
	}
	if turns, _ := run("one-at-a-time"); turns != 3 {
		t.Errorf("one-at-a-time: %d turns, want 3 (the prompt and one turn per steer)", turns)
	}
	if turns, _ := run("all"); turns != 2 {
		t.Errorf("all: %d turns, want 2 (both steers in one turn)", turns)
	}

	// clear_queue returns what was queued and empties both queues; the modes validate and persist.
	p := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("slow answer").Build())
	pause := p.PauseAt(contract.StreamTypeTextDelta, 2)
	c := startServer(t, Options{Provider: p})
	c.next()
	fail(t, c, map[string]any{"type": "set_steering_mode", "mode": "some"}, contract.RPCErrInvalidParams)
	fail(t, c, map[string]any{"type": "set_follow_up_mode"}, contract.RPCErrInvalidParams)
	c.response(c.send(map[string]any{"type": "set_follow_up_mode", "mode": "all"}))
	c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
	<-pause.Reached()
	c.response(c.send(map[string]any{"type": "steer", "message": "s1"}))
	c.response(c.send(map[string]any{"type": "follow_up", "message": "f1"}))
	c.response(c.send(map[string]any{"type": "follow_up", "message": "f2"}))
	if st := state(t, c); st.PendingMessageCount != 3 || st.FollowUpMode != contract.QueueAll {
		t.Errorf("state %+v", st)
	}
	cleared := call[contract.ClearedQueue](t, c, map[string]any{"type": "clear_queue"})
	if len(cleared.Steering) != 1 || cleared.Steering[0] != "s1" || len(cleared.FollowUp) != 2 || cleared.FollowUp[1] != "f2" {
		t.Errorf("cleared %+v", cleared)
	}
	if st := state(t, c); st.PendingMessageCount != 0 {
		t.Errorf("queue not empty: %+v", st)
	}
	if r, _ := c.response(c.send(map[string]any{"type": "clear_queue"})); string(r.Data) != `{"steering":[],"followUp":[]}` {
		t.Errorf("clearing an empty queue: %s", r.Data)
	}
	pause.Resume()
	events := c.until(contract.EventAgentEnd)
	if events[len(events)-1].(*contract.AgentEnd).Turns != 1 {
		t.Error("cleared messages were still delivered")
	}
	// The follow-up mode outlives the agent: a new session keeps it.
	c.response(c.send(map[string]any{"type": "new_session"}))
	if st := state(t, c); st.FollowUpMode != contract.QueueAll {
		t.Errorf("mode lost on new_session: %+v", st)
	}
}

func TestAutoCompactionAndRetryToggles(t *testing.T) {
	p := larptest.NewMockProvider()
	c := startServer(t, Options{Provider: p})
	c.next()
	if !state(t, c).AutoCompaction {
		t.Error("auto-compaction should start enabled")
	}
	c.response(c.send(map[string]any{"type": "set_auto_compaction", "enabled": false}))
	if state(t, c).AutoCompaction {
		t.Error("set_auto_compaction false")
	}
	c.response(c.send(map[string]any{"type": "new_session"}))
	if state(t, c).AutoCompaction {
		t.Error("the setting should survive a new session")
	}
	c.response(c.send(map[string]any{"type": "set_auto_compaction", "enabled": true}))
	if !state(t, c).AutoCompaction {
		t.Error("set_auto_compaction true")
	}
	fail(t, c, map[string]any{"type": "set_auto_compaction"}, contract.RPCErrInvalidParams)
	fail(t, c, map[string]any{"type": "set_auto_retry"}, contract.RPCErrInvalidParams)

	// Retrying belongs to the provider: the commands reach one that can be told.
	if _, set := p.AutoRetry(); set {
		t.Error("retry setting changed before it was asked to")
	}
	if r, _ := c.response(c.send(map[string]any{"type": "set_auto_retry", "enabled": false})); !r.Success || r.Data != nil {
		t.Errorf("set_auto_retry %+v", r)
	}
	if on, set := p.AutoRetry(); !set || on {
		t.Errorf("provider retry = %v, %v", on, set)
	}
	if r, _ := c.response(c.send(map[string]any{"type": "abort_retry"})); !r.Success || p.RetryAborts() != 1 {
		t.Errorf("abort_retry %+v, %d aborts", r, p.RetryAborts())
	}
}

func skipWithoutPOSIXShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" && strings.EqualFold(execenv.Shell(), "cmd.exe") {
		larptest.SkipMissing(t, "needs a POSIX shell (Git Bash) on Windows")
	}
}

func TestBashCommand(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("seen").Build())
	c := startServer(t, Options{Provider: p})
	c.next()
	res := call[contract.BashResult](t, c, map[string]any{"type": "bash", "command": "echo hello"})
	if strings.TrimSpace(res.Output) != "hello" || res.ExitCode == nil || *res.ExitCode != 0 || res.Cancelled || res.Truncated {
		t.Errorf("result %+v", res)
	}
	res = call[contract.BashResult](t, c, map[string]any{"type": "bash", "command": "echo secret", "excludeFromContext": true})
	if strings.TrimSpace(res.Output) != "secret" {
		t.Errorf("result %+v", res)
	}
	skipWithoutPOSIXShell(t)
	res = call[contract.BashResult](t, c, map[string]any{"type": "bash", "command": "echo oops >&2; exit 3"})
	if strings.TrimSpace(res.Output) != "oops" || res.ExitCode == nil || *res.ExitCode != 3 {
		t.Errorf("failing command %+v", res)
	}
	fail(t, c, map[string]any{"type": "bash"}, contract.RPCErrInvalidParams)

	// All three are recorded as bashExecution messages and counted.
	msgs := call[map[string]contract.Messages](t, c, map[string]any{"type": "get_messages"})["messages"]
	var bash []*contract.BashExecutionMessage
	for _, m := range msgs {
		if b, ok := m.(*contract.BashExecutionMessage); ok {
			bash = append(bash, b)
		}
	}
	if len(bash) != 3 || bash[0].Command != "echo hello" || bash[1].ExcludeFromContext != true || bash[2].ExitCode == nil || *bash[2].ExitCode != 3 {
		t.Fatalf("recorded %+v", bash)
	}
	// The model sees the first and the third, not the excluded one.
	c.response(c.send(map[string]any{"type": "prompt", "message": "what happened?"}))
	c.until(contract.EventAgentEnd)
	var seen strings.Builder
	for _, m := range p.Requests()[0].Messages {
		if u, ok := m.(*contract.UserMessage); ok {
			seen.WriteString(u.Content.Text())
		}
	}
	if !strings.Contains(seen.String(), "echo hello") || strings.Contains(seen.String(), "secret") {
		t.Errorf("the model saw:\n%s", seen.String())
	}
}

func TestAbortBash(t *testing.T) {
	skipWithoutPOSIXShell(t)
	c := startServer(t, Options{Provider: larptest.NewMockProvider()})
	c.next()
	id := c.send(map[string]any{"type": "bash", "command": "echo started; sleep 30"})
	// Other commands are handled while the command runs.
	if st := state(t, c); st.Running {
		t.Error("a user command is not a run")
	}
	time.Sleep(200 * time.Millisecond) // let the shell start
	if r, _ := c.response(c.send(map[string]any{"type": "abort_bash"})); !r.Success {
		t.Fatalf("abort_bash %+v", r)
	}
	r, _ := c.response(id)
	res := data[contract.BashResult](t, r)
	if !res.Cancelled || res.ExitCode != nil {
		t.Errorf("aborted command %+v", res)
	}
	// abort_bash with nothing running is fine.
	if r, _ := c.response(c.send(map[string]any{"type": "abort_bash"})); !r.Success {
		t.Errorf("idle abort_bash %+v", r)
	}
}

// A command run during a run joins the conversation after it, so it cannot split a tool call from its result.
func TestBashDuringRunIsHeldBack(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Chunk(1).Text("slow answer").Build())
	pause := p.PauseAt(contract.StreamTypeTextDelta, 2)
	c := startServer(t, Options{Provider: p})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
	<-pause.Reached()
	call[contract.BashResult](t, c, map[string]any{"type": "bash", "command": "echo during"})
	if n := state(t, c).MessageCount; n != 1 {
		t.Errorf("%d messages while running, want only the prompt", n)
	}
	pause.Resume()
	c.until(contract.EventAgentEnd)
	msgs := call[map[string]contract.Messages](t, c, map[string]any{"type": "get_messages"})["messages"]
	if len(msgs) != 3 || msgs[2].Role() != contract.RoleBashExecution {
		t.Errorf("after the run: %d messages, last %v", len(msgs), msgs[len(msgs)-1].Role())
	}
}

// Serve stops a running command when it exits.
func TestShutdownStopsBash(t *testing.T) {
	skipWithoutPOSIXShell(t)
	c := startServer(t, Options{Provider: larptest.NewMockProvider()})
	c.next()
	c.send(map[string]any{"type": "bash", "command": "sleep 30"})
	time.Sleep(200 * time.Millisecond)
	start := time.Now()
	if r, _ := c.response(c.send(map[string]any{"type": "shutdown"})); !r.Success {
		t.Fatalf("shutdown %+v", r)
	}
	select {
	case err := <-c.done:
		if err != nil || time.Since(start) > 10*time.Second {
			t.Errorf("Serve: %v after %v", err, time.Since(start))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return while a command was running")
	}
	c.done <- nil
}

// fakePermissions is a PermissionControl that accepts three modes.
type fakePermissions struct{ mode string }

func (f *fakePermissions) PermissionMode() string { return f.mode }
func (f *fakePermissions) SetPermissionMode(m string) error {
	switch m {
	case "ask", "auto", "off":
		f.mode = m
		return nil
	}
	return fmt.Errorf("permission mode must be one of ask, auto or off, not %q", m)
}

func TestSetPermissionMode(t *testing.T) {
	perms := &fakePermissions{mode: "ask"}
	c := startServer(t, Options{Provider: larptest.NewMockProvider(), Permissions: perms})
	ready := c.next()
	if ready.Ready == nil || !slices.Contains(ready.Ready.Capabilities, contract.RPCSetPermissionMode) {
		t.Fatalf("ready does not list set_permission_mode: %+v", ready.Ready)
	}
	r, _ := c.response(c.send(map[string]any{"type": "set_permission_mode", "permissionMode": "off"}))
	var data struct{ Mode string }
	if !r.Success || json.Unmarshal(r.Data, &data) != nil || data.Mode != "off" || perms.mode != "off" {
		t.Errorf("%+v mode=%q", r, perms.mode)
	}
	fail(t, c, map[string]any{"type": "set_permission_mode", "permissionMode": "yolo"}, contract.RPCErrInvalidParams)
	fail(t, c, map[string]any{"type": "set_permission_mode"}, contract.RPCErrInvalidParams)
	if perms.mode != "off" {
		t.Errorf("a refused mode changed the mode to %q", perms.mode)
	}

	// With no permission layer the server does not offer the command.
	c2 := startServer(t, Options{Provider: larptest.NewMockProvider()})
	if ready := c2.next(); slices.Contains(ready.Ready.Capabilities, contract.RPCSetPermissionMode) {
		t.Error("ready lists a command the server cannot run")
	}
	fail(t, c2, map[string]any{"type": "set_permission_mode", "permissionMode": "off"}, contract.RPCErrUnsupported)
}

// CORE-114: get_session_stats reports the hit ratio over the whole session.
func TestSessionStatsCache(t *testing.T) {
	i64 := func(n int64) *int64 { return &n }
	p := larptest.NewMockProvider(
		larptest.Turn().Text("first").UsagePatch(contract.UsagePatch{InputTokens: i64(100), OutputTokens: i64(5), CacheWriteTokens: i64(900)}).Build(),
		larptest.Turn().Text("second").UsagePatch(contract.UsagePatch{InputTokens: i64(100), OutputTokens: i64(5), CacheReadTokens: i64(900)}).Build(),
	)
	c := startServer(t, Options{Provider: p, Store: session.NewJSONL(t.TempDir(), session.Options{})})
	c.next()
	for _, m := range []string{"one", "two"} {
		c.response(c.send(map[string]any{"type": "prompt", "message": m}))
		c.until(contract.EventAgentEnd)
	}
	st := call[contract.SessionStats](t, c, map[string]any{"type": "get_session_stats"})
	want := contract.CacheStats{PromptTokens: 2000, ReadTokens: 900, WriteTokens: 900, HitRatio: 0.45}
	if st.Cache == nil || *st.Cache != want {
		t.Errorf("cache %+v, want %+v", st.Cache, want)
	}
	// The second call read 900 of the 1000 the first had cached: a miss of 100, under the noise floor.
	if st.CacheWaste == nil || st.CacheWaste.MissCount != 0 {
		t.Errorf("waste %+v", st.CacheWaste)
	}
	// A session without usage has none.
	c.response(c.send(map[string]any{"type": "new_session"}))
	if st := call[contract.SessionStats](t, c, map[string]any{"type": "get_session_stats"}); st.Cache != nil {
		t.Errorf("empty session cache %+v", st.Cache)
	}
}

// CORE-114: get_session_stats totals the cache misses of the whole session.
func TestSessionStatsCacheWaste(t *testing.T) {
	i64 := func(n int64) *int64 { return &n }
	p := larptest.NewMockProvider(
		larptest.Turn().Text("first").UsagePatch(contract.UsagePatch{InputTokens: i64(0), OutputTokens: i64(5), CacheWriteTokens: i64(9000)}).Build(),
		larptest.Turn().Text("second").UsagePatch(contract.UsagePatch{InputTokens: i64(9500), OutputTokens: i64(5)}).Build(),
	)
	c := startServer(t, Options{Provider: p, Store: session.NewJSONL(t.TempDir(), session.Options{})})
	c.next()
	for _, m := range []string{"one", "two"} {
		c.response(c.send(map[string]any{"type": "prompt", "message": m}))
		c.until(contract.EventAgentEnd)
	}
	st := call[contract.SessionStats](t, c, map[string]any{"type": "get_session_stats"})
	if st.CacheWaste == nil || st.CacheWaste.MissCount != 1 || st.CacheWaste.MissedTokens != 9000 {
		t.Errorf("waste %+v", st.CacheWaste)
	}
}

// recordsASubagent appends the entry a subagent tool leaves in its parent's session, as the tool
// does during a run.
type recordsASubagent struct{ once sync.Once }

func (*recordsASubagent) Name() string { return "records-a-subagent" }
func (r *recordsASubagent) Setup(api contract.ExtensionAPI) error {
	api.PrepareRequest(func(ctx context.Context, _ *contract.RequestState) error {
		var err error
		r.once.Do(func() {
			data, _ := json.Marshal(subagent.Child{Agent: "scout", Task: "look", EndReason: "completed", Usage: contract.Usage{InputTokens: 1000, OutputTokens: 50, TotalTokens: 1050}})
			err = api.AppendEntry(ctx, subagent.EntryType, data)
		})
		return err
	})
	return nil
}

// get_session_stats counts what subagents used as part of the session.
func TestSessionStatsIncludeSubagents(t *testing.T) {
	i64 := func(n int64) *int64 { return &n }
	p := larptest.NewMockProvider(larptest.Turn().Text("done").UsagePatch(contract.UsagePatch{InputTokens: i64(100), OutputTokens: i64(5)}).Build())
	c := startServer(t, Options{Provider: p, Extensions: []contract.Extension{&recordsASubagent{}}})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
	c.until(contract.EventAgentEnd)
	st := call[contract.SessionStats](t, c, map[string]any{"type": "get_session_stats"})
	if st.Tokens.Input != 1100 || st.Tokens.Output != 55 {
		t.Errorf("tokens %+v, want the subagent's 1000 and 50 included", st.Tokens)
	}
}
