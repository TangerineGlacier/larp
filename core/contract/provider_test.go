package contract

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func i64(v int64) *int64 { return &v }

func TestProviderEventsRoundTrip(t *testing.T) {
	events := []ProviderEvent{
		&StreamStart{Model: "mock-1-2026"},
		&StreamStart{},
		&StreamTextDelta{Index: 0, Delta: "Hel"},
		&StreamThinkingDelta{Index: 1, Delta: "hmm"},
		&StreamToolCallStart{Index: 2, ID: "tc_1", Name: "read"},
		&StreamToolCallArgsDelta{Index: 2, Delta: `{"pa`},
		&StreamBlockEnd{Index: 1, Signature: "sig", Redacted: true},
		&StreamUsage{Usage: UsagePatch{InputTokens: i64(10), Cost: &Cost{Total: 1}}},
		&StreamRetry{Attempt: 2, DelayMs: 1500, Error: ProviderError{Message: "slow down", Code: ErrRateLimit, Retryable: true, Status: 429}},
		&StreamDone{StopReason: StopToolUse},
		&StreamError{Error: ProviderError{Message: "boom", Code: ErrUnknown}},
	}
	for _, e := range events {
		data, err := MarshalProviderEvent(e)
		if err != nil {
			t.Fatalf("marshal %T: %v", e, err)
		}
		if !strings.HasPrefix(string(data), `{"type":"`+e.StreamEventType()+`"`) {
			t.Errorf("%T encoded as %s; want type first", e, data)
		}
		got, err := UnmarshalProviderEvent(data)
		if err != nil {
			t.Fatalf("unmarshal %s: %v", data, err)
		}
		if diff := cmp.Diff(e, got); diff != "" {
			t.Errorf("%T round trip (-want +got):\n%s", e, diff)
		}
	}
	if got, _ := MarshalProviderEvent(&StreamStart{}); string(got) != `{"type":"start"}` {
		t.Errorf("empty start = %s", got)
	}
}

func TestUnmarshalProviderEventErrors(t *testing.T) {
	for input, want := range map[string]string{
		`{"type":"telepathy"}`:              `unknown type "telepathy"`,
		`{"index":1}`:                       `missing "type"`,
		`{"type":"text_delta","index":"x"}`: `provider event "text_delta"`,
		`[]`:                                "provider event",
	} {
		_, err := UnmarshalProviderEvent([]byte(input))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("UnmarshalProviderEvent(%s) error = %v, want %q", input, err, want)
		}
	}
}

func TestMarshalTaggedRejectsNonObjects(t *testing.T) {
	if _, err := marshalTagged("type", "x", 42); err == nil {
		t.Error("marshalTagged accepted a number")
	}
	if _, err := marshalTagged("type", "x", make(chan int)); err == nil {
		t.Error("marshalTagged accepted a channel")
	}
}

func TestUsagePatchApply(t *testing.T) {
	base := Usage{InputTokens: 1, OutputTokens: 2, CacheReadTokens: 3, CacheWriteTokens: 4}
	got := UsagePatch{OutputTokens: i64(20), ReasoningTokens: i64(5), Cost: &Cost{Total: 0.5}}.Apply(base)
	want := Usage{InputTokens: 1, OutputTokens: 20, CacheReadTokens: 3, CacheWriteTokens: 4, ReasoningTokens: i64(5), Cost: &Cost{Total: 0.5}}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Apply (-want +got):\n%s", diff)
	}
	all := UsagePatch{InputTokens: i64(9), OutputTokens: i64(8), CacheReadTokens: i64(7), CacheWriteTokens: i64(6)}.Apply(Usage{})
	if all.InputTokens != 9 || all.OutputTokens != 8 || all.CacheReadTokens != 7 || all.CacheWriteTokens != 6 {
		t.Errorf("Apply all = %+v", all)
	}
	if (UsagePatch{}).Apply(base) != base {
		t.Error("empty patch changed usage")
	}
}

func TestPricingCost(t *testing.T) {
	p := ModelPricing{InputPerMTok: 3, OutputPerMTok: 15, CacheReadPerMTok: 0.3, CacheWritePerMTok: 3.75}
	c := p.Cost(Usage{InputTokens: 1_000_000, OutputTokens: 2_000, CacheReadTokens: 500_000, CacheWriteTokens: 0})
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-12 }
	if !near(c.Input, 3) || !near(c.Output, 0.03) || !near(c.CacheRead, 0.15) || c.CacheWrite != 0 || !near(c.Total, 3.18) {
		t.Errorf("cost = %+v", c)
	}
}

