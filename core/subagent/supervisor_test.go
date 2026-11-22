package subagent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/TangerineGlacier/larp/core/approval"
	"github.com/TangerineGlacier/larp/core/contract"
)

type fakeProvider struct {
	stream func(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent
}

func (fakeProvider) Info() contract.ModelInfo {
	return contract.ModelInfo{ID: "fake", Provider: "fake"}
}

func (f fakeProvider) Stream(ctx context.Context, req *contract.Request) <-chan contract.ProviderEvent {
	return f.stream(ctx, req)
}

func replying(text string) fakeProvider {
	return fakeProvider{stream: func(context.Context, *contract.Request) <-chan contract.ProviderEvent {
		ch := make(chan contract.ProviderEvent, 3)
		ch <- &contract.StreamStart{}
		ch <- &contract.StreamTextDelta{Index: 0, Delta: text}
		ch <- &contract.StreamDone{}
		close(ch)
		return ch
	}}
}

func request(tool string, risk approval.Risk) approval.Request {
	return approval.Request{
		Call:       contract.ToolCallInfo{ToolName: tool, Args: json.RawMessage(`{}`)},
		Assessment: approval.Assessment{Risk: risk, Summary: tool + " x", Preview: "the preview"},
	}
}

func TestParseVerdict(t *testing.T) {
	cases := []struct {
		in       string
		decision approval.Decision
		note     string
		err      error
	}{
		{"ALLOW", approval.Allow, "", nil},
		{"  allow.\nbecause", approval.Allow, "", nil},
		{"DENY: touches CI config", approval.Deny, "touches CI config", nil},
		{"deny - unrelated", approval.Deny, "unrelated", nil},
		{"DENY", approval.Deny, "no reason given", nil},
		{"I think it is fine", 0, "", ErrUnclear},
		{"", 0, "", ErrUnclear},
	}
	for _, c := range cases {
		ans, err := parseVerdict(c.in)
		if !errors.Is(err, c.err) {
			t.Errorf("%q: err = %v, want %v", c.in, err, c.err)
			continue
		}
		if err == nil && (ans.Decision != c.decision || !strings.Contains(ans.Note, c.note)) {
			t.Errorf("%q: got %+v", c.in, ans)
		}
	}
}

func TestModelSupervisor(t *testing.T) {
	q := Question{Description: "fix bug", Task: "repair the parser", Request: request("write", approval.RiskChange)}
	ans, err := ModelSupervisor(replying("ALLOW"))(context.Background(), q)
	if err != nil || ans.Decision != approval.Allow {
		t.Fatalf("allow: %+v, %v", ans, err)
	}
	ans, err = ModelSupervisor(replying("DENY: not needed"))(context.Background(), q)
	if err != nil || ans.Decision != approval.Deny {
		t.Fatalf("deny: %+v, %v", ans, err)
	}
	if _, err = ModelSupervisor(replying("maybe"))(context.Background(), q); !errors.Is(err, ErrUnclear) {
		t.Fatalf("unclear: %v", err)
	}
}

func TestModelSupervisorPromptHasTaskAndCall(t *testing.T) {
	var seen string
	p := fakeProvider{stream: func(_ context.Context, req *contract.Request) <-chan contract.ProviderEvent {
		for _, m := range req.Messages {
			if u, ok := m.(*contract.UserMessage); ok {
				for _, b := range u.Content {
					if tb, ok := b.(*contract.TextBlock); ok {
						seen += tb.Text
					}
				}
			}
		}
		return replying("ALLOW").stream(context.Background(), req)
	}}
	q := Question{Description: "fix bug", Task: "repair the parser", Request: request("write", approval.RiskChange)}
	if _, err := ModelSupervisor(p)(context.Background(), q); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"repair the parser", "the preview", "fix bug"} {
		if !strings.Contains(seen, want) {
			t.Errorf("prompt is missing %q:\n%s", want, seen)
		}
	}
}

