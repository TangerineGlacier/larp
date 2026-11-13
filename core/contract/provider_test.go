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
	want := Usage{InputTokens: 1, OutputTokens: 20, CacheReadTokens: 3, CacheWriteTokens: 4, ReasoningTokens: i64(5), TotalTokens: 28, Cost: &Cost{Total: 0.5}}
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
		Messages: Messages{
			&SystemMessage{
				Timestamp: 1, Content: Blocks{},
				Sections:   []Section{{Name: "base", Text: "be nice"}},
				ToolsAdded: []ToolSpec{{Name: "ls", Description: "list", InputSchema: json.RawMessage(`{"type":"object"}`)}},
			},
			&UserMessage{ID: "u1", Timestamp: 1, Content: Blocks{&TextBlock{Text: "hi"}}},
			&AssistantMessage{
				ID: "a1", Timestamp: 2, Provider: "p", Model: "m", StopReason: StopToolUse,
				Content: Blocks{&ToolCallBlock{ID: "c1", Name: "ls", Args: json.RawMessage(`{"path":"."}`)}},
			},
		},
		Thinking: ThinkingLow, MaxOutputTokens: 100, Metadata: json.RawMessage(`{"run":"r1"}`),
	}
	c, err := orig.Clone()
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(orig, c); diff != "" {
		t.Fatalf("clone differs (-orig +clone):\n%s", diff)
	}
	csm := c.Messages[0].(*SystemMessage)
	csm.Sections[0].Text = "changed"
	csm.Sections[0].Cache = &CacheHint{Breakpoint: true}
	csm.ToolsAdded[0].InputSchema[2] = 'X'
	c.Messages[1].(*UserMessage).Content[0].(*TextBlock).Text = "changed"
	c.Messages[2].(*AssistantMessage).Content[0].(*ToolCallBlock).Args[2] = 'X'
	c.Messages = append(c.Messages, &UserMessage{ID: "u2"})
	osm := orig.Messages[0].(*SystemMessage)
	if osm.Sections[0].Text != "be nice" || osm.Sections[0].Cache != nil ||
		string(osm.ToolsAdded[0].InputSchema) != `{"type":"object"}` ||
		orig.Messages[1].(*UserMessage).Content[0].(*TextBlock).Text != "hi" ||
		string(orig.Messages[2].(*AssistantMessage).Content[0].(*ToolCallBlock).Args) != `{"path":"."}` ||
		len(orig.Messages) != 3 {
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

func TestModelInfoJSONIsPisModel(t *testing.T) {
	m := ModelInfo{
		ID: "claude-sonnet-5-5", Provider: "anthropic", DisplayName: "Claude Sonnet", API: "anthropic-messages",
		ContextWindow: 200_000, MaxOutputTokens: 64_000, SupportsImages: true, SupportsThinking: true,
		Pricing: &ModelPricing{InputPerMTok: 3, OutputPerMTok: 15, CacheReadPerMTok: 0.3, CacheWritePerMTok: 3.75},
	}
	got, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"id":"claude-sonnet-5-5","name":"Claude Sonnet","api":"anthropic-messages","provider":"anthropic",` +
		`"input":["text","image"],"cost":{"input":3,"output":15,"cacheRead":0.3,"cacheWrite":3.75},` +
		`"reasoning":true,"contextWindow":200000,"maxTokens":64000}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	var back ModelInfo
	if err := json.Unmarshal(got, &back); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(m, back); diff != "" {
		t.Errorf("round trip (-want +got):\n%s", diff)
	}
	// No pricing: written as zeros (pi requires cost), read back as nil. No images: input is text only.
	text := ModelInfo{ID: "m", Provider: "p"}
	enc, _ := json.Marshal(text)
	if !strings.Contains(string(enc), `"input":["text"]`) || !strings.Contains(string(enc), `"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0}`) {
		t.Errorf("zero model encodes as %s", enc)
	}
	var zero ModelInfo
	if err := json.Unmarshal(enc, &zero); err != nil || zero.Pricing != nil || zero.SupportsImages {
		t.Errorf("zero model decodes as %+v (%v)", zero, err)
	}
	// A model as pi writes it, with fields this contract does not model.
	piModel := `{"id":"gpt-x","name":"GPT X","api":"openai-responses","provider":"openai","baseUrl":"https://api.openai.com/v1",` +
		`"input":["text","image"],"cost":{"input":1,"output":2,"cacheRead":0,"cacheWrite":0},"reasoning":false,` +
		`"contextWindow":128000,"maxTokens":16000,"headers":{"x":"y"}}`
	var fromPi ModelInfo
	if err := json.Unmarshal([]byte(piModel), &fromPi); err != nil {
		t.Fatal(err)
	}
	if fromPi.API != "openai-responses" || fromPi.MaxOutputTokens != 16000 || !fromPi.SupportsImages || fromPi.Pricing == nil || fromPi.Pricing.OutputPerMTok != 2 {
		t.Errorf("pi model decoded as %+v", fromPi)
	}
	if err := json.Unmarshal([]byte(`[]`), &fromPi); err == nil {
		t.Error("accepted an array as a model")
	}
}

func TestThinkingLevelSupportAndClamp(t *testing.T) {
	plain := ModelInfo{ID: "p"}
	think := ModelInfo{ID: "t", SupportsThinking: true}
	if got := SupportedThinkingLevels(plain); !slices.Equal(got, []ThinkingLevel{ThinkingOff}) {
		t.Errorf("plain model: %v", got)
	}
	got := SupportedThinkingLevels(think)
	if !slices.Equal(got, []ThinkingLevel{ThinkingOff, ThinkingMinimal, ThinkingLow, ThinkingMedium, ThinkingHigh}) {
		t.Errorf("reasoning model: %v", got)
	}
	got[0] = "mutated" // the caller's copy is its own
	if SupportedThinkingLevels(think)[0] != ThinkingOff {
		t.Error("the supported levels were shared")
	}
	for _, tt := range []struct {
		m    ModelInfo
		in   ThinkingLevel
		want ThinkingLevel
	}{
		{think, ThinkingMedium, ThinkingMedium},
		{think, ThinkingXHigh, ThinkingHigh}, // nothing higher is supported: the nearest lower one
		{think, ThinkingMax, ThinkingHigh},
		{plain, ThinkingHigh, ThinkingOff},
		{plain, ThinkingOff, ThinkingOff},
		{think, "bogus", ThinkingOff},
	} {
		if got := ClampThinkingLevel(tt.m, tt.in); got != tt.want {
			t.Errorf("clamp(%s, %s) = %s, want %s", tt.m.ID, tt.in, got, tt.want)
		}
	}
	if !ValidThinkingLevel(ThinkingMax) || ValidThinkingLevel("") || ValidThinkingLevel("turbo") {
		t.Error("ValidThinkingLevel")
	}
}
