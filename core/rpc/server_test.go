package rpc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/execenv"
	"github.com/TangerineGlacier/larp/core/larptest"
	"github.com/TangerineGlacier/larp/core/session"
)

func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }

// client drives an in-process server over pipes.
type client struct {
	t     *testing.T
	in    *io.PipeWriter
	lines chan contract.RPCOutLine
	done  chan error
	n     int
}

func startServer(t *testing.T, opts Options) *client {
	t.Helper()
	if opts.CWD == "" && opts.Env == nil {
		dir, _ := filepath.EvalSymlinks(t.TempDir())
		opts.CWD = dir
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	c := &client{t: t, in: inW, lines: make(chan contract.RPCOutLine, 1000), done: make(chan error, 1)}
	go func() {
		c.done <- Serve(context.Background(), inR, outW, opts)
		_ = outW.Close()
	}()
	go func() {
		sc := bufio.NewScanner(outR)
		sc.Buffer(make([]byte, 0, 1<<16), 1<<24)
		for sc.Scan() {
			l, err := contract.UnmarshalRPCOutLine(sc.Bytes())
			if err != nil {
				t.Errorf("server wrote an invalid line: %v\n%s", err, sc.Bytes())
				continue
			}
			c.lines <- l
		}
		close(c.lines)
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		select {
		case err := <-c.done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("server did not stop after stdin closed")
		}
		for range c.lines {
		}
	})
	return c
}

func (c *client) next() contract.RPCOutLine {
	c.t.Helper()
	select {
	case l, ok := <-c.lines:
		if !ok {
			c.t.Fatal("server output ended")
		}
		return l
	case <-time.After(10 * time.Second):
		c.t.Fatal("timed out waiting for a line")
	}
	return contract.RPCOutLine{}
}

// send writes a command and returns its ID.
func (c *client) send(cmd map[string]any) string {
	c.t.Helper()
	c.n++
	id := fmt.Sprint(c.n)
	if _, ok := cmd["id"]; !ok {
		cmd["id"] = id
	}
	b, _ := json.Marshal(cmd)
	if _, err := c.in.Write(append(b, '\n')); err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *client) raw(line string) {
	c.t.Helper()
	if _, err := c.in.Write([]byte(line + "\n")); err != nil {
		c.t.Fatal(err)
	}
}

// response reads lines until the response to id, collecting events seen on the way.
func (c *client) response(id string) (*contract.RPCResponse, []contract.Event) {
	c.t.Helper()
	var events []contract.Event
	for {
		l := c.next()
		switch {
		case l.Response != nil && l.Response.ID == id:
			return l.Response, events
		case l.Event != nil:
			events = append(events, l.Event.Event)
		}
	}
}

// until reads events until one of type typ arrives.
func (c *client) until(typ contract.EventType) []contract.Event {
	c.t.Helper()
	var events []contract.Event
	for {
		l := c.next()
		if l.Event != nil {
			events = append(events, l.Event.Event)
			if l.Event.Event.Type() == typ {
				return events
			}
		}
	}
}

func data[T any](t *testing.T, r *contract.RPCResponse) T {
	t.Helper()
	var v T
	if !r.Success {
		t.Fatalf("response %s failed: %+v", r.Command, r.Error)
	}
	if err := json.Unmarshal(r.Data, &v); err != nil {
		t.Fatalf("data %s: %v", r.Data, err)
	}
	return v
}

func TestReadyAndPrompt(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("hello there").Build())
	c := startServer(t, Options{Provider: p})
	ready := c.next()
	if ready.Ready == nil || ready.Ready.ContractVersion != contract.ContractVersion || len(ready.Ready.Capabilities) != len(capabilities) {
		t.Fatalf("first line %+v", ready)
	}
	id := c.send(map[string]any{"type": "prompt", "message": "hi"})
	resp, before := c.response(id)
	if len(before) != 0 {
		t.Errorf("%d events arrived before the prompt's response", len(before))
	}
	run := data[map[string]string](t, resp)
	events := c.until(contract.EventAgentEnd)
	if err := larptest.CheckEventOrder(events); err != nil {
		t.Fatal(err)
	}
	if events[0].Meta().RunID != run["runId"] || events[len(events)-1].(*contract.AgentEnd).FinalMessage.Content.Text() != "hello there" {
		t.Errorf("run %s events %d", run["runId"], len(events))
	}
	// get_messages and get_state.
	msgs := data[map[string]contract.Messages](t, func() *contract.RPCResponse {
		r, _ := c.response(c.send(map[string]any{"type": "get_messages"}))
		return r
	}())
	if len(msgs["messages"]) != 2 {
		t.Errorf("messages %d", len(msgs["messages"]))
	}
	r, _ := c.response(c.send(map[string]any{"type": "get_state"}))
	st := data[contract.AgentState](t, r)
	if st.Running || st.MessageCount != 2 || st.SessionID == "" || st.Model.ID != "mock-1" {
		t.Errorf("state %+v", st)
	}
}

