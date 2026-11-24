package compaction_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/compaction"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/larptest"
)

func user(s string) contract.Message {
	return &contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: s}}}
}

// history is six ~1000-token user messages, with a 600-token keep: five are compacted.
func history() contract.Messages {
	var msgs contract.Messages
	for i := range 6 {
		msgs = append(msgs, user(strings.Repeat(string(rune('a'+i)), 4000)))
	}
	return msgs
}

func input(p contract.Provider) contract.CompactionInput {
	return contract.CompactionInput{Messages: history(), Provider: p, Model: larptest.DefaultModel, TargetTokens: 100_000, Reason: contract.CompactThreshold}
}

func summaryText(r *contract.CompactionResult) string { return r.Summaries[0].Summary }

// cutOf is the number of leading messages a prefix plan summarizes.
func cutOf(r *contract.CompactionResult) int {
	n := 0
	for _, d := range r.Plan {
		if d != contract.Summarize {
			break
		}
		n++
	}
	return n
}

func TestSummarySuccess(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("## Goal\nship it").Usage(900, 40).Build())
	now := time.UnixMilli(1_800_000_000_000)
	s := &compaction.Summary{KeepRecentTokens: 600, Clock: func() time.Time { return now }}
	if s.Name() != "summary" {
		t.Fatal(s.Name())
	}
	res, err := s.Compact(context.Background(), input(m))
	if err != nil || res == nil {
		t.Fatalf("%v %v", res, err)
	}
	if cutOf(res) != 5 || res.Warning != "" || res.Usage == nil || res.Usage.InputTokens != 900 || res.Usage.OutputTokens != 40 {
		t.Fatalf("result %+v", res)
	}
	if got := summaryText(res); !strings.HasPrefix(got, "[Earlier conversation compacted: 5 messages") || !strings.HasSuffix(got, "## Goal\nship it") {
		t.Errorf("summary %q", got)
	}
	if len(res.Summaries) != 1 || res.Summaries[0].Timestamp != now.UnixMilli() {
		t.Errorf("summary message %+v", res.Summaries)
	}
	req := m.Requests()[0]
	sm, _ := req.Messages[0].(*contract.SystemMessage)
	if sm == nil || sm.Text() != compaction.SummaryPrompt || req.MaxOutputTokens != 2000 || len(req.Tools()) != 0 || len(req.Messages) != 2 {
		t.Fatalf("request %+v", req)
	}
	body := req.Messages[1].(*contract.UserMessage).Content.Text()
	if !strings.Contains(body, strings.Repeat("e", 4000)) || strings.Contains(body, "ffff") {
		t.Error("transcript should hold exactly the compacted messages")
	}
	prompt := compaction.SummaryPrompt
	for _, section := range []string{"## Goal", "## Decisions and constraints", "## Files", "## Progress", "## Open tasks"} {
		if !strings.Contains(prompt, section) {
			t.Errorf("prompt lacks %s", section)
		}
	}
}

// Instructions given with a manual compaction reach the summarizer's request.
func TestSummaryInstructions(t *testing.T) {
	m := larptest.NewMockProvider(larptest.Turn().Text("## Goal\nship it").Build(), larptest.Turn().Text("## Goal\nship it").Build())
	s := &compaction.Summary{KeepRecentTokens: 600}
	in := input(m)
	in.Instructions = "  focus on the database migration  "
	if _, err := s.Compact(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	body := m.Requests()[0].Messages[1].(*contract.UserMessage).Content.Text()
	if !strings.Contains(body, "Additional instructions from the user for this summary:\nfocus on the database migration") {
		t.Errorf("request body lacks the instructions:\n%s", body[len(body)-300:])
	}
	if _, err := s.Compact(context.Background(), input(m)); err != nil {
		t.Fatal(err)
	}
	if body := m.Requests()[1].Messages[1].(*contract.UserMessage).Content.Text(); strings.Contains(body, "Additional instructions") {
		t.Error("instructions appeared without being given")
	}
}

func TestSummaryFallbacks(t *testing.T) {
	cases := map[string]struct {
		turn   larptest.TurnScript
		reason string
		usage  bool
	}{
		"error":     {larptest.Turn().Error(contract.ErrOverloaded, "busy").Build(), "busy", false},
		"truncated": {larptest.Turn().Text("partial").Usage(10, 2000).MaxTokens().Build(), "cut off", true},
		"empty":     {larptest.Turn().Text("  ").Usage(10, 1).Build(), "empty", true},
		"too long":  {larptest.Turn().Text(strings.Repeat("x", 4*400)).Usage(10, 400).Build(), "too long", true},
		"no end":    {larptest.Turn().Text("x").NoTerminal().Build(), "without a result", false},
		"panic":     {larptest.TurnScript{Panic: true}, "panicked", false},
		"nil":       {larptest.TurnScript{NilChannel: true}, "nil stream", false},
		"timeout":   {larptest.Turn().Delay(time.Second).Text("slow").Build(), "timed out", false},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m := larptest.NewMockProvider(c.turn)
			// Only the timeout case needs a short timeout; the others get a long one, so a slow
			// runner cannot turn them into timeouts.
			timeout := 30 * time.Second
			if name == "timeout" {
				timeout = 50 * time.Millisecond
			}
			s := &compaction.Summary{KeepRecentTokens: 600, MaxSummaryTokens: 200, Timeout: timeout}
			res, err := s.Compact(context.Background(), input(m))
			if err != nil || res == nil {
				t.Fatalf("%v %v", res, err)
			}
			if !strings.Contains(res.Warning, "fell back to the digest") || !strings.Contains(res.Warning, c.reason) {
				t.Errorf("warning %q", res.Warning)
			}
			if !strings.Contains(summaryText(res), "User requests:") || cutOf(res) != 5 {
				t.Errorf("not a digest: %q", summaryText(res))
			}
			if (res.Usage != nil) != c.usage {
				t.Errorf("usage %+v", res.Usage)
			}
			if !strings.Contains(string(res.Details), `"fallback"`) || !strings.Contains(string(res.Details), `"compactedMessages":5`) {
				t.Errorf("details %s", res.Details)
			}
		})
	}
}