func TestModelSupervisorFailures(t *testing.T) {
	q := Question{Request: request("write", approval.RiskChange)}

	providerFails := fakeProvider{stream: func(context.Context, *contract.Request) <-chan contract.ProviderEvent {
		ch := make(chan contract.ProviderEvent, 1)
		ch <- &contract.StreamError{Error: contract.ProviderError{Message: "boom", Code: contract.ErrUnknown}}
		close(ch)
		return ch
	}}
	if _, err := ModelSupervisor(providerFails)(context.Background(), q); err == nil {
		t.Fatal("a provider error should be an error")
	}

	closed := fakeProvider{stream: func(context.Context, *contract.Request) <-chan contract.ProviderEvent {
		ch := make(chan contract.ProviderEvent)
		close(ch)
		return ch
	}}
	if _, err := ModelSupervisor(closed)(context.Background(), q); err == nil {
		t.Fatal("a stream without a result should be an error")
	}

	blocked := fakeProvider{stream: func(ctx context.Context, _ *contract.Request) <-chan contract.ProviderEvent {
		ch := make(chan contract.ProviderEvent)
		go func() { <-ctx.Done(); close(ch) }()
		return ch
	}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ModelSupervisor(blocked)(ctx, q); err == nil {
		t.Fatal("a cancelled context should be an error")
	}
}

// harness builds an Extension whose parent gate asks the "user" function.
type harness struct {
	ext        *Extension
	parent     *approval.Gate
	userCalls  int
	superCalls int
	userAnswer approval.Answer
	superErr   error
	superReply approval.Answer
}

func newHarness(mode approval.Mode, superviseBash bool) *harness {
	h := &harness{userAnswer: approval.Answer{Decision: approval.Allow}, superReply: approval.Answer{Decision: approval.Allow}}
	h.parent = approval.New(approval.Options{Mode: mode, Ask: func(context.Context, approval.Request) (approval.Answer, error) {
		h.userCalls++
		return h.userAnswer, nil
	}})
	h.ext = New(Options{
		Gate: h.parent, Supervise: true, SuperviseBash: superviseBash,
		Supervisor: func(context.Context, Question) (approval.Answer, error) {
			h.superCalls++
			return h.superReply, h.superErr
		},
	})
	return h
}

func (h *harness) ask(t *testing.T, req approval.Request) approval.Answer {
	t.Helper()
	ask := h.ext.asker(h.parent, h.parent.Asker(), h.ext.opts.Supervisor, params{Description: "d", Prompt: "p"})
	ans, err := ask(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	return ans
}

func TestRoutingBySupervisorOrUser(t *testing.T) {
	cases := []struct {
		name          string
		tool          string
		risk          approval.Risk
		superviseBash bool
		wantSuper     int
		wantUser      int
	}{
		{"write goes to the supervisor", "write", approval.RiskChange, false, 1, 0},
		{"edit goes to the supervisor", "edit", approval.RiskChange, false, 1, 0},
		{"bash goes to the user", "bash", approval.RiskChange, false, 0, 1},
		{"bash goes to the supervisor when enabled", "bash", approval.RiskChange, true, 1, 0},
		{"large edit goes to the user", "edit", approval.RiskLarge, false, 0, 1},
		{"destructive write goes to the user", "write", approval.RiskDestructive, false, 0, 1},
		{"unknown tool goes to the user", "mystery", approval.RiskChange, false, 0, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(approval.ModeAsk, c.superviseBash)
			h.ask(t, request(c.tool, c.risk))
			if h.superCalls != c.wantSuper || h.userCalls != c.wantUser {
				t.Fatalf("supervisor=%d user=%d, want %d and %d", h.superCalls, h.userCalls, c.wantSuper, c.wantUser)
			}
		})
	}
}

func TestSupervisorDenyIsFinal(t *testing.T) {
	h := newHarness(approval.ModeAsk, false)
	h.superReply = approval.Answer{Decision: approval.Deny, Note: "no"}
	if ans := h.ask(t, request("write", approval.RiskChange)); ans.Decision != approval.Deny || h.userCalls != 0 {
		t.Fatalf("ans=%+v userCalls=%d", ans, h.userCalls)
	}
}

func TestSupervisorErrorFallsBackToUser(t *testing.T) {
	h := newHarness(approval.ModeAsk, false)
	h.superErr = ErrUnclear
	h.userAnswer = approval.Answer{Decision: approval.Deny}
	if ans := h.ask(t, request("write", approval.RiskChange)); ans.Decision != approval.Deny || h.userCalls != 1 {
		t.Fatalf("ans=%+v userCalls=%d", ans, h.userCalls)
	}
}

func TestParentModeAndAllowedToolsApply(t *testing.T) {
	h := newHarness(approval.ModeOff, false)
	h.ask(t, request("write", approval.RiskDestructive))
	if h.superCalls+h.userCalls != 0 {
		t.Fatal("mode off should ask nobody")
	}

	h = newHarness(approval.ModeRisky, false)
	h.ask(t, request("write", approval.RiskChange))
	if h.superCalls+h.userCalls != 0 {
		t.Fatal("risky mode should not ask about an ordinary change")
	}
	h.ask(t, request("write", approval.RiskDestructive))
	if h.userCalls != 1 {
		t.Fatal("risky mode should ask the user about a destructive change")
	}

	h = newHarness(approval.ModeAsk, false)
	h.parent.Allow("write")
	h.ask(t, request("write", approval.RiskChange))
	if h.superCalls+h.userCalls != 0 {
		t.Fatal("an allowed tool should not be asked about")
	}
}

func TestAllowToolFromChildReachesParent(t *testing.T) {
	h := newHarness(approval.ModeAsk, false)
	h.userAnswer = approval.Answer{Decision: approval.AllowTool}
	h.ask(t, request("bash", approval.RiskChange))
	if !h.parent.Allowed("bash") {
		t.Fatal("the parent should now allow bash")
	}
}

func TestChildExtensions(t *testing.T) {
	prov := replying("ALLOW")
	p := params{Description: "d", Prompt: "p"}
	user := func(context.Context, approval.Request) (approval.Answer, error) { return approval.Answer{}, nil }

	if got := New(Options{}).childExtensions(prov, p); len(got) != 0 {
		t.Fatalf("no gate: got %d extensions", len(got))
	}

	parent := approval.New(approval.Options{Mode: approval.ModeAsk, Ask: user})
	got := New(Options{Gate: parent}).childExtensions(prov, p)
	if len(got) != 1 || got[0] != contract.Extension(parent) {
		t.Fatal("without Supervise the child should share the parent gate")
	}

	silent := approval.New(approval.Options{})
	got = New(Options{Gate: silent, Supervise: true}).childExtensions(prov, p)
	if len(got) != 1 || got[0] != contract.Extension(silent) {
		t.Fatal("a gate that cannot ask should be shared")
	}

	got = New(Options{Gate: parent, Supervise: true}).childExtensions(prov, p)
	if len(got) != 1 || got[0] == contract.Extension(parent) {
		t.Fatal("with Supervise the child should get its own gate")
	}
}

func TestSupervisedGateBlocksADeniedCall(t *testing.T) {
	user := func(context.Context, approval.Request) (approval.Answer, error) {
		t.Error("the user should not be asked")
		return approval.Answer{}, nil
	}
	parent := approval.New(approval.Options{Mode: approval.ModeAsk, Ask: user})
	ext := New(Options{
		Gate: parent, Supervise: true,
		Supervisor: func(context.Context, Question) (approval.Answer, error) {
			return approval.Answer{Decision: approval.Deny, Note: "out of scope"}, nil
		},
	})
	child := ext.childExtensions(replying("ALLOW"), params{Description: "d", Prompt: "p"})[0].(*approval.Gate)
	d, err := child.Check(context.Background(), contract.ToolCallInfo{
		ToolName: "write", Args: json.RawMessage(`{"path":"a.txt","content":"x"}`),
	})
	if err != nil || !d.Block || !strings.Contains(d.Reason, "out of scope") {
		t.Fatalf("decision=%+v err=%v", d, err)
	}
}

func TestClip(t *testing.T) {
	if clip("abc", 10) != "abc" {
		t.Fatal("short text should be unchanged")
	}
	if got := clip(strings.Repeat("é", 10), 5); !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "éé") {
		t.Fatalf("got %q", got)
	}
}