func TestBusySteerAbort(t *testing.T) {
	p := larptest.NewMockProvider(
		larptest.Turn().Chunk(1).Text("slow answer").Build(),
		larptest.Turn().Text("after steer").Build(),
		larptest.Turn().Chunk(1).Text("will be aborted").Build(),
	)
	pause := p.PauseAt(contract.StreamTypeTextDelta, 2)
	c := startServer(t, Options{Provider: p})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
	<-pause.Reached()
	r, _ := c.response(c.send(map[string]any{"type": "prompt", "message": "again"}))
	if r.Success || r.Code != contract.RPCErrBusy {
		t.Errorf("busy prompt %+v", r)
	}
	for _, typ := range []string{"new_session", "switch_session", "branch", "fork", "set_model", "compact"} {
		cmd := map[string]any{"type": typ, "sessionPath": "x", "entryId": "x", "provider": "a", "modelId": "b"}
		if r, _ := c.response(c.send(cmd)); r.Success || r.Code != contract.RPCErrBusy {
			t.Errorf("%s while running: %+v", typ, r.Error)
		}
	}
	r, _ = c.response(c.send(map[string]any{"type": "steer", "message": "use tabs"}))
	if d := data[map[string]string](t, r); d["disposition"] != "queued" {
		t.Errorf("steer %+v", d)
	}
	pause.Resume()
	events := c.until(contract.EventAgentEnd)
	if events[len(events)-1].(*contract.AgentEnd).Turns != 2 {
		t.Error("steer was not injected as a second turn")
	}

	pause2 := p.PauseAt(contract.StreamTypeTextDelta, 15)
	c.response(c.send(map[string]any{"type": "prompt", "message": "third"}))
	<-pause2.Reached()
	r, _ = c.response(c.send(map[string]any{"type": "abort"}))
	if d := data[map[string]bool](t, r); !d["aborted"] {
		t.Errorf("abort %+v", d)
	}
	pause2.Resume()
	ev := c.until(contract.EventAgentEnd)
	if ev[len(ev)-1].(*contract.AgentEnd).Reason != contract.EndAborted {
		t.Error("run not aborted")
	}
	r, _ = c.response(c.send(map[string]any{"type": "abort"}))
	if d := data[map[string]bool](t, r); d["aborted"] {
		t.Error("abort while idle reported a run")
	}
	// steer while idle starts a run.
	p2 := larptest.NewMockProvider(larptest.Turn().Text("x").Build())
	c2 := startServer(t, Options{Provider: p2})
	c2.next()
	r, _ = c2.response(c2.send(map[string]any{"type": "follow_up", "message": "hello"}))
	if d := data[map[string]string](t, r); d["disposition"] != "started" || d["runId"] == "" {
		t.Errorf("idle follow_up %+v", d)
	}
	c2.until(contract.EventAgentEnd)
}