func TestProviderErrorMessage(t *testing.T) {
	var err error = &ProviderError{Message: "too many", Code: ErrRateLimit, Retryable: true, Status: 429}
	if err.Error() != "too many (rate_limit, HTTP 429)" {
		t.Errorf("Error() = %q", err)
	}
	var pe *ProviderError
	if !errors.As(err, &pe) || !pe.Retryable {
		t.Error("errors.As failed")
	}
	if got := (&ProviderError{Message: "x", Code: ErrNetwork}).Error(); got != "x (network)" {
		t.Errorf("Error() = %q", got)
	}
}

func TestRequestCloneIsDeep(t *testing.T) {
	orig := &Request{
		System: []SystemPart{{ID: "base", Text: "be nice"}},
		Messages: Messages{
			&UserMessage{ID: "u1", Timestamp: 1, Content: Blocks{&TextBlock{Text: "hi"}}},
			&AssistantMessage{
				ID: "a1", Timestamp: 2, Provider: "p", Model: "m", StopReason: StopToolUse,
				Content: Blocks{&ToolCallBlock{ID: "c1", Name: "ls", Args: json.RawMessage(`{"path":"."}`)}},
			},
		},
		Tools:    []ToolSpec{{Name: "ls", Description: "list", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		Thinking: ThinkingLow, MaxOutputTokens: 100, Metadata: json.RawMessage(`{"run":"r1"}`),
	}
	c, err := orig.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(orig, c); diff != "" {
		t.Fatalf("clone differs (-orig +clone):\n%s", diff)
	}
	c.System[0].Text = "changed"
	c.System[0].Cache = &CacheHint{Breakpoint: true}
	c.Messages[0].(*UserMessage).Content[0].(*TextBlock).Text = "changed"
	c.Messages[1].(*AssistantMessage).Content[0].(*ToolCallBlock).Args[2] = 'X'
	c.Tools[0].InputSchema[2] = 'X'
	c.Messages = append(c.Messages, &UserMessage{ID: "u2"})
	if orig.System[0].Text != "be nice" || orig.System[0].Cache != nil ||
		orig.Messages[0].(*UserMessage).Content[0].(*TextBlock).Text != "hi" ||
		string(orig.Messages[1].(*AssistantMessage).Content[0].(*ToolCallBlock).Args) != `{"path":"."}` ||
		string(orig.Tools[0].InputSchema) != `{"type":"object"}` || len(orig.Messages) != 2 {
		t.Error("mutating the clone changed the original")
	}
}

func TestRequestCloneError(t *testing.T) {
	bad := &Request{Metadata: json.RawMessage(`{not json`)}
	if _, err := bad.Clone(); err == nil {
		t.Error("Clone accepted invalid metadata JSON")
	}
}

type stubProvider struct{ model string }

func (s stubProvider) Info() ModelInfo { return ModelInfo{ID: s.model, Provider: "stub"} }
func (stubProvider) Stream(context.Context, *Request) <-chan ProviderEvent {
	ch := make(chan ProviderEvent, 1)
	ch <- &StreamDone{StopReason: StopEndTurn}
	close(ch)
	return ch
}

func TestProviderRegistry(t *testing.T) {
	t.Cleanup(func() { unregisterProvider("stub-test"); unregisterProvider("a-stub-test") })
	RegisterProvider("stub-test", func(model string) (Provider, error) { return stubProvider{model}, nil })
	RegisterProvider("a-stub-test", func(string) (Provider, error) { return nil, errors.New("no key") })

	p, err := OpenProvider("stub-test", "m-1")
	if err != nil || p.Info().ID != "m-1" {
		t.Fatalf("OpenProvider = %v, %v", p, err)
	}
	if _, err := OpenProvider("a-stub-test", "m"); err == nil || err.Error() != "no key" {
		t.Errorf("factory error not returned: %v", err)
	}
	if _, err := OpenProvider("missing", "m"); err == nil || !strings.Contains(err.Error(), `unknown provider "missing"`) {
		t.Errorf("unknown provider error = %v", err)
	}
	names := Providers()
	if !slices.IsSorted(names) || !slices.Contains(names, "stub-test") || !slices.Contains(names, "a-stub-test") {
		t.Errorf("Providers() = %v", names)
	}
	var last ProviderEvent
	for e := range p.Stream(context.Background(), &Request{}) {
		last = e
	}
	if done, ok := last.(*StreamDone); !ok || done.StopReason != StopEndTurn {
		t.Errorf("stub stream ended with %#v", last)
	}
}

func TestRegisterProviderPanics(t *testing.T) {
	t.Cleanup(func() { unregisterProvider("dup-test") })
	ok := func(string) (Provider, error) { return nil, nil }
	RegisterProvider("dup-test", ok)
	for name, fn := range map[string]func(){
		"duplicate":  func() { RegisterProvider("dup-test", ok) },
		"empty name": func() { RegisterProvider("", ok) },
		"nil":        func() { RegisterProvider("nil-test", nil) },
	} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: RegisterProvider did not panic", name)
				}
			}()
			fn()
		}()
	}
}