func TestSummaryWithoutProvider(t *testing.T) {
	res, err := (&compaction.Summary{KeepRecentTokens: 600}).Compact(context.Background(), input(nil))
	if err != nil || res == nil || !strings.Contains(res.Warning, "no provider") {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestSummaryNothingToCompactAndCancel(t *testing.T) {
	m := larptest.NewMockProvider()
	in := input(m)
	in.Messages = in.Messages[:1]
	if res, err := (&compaction.Summary{}).Compact(context.Background(), in); res != nil || err != nil {
		t.Errorf("%v %v", res, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (&compaction.Summary{}).Compact(ctx, input(m)); err == nil {
		t.Error("cancelled before: no error")
	}
	// Cancelled during the call: an abort, not a fallback.
	slow := larptest.NewMockProvider(larptest.Turn().Delay(time.Second).Text("slow").Build())
	ctx, cancel = context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	if res, err := (&compaction.Summary{KeepRecentTokens: 600}).Compact(ctx, input(slow)); err == nil || res != nil {
		t.Errorf("cancelled during: %v %v", res, err)
	}
	if calls := m.Calls(); calls != 0 {
		t.Errorf("%d calls", calls)
	}
}

func TestTranscript(t *testing.T) {
	msgs := contract.Messages{
		&contract.CompactionSummaryMessage{Summary: "EARLIER"},
		&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{Text: "fix it"}, &contract.ImageBlock{MimeType: "image/png", Data: "AAAA"}}},
		&contract.AssistantMessage{Content: contract.Blocks{
			&contract.ThinkingBlock{Thinking: "SECRET"}, &contract.TextBlock{Text: "looking"},
			&contract.ToolCallBlock{ID: "c1", Name: "bash", Args: []byte(`{"command":"ls"}`)},
		}},
		&contract.ToolResultMessage{ToolCallID: "c1", ToolName: "bash", IsError: true, Content: contract.Blocks{&contract.TextBlock{Text: strings.Repeat("o", 5000)}}},
		&contract.AssistantMessage{StopReason: contract.StopError, ErrorMessage: "overloaded"},
	}
	got := compaction.Transcript(msgs, 100_000)
	for _, want := range []string{
		"## Summary of the conversation before this transcript\nEARLIER",
		"## User\nfix it\n[image]",
		"## Assistant\nlooking\n[tool call c1 bash: {\"command\":\"ls\"}]",
		"## Tool result c1 bash (error)\n" + strings.Repeat("o", 2000) + "…",
		"[this response failed: overloaded]",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("transcript lacks %q", want)
		}
	}
	if strings.Contains(got, "SECRET") {
		t.Error("thinking leaked into the transcript")
	}
	// A small budget drops the oldest messages but keeps the earlier summary.
	var many contract.Messages
	many = append(many, msgs[0])
	for i := range 50 {
		many = append(many, user(strings.Repeat("m", 400)+string(rune('A'+i%26))))
	}
	small := compaction.Transcript(many, 1000)
	if !strings.HasPrefix(small, "## Summary of the conversation before this transcript\nEARLIER\n\n[") ||
		!strings.Contains(small, "earlier messages omitted]") || len(small) > 4000+200 {
		t.Errorf("budgeted transcript (%d bytes): %.200q", len(small), small)
	}
	if !strings.HasSuffix(small, strings.Repeat("m", 400)+string(rune('A'+49%26))) {
		t.Error("newest message dropped")
	}
}