// A prompt sent during a run is queued when it says how, and refused otherwise.
func TestPromptStreamingBehavior(t *testing.T) {
	p := larptest.NewMockProvider(
		larptest.Turn().Chunk(1).Text("slow answer").Build(),
		larptest.Turn().Text("after steer").Build(),
		larptest.Turn().Text("after follow-up").Build(),
	)
	pause := p.PauseAt(contract.StreamTypeTextDelta, 2)
	c := startServer(t, Options{Provider: p})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
	<-pause.Reached()
	for _, behavior := range []string{"steer", "followUp"} {
		r, _ := c.response(c.send(map[string]any{"type": "prompt", "message": "more " + behavior, "streamingBehavior": behavior}))
		if d := data[map[string]string](t, r); d["disposition"] != "queued" || d["runId"] == "" {
			t.Errorf("%s: %+v", behavior, d)
		}
	}
	r, _ := c.response(c.send(map[string]any{"type": "prompt", "message": "no behavior"}))
	if r.Success || r.Code != contract.RPCErrBusy || !strings.Contains(r.Error, "streamingBehavior") {
		t.Errorf("busy prompt without a behavior: %+v", r)
	}
	st := data[contract.AgentState](t, func() *contract.RPCResponse {
		r, _ := c.response(c.send(map[string]any{"type": "get_state"}))
		return r
	}())
	if !st.Running || st.PendingMessageCount != 2 || st.ThinkingLevel != contract.ThinkingOff {
		t.Errorf("state %+v", st)
	}
	pause.Resume()
	events := c.until(contract.EventAgentEnd)
	if events[len(events)-1].(*contract.AgentEnd).Turns != 3 {
		t.Error("the steer and the follow-up were not both run")
	}
}

func TestSessionsOverRPC(t *testing.T) {
	store := session.NewJSONL(t.TempDir(), session.Options{})
	p := larptest.NewMockProviderFunc(func(req *contract.Request, _ int) larptest.TurnScript {
		last := req.Messages[len(req.Messages)-1].(*contract.UserMessage).Content.Text()
		return larptest.Turn().Text("re: " + last).Build()
	})
	c := startServer(t, Options{Provider: p, Store: store})
	c.next()
	stateOf := func() contract.AgentState {
		r, _ := c.response(c.send(map[string]any{"type": "get_state"}))
		return data[contract.AgentState](t, r)
	}
	first := stateOf().SessionID
	c.response(c.send(map[string]any{"type": "prompt", "message": "one"}))
	c.until(contract.EventAgentEnd)
	c.response(c.send(map[string]any{"type": "prompt", "message": "two"}))
	c.until(contract.EventAgentEnd)

	r, _ := c.response(c.send(map[string]any{"type": "new_session"}))
	second, _ := data[map[string]any](t, r)["sessionId"].(string)
	if second == first || stateOf().MessageCount != 0 {
		t.Error("new_session did not start empty")
	}
	r, _ = c.response(c.send(map[string]any{"type": "list_sessions"}))
	if list := data[map[string][]contract.SessionSummary](t, r)["sessions"]; len(list) != 2 {
		t.Errorf("list %d", len(list))
	}
	r, _ = c.response(c.send(map[string]any{"type": "switch_session", "sessionPath": first}))
	if d := data[map[string]any](t, r); d["messageCount"] != float64(4) || d["cancelled"] != false {
		t.Errorf("switch by id %+v", d)
	}
	// By file path, as pi does.
	path := session.Path(mustOpen(t, store, first))
	if path == "" || stateOf().SessionFile != path {
		t.Errorf("get_state sessionFile = %q, want %q", stateOf().SessionFile, path)
	}
	c.response(c.send(map[string]any{"type": "new_session"}))
	r, _ = c.response(c.send(map[string]any{"type": "switch_session", "sessionPath": path}))
	if d := data[map[string]any](t, r); d["messageCount"] != float64(4) || stateOf().SessionID != first {
		t.Errorf("switch by path %+v", d)
	}

	// Branch back to after the first answer.
	sess, _ := store.Open(context.Background(), first)
	var firstAnswer string
	for _, e := range sess.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok && me.Message.Role() == contract.RoleAssistant && firstAnswer == "" {
			firstAnswer = e.Base().ID
		}
	}
	r, _ = c.response(c.send(map[string]any{"type": "branch", "entryId": firstAnswer}))
	if d := data[map[string]string](t, r); d["leafId"] == "" || stateOf().MessageCount != 2 {
		t.Errorf("branch %+v, messages %d", d, stateOf().MessageCount)
	}
	// Fork at the second user message: the new session holds what came before it, and the
	// response returns the message's text, as in pi.
	var secondUser string
	users := 0
	for _, e := range sess.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok && me.Message.Role() == contract.RoleUser {
			if users++; users == 2 {
				secondUser = e.Base().ID
			}
		}
	}
	r, _ = c.response(c.send(map[string]any{"type": "fork", "entryId": secondUser}))
	fd := data[map[string]any](t, r)
	forked, _ := fd["sessionId"].(string)
	if fd["text"] != "two" || fd["cancelled"] != false || forked == first || stateOf().SessionID != forked || stateOf().MessageCount != 2 {
		t.Errorf("fork: %+v, state %+v", fd, stateOf())
	}
	if got := mustOpen(t, store, forked).Header().ParentSession; got != session.Path(sess) {
		t.Errorf("fork parentSession = %q, want %q", got, session.Path(sess))
	}
	// Forking at the first user message leaves an empty session that points at its parent.
	var firstUser string
	for _, e := range sess.Entries() {
		if me, ok := e.(*contract.MessageEntry); ok && me.Message.Role() == contract.RoleUser {
			firstUser = e.Base().ID
			break
		}
	}
	r, _ = c.response(c.send(map[string]any{"type": "fork", "entryId": firstUser}))
	if d := data[map[string]any](t, r); d["text"] != "one" || stateOf().MessageCount != 0 {
		t.Errorf("fork at the first message: %+v", d)
	}
	// new_session records its parent.
	r, _ = c.response(c.send(map[string]any{"type": "new_session", "parentSession": "/some/parent.jsonl"}))
	if d := data[map[string]any](t, r); d["cancelled"] != false {
		t.Errorf("new_session %+v", d)
	} else if got := mustOpen(t, store, d["sessionId"].(string)).Header().ParentSession; got != "/some/parent.jsonl" {
		t.Errorf("new_session parentSession = %q", got)
	}

	c.response(c.send(map[string]any{"type": "switch_session", "sessionPath": first})) // firstAnswer is an entry of this one
	for cmd, code := range map[string]string{
		`{"id":"a","type":"switch_session","sessionPath":"nope"}`:  contract.RPCErrNotFound,
		`{"id":"b","type":"switch_session"}`:                       contract.RPCErrInvalidParams,
		`{"id":"g","type":"fork","entryId":"` + firstAnswer + `"}`: contract.RPCErrInvalidParams, // not a user message
		`{"id":"c","type":"branch","entryId":"nope"}`:              contract.RPCErrNotFound,
		`{"id":"d","type":"branch"}`:                               contract.RPCErrInvalidParams,
		`{"id":"e","type":"fork","entryId":"nope"}`:                contract.RPCErrNotFound,
		`{"id":"f","type":"fork"}`:                                 contract.RPCErrInvalidParams,
	} {
		c.raw(cmd)
		var probe struct{ ID string }
		_ = json.Unmarshal([]byte(cmd), &probe)
		if r, _ := c.response(probe.ID); r.Success || r.Code != code {
			t.Errorf("%s: %+v", cmd, r.Error)
		}
	}
}

