package rpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sreevatsansridhar/larp/core/compaction"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/session"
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
	if !r.OK {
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
	if ready.Ready == nil || ready.Ready.ContractVersion != contract.ContractVersion || len(ready.Ready.Capabilities) != 14 {
		t.Fatalf("first line %+v", ready)
	}
	id := c.send(map[string]any{"type": "prompt", "content": "hi"})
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
	c.response(c.send(map[string]any{"type": "prompt", "content": "go"}))
	<-pause.Reached()
	r, _ := c.response(c.send(map[string]any{"type": "prompt", "content": "again"}))
	if r.OK || r.Error.Code != contract.RPCErrBusy {
		t.Errorf("busy prompt %+v", r)
	}
	for _, typ := range []string{"new_session", "resume_session", "branch", "fork", "set_model", "compact"} {
		cmd := map[string]any{"type": typ, "sessionId": "x", "entryId": "x", "model": "a/b"}
		if r, _ := c.response(c.send(cmd)); r.OK || r.Error.Code != contract.RPCErrBusy {
			t.Errorf("%s while running: %+v", typ, r.Error)
		}
	}
	r, _ = c.response(c.send(map[string]any{"type": "steer", "content": "use tabs"}))
	if d := data[map[string]string](t, r); d["disposition"] != "queued" {
		t.Errorf("steer %+v", d)
	}
	pause.Resume()
	events := c.until(contract.EventAgentEnd)
	if events[len(events)-1].(*contract.AgentEnd).Turns != 2 {
		t.Error("steer was not injected as a second turn")
	}

	pause2 := p.PauseAt(contract.StreamTypeTextDelta, 15)
	c.response(c.send(map[string]any{"type": "prompt", "content": "third"}))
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
	r, _ = c2.response(c2.send(map[string]any{"type": "follow_up", "content": "hello"}))
	if d := data[map[string]string](t, r); d["disposition"] != "started" || d["runId"] == "" {
		t.Errorf("idle follow_up %+v", d)
	}
	c2.until(contract.EventAgentEnd)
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
	c.response(c.send(map[string]any{"type": "prompt", "content": "one"}))
	c.until(contract.EventAgentEnd)
	c.response(c.send(map[string]any{"type": "prompt", "content": "two"}))
	c.until(contract.EventAgentEnd)

	r, _ := c.response(c.send(map[string]any{"type": "new_session"}))
	second := data[map[string]string](t, r)["sessionId"]
	if second == first || stateOf().MessageCount != 0 {
		t.Error("new_session did not start empty")
	}
	r, _ = c.response(c.send(map[string]any{"type": "list_sessions"}))
	if list := data[map[string][]contract.SessionSummary](t, r)["sessions"]; len(list) != 2 {
		t.Errorf("list %d", len(list))
	}
	r, _ = c.response(c.send(map[string]any{"type": "resume_session", "sessionId": first}))
	if d := data[map[string]any](t, r); d["messageCount"] != float64(4) {
		t.Errorf("resume %+v", d)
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
	r, _ = c.response(c.send(map[string]any{"type": "fork", "entryId": firstAnswer}))
	forked := data[map[string]string](t, r)["sessionId"]
	if forked == first || stateOf().SessionID != forked || stateOf().MessageCount != 2 {
		t.Errorf("fork: %s", forked)
	}

	for cmd, code := range map[string]string{
		`{"id":"a","type":"resume_session","sessionId":"nope"}`: contract.RPCErrNotFound,
		`{"id":"b","type":"resume_session"}`:                    contract.RPCErrInvalidParams,
		`{"id":"c","type":"branch","entryId":"nope"}`:           contract.RPCErrNotFound,
		`{"id":"d","type":"branch"}`:                            contract.RPCErrInvalidParams,
		`{"id":"e","type":"fork","entryId":"nope"}`:             contract.RPCErrNotFound,
		`{"id":"f","type":"fork"}`:                              contract.RPCErrInvalidParams,
	} {
		c.raw(cmd)
		var probe struct{ ID string }
		_ = json.Unmarshal([]byte(cmd), &probe)
		if r, _ := c.response(probe.ID); r.OK || r.Error.Code != code {
			t.Errorf("%s: %+v", cmd, r.Error)
		}
	}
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
	r, _ := c.response(c.send(map[string]any{"type": "set_model", "model": "rpc-test/big"}))
	if d := data[map[string]contract.ModelInfo](t, r); d["model"].ID != "big" {
		t.Errorf("%+v", d)
	}
	for model, code := range map[string]string{"nobody/x": contract.RPCErrUnsupported, "noslash": contract.RPCErrInvalidParams, "a/": contract.RPCErrInvalidParams} {
		if r, _ := c.response(c.send(map[string]any{"type": "set_model", "model": model})); r.OK || r.Error.Code != code {
			t.Errorf("%s: %+v", model, r.Error)
		}
	}
}

func TestProtocolErrors(t *testing.T) {
	c := startServer(t, Options{Provider: larptest.NewMockProvider()})
	c.next()
	c.raw(`{not json`)
	if r := c.next().Response; r == nil || r.OK || r.Error.Code != contract.RPCErrParse || r.ID != "" {
		t.Errorf("parse error %+v", r)
	}
	c.raw(`{"type":"prompt","content":"x"}`)
	if r := c.next().Response; r == nil || r.Error.Code != contract.RPCErrInvalidParams {
		t.Errorf("missing id %+v", r)
	}
	c.raw("   ")
	c.raw(`{"id":"u","type":"teleport"}` + "\r")
	if r, _ := c.response("u"); r.Error.Code != contract.RPCErrUnknownCommand {
		t.Errorf("unknown %+v", r.Error)
	}
	for _, cmd := range []map[string]any{
		{"type": "prompt"}, {"type": "prompt", "content": ""}, {"type": "steer", "content": 5},
	} {
		if r, _ := c.response(c.send(cmd)); r.OK || r.Error.Code != contract.RPCErrInvalidParams {
			t.Errorf("%v: %+v", cmd, r.Error)
		}
	}
	// The server is still up.
	if r, _ := c.response(c.send(map[string]any{"type": "get_state"})); !r.OK {
		t.Error("server stopped after bad input")
	}
}

func TestCompactOverRPC(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Text("one").Build(), larptest.Turn().Text("two").Build(), larptest.Turn().Text("three").Build())
	c := startServer(t, Options{Provider: p, Compaction: &compaction.Settings{KeepRecentTokens: 5}})
	c.next()
	for _, prompt := range []string{strings.Repeat("long ", 200), "short"} {
		c.response(c.send(map[string]any{"type": "prompt", "content": prompt}))
		c.until(contract.EventAgentEnd)
	}
	r, _ := c.response(c.send(map[string]any{"type": "compact"}))
	if d := data[map[string]string](t, r); !r.OK || d["runId"] == "" {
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
	c.response(c.send(map[string]any{"type": "prompt", "content": "fresh"}))
	if ev := c.until(contract.EventAgentEnd); ev[0].Meta().Seq != last+1 {
		t.Errorf("first event of the new agent has seq %d, want %d", ev[0].Meta().Seq, last+1)
	}
	r, _ = c.response(c.send(map[string]any{"type": "get_messages"}))
	msgs := data[map[string]contract.Messages](t, r)["messages"]
	if len(msgs) != 2 {
		t.Errorf("new session has %d messages", len(msgs))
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
	c.response(c.send(map[string]any{"type": "prompt", "content": "x"}))
	c.until(contract.EventAgentEnd)
	sys := p.Requests()[0].System
	if len(sys) != 4 || sys[0].ID != "base" || sys[1].ID != "tools" || sys[2].Text == "" || sys[3].ID != "env" ||
		!strings.Contains(sys[2].Text, "global rule") {
		t.Fatalf("system %+v", sys)
	}
	// A fixed prompt replaces the builder.
	c2 := startServer(t, Options{Provider: p, GlobalDir: home, System: []contract.SystemPart{{ID: "x", Text: "fixed"}}})
	c2.next()
	c2.response(c2.send(map[string]any{"type": "prompt", "content": "y"}))
	c2.until(contract.EventAgentEnd)
	if sys := p.Requests()[1].System; len(sys) != 1 || sys[0].Text != "fixed" {
		t.Errorf("fixed system %+v", sys)
	}
}

func TestShutdownAndStartupErrors(t *testing.T) {
	p := larptest.NewMockProvider(larptest.Turn().Chunk(1).Delay(5 * time.Millisecond).Text(strings.Repeat("x", 500)).Build())
	c := startServer(t, Options{Provider: p})
	c.next()
	c.response(c.send(map[string]any{"type": "prompt", "content": "long"}))
	r, _ := c.response(c.send(map[string]any{"type": "shutdown"}))
	if !r.OK {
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