func mustOpen(t *testing.T, store contract.SessionStore, id string) contract.Session {
	t.Helper()
	sess, err := store.Open(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

var registerOnce sync.Once

func TestSetModel(t *testing.T) {
	registerOnce.Do(func() { // the registry is process-wide; -count>1 reruns the test
		contract.RegisterProvider("rpc-test", func(model string) (contract.Provider, error) {
			return larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: model, Provider: "rpc-test"}), nil
		})
	})
	c := startServer(t, Options{Provider: larptest.NewMockProvider()})
	c.next()
	r, _ := c.response(c.send(map[string]any{"type": "set_model", "provider": "rpc-test", "modelId": "big"}))
	if m := data[contract.ModelInfo](t, r); m.ID != "big" || m.Provider != "rpc-test" { // pi returns the model itself
		t.Errorf("%+v", m)
	}
	for _, cmd := range []struct {
		params map[string]any
		code   string
	}{
		{map[string]any{"provider": "nobody", "modelId": "x"}, contract.RPCErrUnsupported},
		{map[string]any{"provider": "rpc-test"}, contract.RPCErrInvalidParams},
		{map[string]any{"modelId": "big"}, contract.RPCErrInvalidParams},
	} {
		cmd.params["type"] = "set_model"
		if r, _ := c.response(c.send(cmd.params)); r.Success || r.Code != cmd.code || r.Error == "" {
			t.Errorf("%v: %+v", cmd.params, r)
		}
	}
}

func TestProtocolErrors(t *testing.T) {
	c := startServer(t, Options{Provider: larptest.NewMockProvider()})
	c.next()
	c.raw(`{not json`)
	if r := c.next().Response; r == nil || r.Success || r.Code != contract.RPCErrParse || r.ID != "" || r.Command != "parse" ||
		!strings.HasPrefix(r.Error, "Failed to parse command: ") {
		t.Errorf("parse error %+v", r)
	}
	c.raw("   ")
	c.raw(`{"id":"u","type":"teleport"}` + "\r")
	if r, _ := c.response("u"); r.Code != contract.RPCErrUnknownCommand || r.Error != "Unknown command: teleport" {
		t.Errorf("unknown %+v", r)
	}
	for _, cmd := range []map[string]any{
		{"type": "prompt"},
		{"type": "prompt", "message": ""},
		{"type": "prompt", "message": "x", "streamingBehavior": "later"},
		{"type": "steer", "message": " "},
		{"type": "prompt", "images": []any{map[string]any{"type": "image", "data": "AA=="}}},
	} {
		if r, _ := c.response(c.send(cmd)); r.Success || r.Code != contract.RPCErrInvalidParams {
			t.Errorf("%v: %+v", cmd, r)
		}
	}
	// A wrongly typed field is a parse error, not a crash.
	c.raw(`{"id":"w","type":"steer","message":5}`)
	if r := c.next().Response; r == nil || r.Code != contract.RPCErrParse {
		t.Errorf("wrong field type %+v", r)
	}
	// The server is still up.
	if r, _ := c.response(c.send(map[string]any{"type": "get_state"})); !r.Success {
		t.Error("server stopped after bad input")
	}
}

// The id is optional, as in pi: a command without one is answered without one.
func TestCommandWithoutID(t *testing.T) {
	c := startServer(t, Options{Provider: larptest.NewMockProvider()})
	c.next()
	c.raw(`{"type":"get_state"}`)
	r := c.next().Response
	if r == nil || !r.Success || r.ID != "" || r.Command != "get_state" {
		t.Fatalf("response %+v", r)
	}
	c.raw(`{"type":"get_state"}`)
	// The wire form has no id and says "success", never "ok".
	raw, _ := json.Marshal(c.next().Response)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if _, hasID := fields["id"]; hasID || fields["ok"] != nil || string(fields["success"]) != "true" {
		t.Errorf("wire form %s", raw)
	}
}

func TestCompactOverRPC(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build(), larptest.Turn().Text("three").Build())
	c := startServer(t, Options{Provider: p, Compaction: &compaction.Settings{KeepRecentTokens: 5}})
	c.next()
	for _, prompt := range []string{strings.Repeat("long ", 200), "short"} {
		c.response(c.send(map[string]any{"type": "prompt", "message": prompt}))
		c.until(contract.EventAgentEnd)
	}
	r, _ := c.response(c.send(map[string]any{"type": "compact"}))
	if d := data[map[string]string](t, r); !r.Success || d["runId"] == "" {
		t.Fatalf("compact %+v", r)
	}
	events := c.until(contract.EventAgentEnd)
	var end *contract.CompactionEnd
	for _, e := range events {
		if ce, ok := e.(*contract.CompactionEnd); ok {
			end = ce
		}
	}
	if end == nil || end.SummaryMessageID == "" || events[len(events)-1].(*contract.AgentEnd).Turns != 0 {
		t.Fatalf("events %v", events)
	}
	r, _ = c.response(c.send(map[string]any{"type": "get_messages"}))
	if msgs := data[map[string]contract.Messages](t, r)["messages"]; msgs[0].MessageID() != end.SummaryMessageID {
		t.Errorf("first message %s, want the summary %s", msgs[0].MessageID(), end.SummaryMessageID)
	}
	// Seq keeps increasing after the server replaces its agent.
	last := events[len(events)-1].Meta().Seq
	c.response(c.send(map[string]any{"type": "new_session"}))
	c.response(c.send(map[string]any{"type": "prompt", "message": "fresh"}))
	if ev := c.until(contract.EventAgentEnd); ev[0].Meta().Seq != last+1 {
		t.Errorf("first event of the new agent has seq %d, want %d", ev[0].Meta().Seq, last+1)
	}
	r, _ = c.response(c.send(map[string]any{"type": "get_messages"}))
	msgs := data[map[string]contract.Messages](t, r)["messages"]
	if len(msgs) != 2 {
		t.Errorf("new session has %d messages", len(msgs))
	}
}

// compact's customInstructions reach the summary request.
func TestCompactInstructionsOverRPC(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build(), larptest.Turn().Text("## Goal\nx").Build())
	c := startServer(t, Options{Provider: p, Compactor: &compaction.Summary{KeepRecentTokens: 5}, Compaction: &compaction.Settings{KeepRecentTokens: 5}})
	c.next()
	for _, prompt := range []string{strings.Repeat("long ", 200), "short"} {
		c.response(c.send(map[string]any{"type": "prompt", "message": prompt}))
		c.until(contract.EventAgentEnd)
	}
	r, _ := c.response(c.send(map[string]any{"type": "compact", "customInstructions": "keep the API names"}))
	if !r.Success {
		t.Fatalf("compact %+v", r)
	}
	c.until(contract.EventAgentEnd)
	reqs := p.Requests()
	if len(reqs) != 3 {
		t.Fatalf("%d provider requests, want 3 (two turns and the summary)", len(reqs))
	}
	if body := reqs[2].Messages[len(reqs[2].Messages)-1].(*contract.UserMessage).Content.Text(); !strings.Contains(body, "keep the API names") {
		t.Errorf("summary request lacks the instructions:\n%s", body)
	}
}

func TestSystemPromptOverRPC(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "AGENTS.md"), []byte("global rule"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(larptest.Turn().Text("a").Build(), larptest.Turn().Text("b").Build())
	c := startServer(t, Options{Provider: p, GlobalDir: home})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "message": "x"}))
	c.until(contract.EventAgentEnd)
	var sys []contract.Section
	if sm := contract.InitialSystemMessage(p.Requests()[0].Messages); sm != nil {
		sys = sm.Sections
	}
	if len(sys) != 4 || sys[0].Name != "base" || sys[1].Name != "tools" || sys[2].Text == "" || sys[3].Name != "env" ||
		!strings.Contains(sys[2].Text, "global rule") {
		t.Fatalf("system %+v", sys)
	}
	// A fixed prompt replaces the builder.
	c2 := startServer(t, Options{Provider: p, GlobalDir: home, System: []contract.Section{{Name: "x", Text: "fixed"}}})
	c2.next()
	c2.response(c2.send(map[string]any{"type": "prompt", "message": "y"}))
	c2.until(contract.EventAgentEnd)
	if sm := contract.InitialSystemMessage(p.Requests()[1].Messages); sm == nil || len(sm.Sections) != 1 || sm.Sections[0].Text != "fixed" {
		t.Errorf("fixed system %+v", sm)
	}
}

func TestShutdownAndStartupErrors(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Chunk(1).Delay(5 * time.Millisecond).Text(strings.Repeat("x", 500)).Build())
	c := startServer(t, Options{Provider: p})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "message": "long"}))
	r, _ := c.response(c.send(map[string]any{"type": "shutdown"}))
	if !r.Success {
		t.Errorf("shutdown %+v", r)
	}
	select {
	case err := <-c.done:
		if err != nil {
			t.Errorf("Serve: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Serve did not return after shutdown")
	}
	c.done <- nil // let the cleanup see a finished server

	if err := Serve(context.Background(), strings.NewReader(""), io.Discard, Options{}); err == nil {
		t.Error("no provider accepted")
	}
	if err := Serve(context.Background(), strings.NewReader(""), io.Discard, Options{Provider: p, CWD: "/definitely/not/here"}); err == nil {
		t.Error("missing cwd accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Serve(ctx, strings.NewReader(""), io.Discard, Options{Provider: p, CWD: t.TempDir()}); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled ctx: %v", err)
	}
}

// Options.Thinking is the level of a new session, clamped to what the model supports.
func TestThinkingOption(t *testing.T) {
	p := larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: "m", Provider: "mock", SupportsThinking: true})
	c := startServer(t, Options{Provider: p, Thinking: contract.ThinkingHigh})
	c.next() // ready
	resp, _ := c.response(c.send(map[string]any{"type": "get_state"}))
	if st := data[contract.AgentState](t, resp); st.ThinkingLevel != contract.ThinkingHigh {
		t.Errorf("thinking level %q, want high", st.ThinkingLevel)
	}
	q := larptest.NewMockProvider().WithInfo(contract.ModelInfo{ID: "m", Provider: "mock"})
	c = startServer(t, Options{Provider: q, Thinking: contract.ThinkingHigh})
	c.next()
	resp, _ = c.response(c.send(map[string]any{"type": "get_state"}))
	if st := data[contract.AgentState](t, resp); st.ThinkingLevel != contract.ThinkingOff {
		t.Errorf("a model without thinking: level %q, want off", st.ThinkingLevel)
	}
}

// Skills are listed by get_commands as "skill:<name>", and "/skill:<name> args" in a prompt or a
// queued message sends the skill's instructions (CORE-086).
func TestSkillCommands(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	skill := filepath.Join(dir, ".agents", "skills", "release", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\nname: release\ndescription: Cut a release.\n---\nBump the version.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := larptest.NewMockProvider(larptest.Turn().Text("done").Build(), larptest.Turn().Text("again").Build())
	c := startServer(t, Options{Provider: p, CWD: dir})
	c.next()
	resp, _ := c.response(c.send(map[string]any{"type": "get_commands"}))
	cmds := data[map[string][]contract.RPCSlashCommand](t, resp)["commands"]
	if len(cmds) != 1 || cmds[0].Name != "skill:release" || cmds[0].Source != "skill" || cmds[0].Description != "Cut a release." {
		t.Fatalf("commands %+v", cmds)
	}
	c.response(c.send(map[string]any{"type": "prompt", "message": "/skill:release v2"}))
	c.until(contract.EventAgentEnd)
	c.response(c.send(map[string]any{"type": "follow_up", "message": "/skill:release v3"}))
	c.until(contract.EventAgentEnd)
	reqs := p.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests", len(reqs))
	}
	for i, want := range []string{"v2", "v3"} {
		last := reqs[i].Messages[len(reqs[i].Messages)-1].(*contract.UserMessage).Content.Text()
		if !strings.Contains(last, "Bump the version.") || !strings.HasSuffix(last, want) || strings.Contains(last, "description:") {
			t.Errorf("request %d ends with %q", i+1, last)
		}
	}
	// The system prompt lists the skill.
	if !strings.Contains(reqs[0].SystemPrompt(), "<name>release</name>") {
		t.Error("the skill is not in the system prompt")
	}
}

func TestExpandSkillPassThrough(t *testing.T) {
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	env, err := execenv.NewLocal(dir)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	skill := filepath.Join(home, "skills", "gone", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(skill, []byte("---\ndescription: d\n---\nx"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(home, "skills", "broken", "SKILL.md") // no description: skipped with a warning
	if err := os.MkdirAll(filepath.Dir(broken), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(broken, []byte("---\nname: broken\n---\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	s := &server{ctx: context.Background(), env: env, opts: Options{GlobalDir: home}, log: slog.New(slog.NewTextHandler(&logs, nil))}
	img := contract.Blocks{&contract.ImageBlock{MimeType: "image/png", Data: "AA"}}
	for _, in := range []contract.Blocks{nil, img, {&contract.TextBlock{Text: "/skill:unknown"}}, {&contract.TextBlock{Text: "hi"}}} {
		out, err := s.expandSkill(in)
		if err != nil || len(out) != len(in) {
			t.Errorf("%v: %v %v", in, out, err)
		}
	}
	out, err := s.expandSkill(contract.Blocks{&contract.TextBlock{Text: "/skill:gone go"}, img[0]})
	if err != nil || len(out) != 2 || !strings.Contains(out[0].(*contract.TextBlock).Text, "x\n</skill>\n\ngo") {
		t.Errorf("expanded %v %v", out, err)
	}
	if !strings.Contains(logs.String(), "description is required") {
		t.Errorf("the broken skill was not reported: %s", logs.String())
	}
}

// TestMaxOutputTokensReachesRequests: Options.MaxOutputTokens is sent with every request.
func TestMaxOutputTokensReachesRequests(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("hi").Build())
	c := startServer(t, Options{Provider: p, MaxOutputTokens: 4096})
	c.response(c.send(map[string]any{"type": "prompt", "message": "go"}))
	c.until(contract.EventAgentEnd)
	if reqs := p.Requests(); len(reqs) != 1 || reqs[0].MaxOutputTokens != 4096 {
		t.Errorf("requests %+v", reqs)
	}
}
