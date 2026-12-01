package compaction

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

func call(id, name, args string) *contract.AssistantMessage {
	return &contract.AssistantMessage{Content: contract.Blocks{&contract.ToolCallBlock{ID: id, Name: name, Args: json.RawMessage(args)}}}
}

func result(id, details string) *contract.ToolResultMessage {
	m := &contract.ToolResultMessage{ToolCallID: id, Content: contract.Blocks{&contract.TextBlock{Text: "out"}}}
	if details != "" {
		m.Details = json.RawMessage(details)
	}
	return m
}

func TestSafeCut(t *testing.T) {
	msgs := contract.Messages{text(contract.RoleUser, "a"), call("1", "bash", `{}`), result("1", ""), call("2", "x", `{}`), result("2", ""), text(contract.RoleAssistant, "b")}
	cases := map[int]int{-1: 0, 0: 0, 1: 1, 2: 1, 3: 3, 4: 3, 5: 5, 6: 6, 99: 6}
	for in, want := range cases {
		if got := SafeCut(msgs, in); got != want {
			t.Errorf("SafeCut(%d) = %d, want %d", in, got, want)
		}
	}
	if got := SafeCut(contract.Messages{result("1", ""), result("2", "")}, 1); got != 0 {
		t.Errorf("all results: %d, want 0", got)
	}
}

func TestCutPointKeepsRecentTokens(t *testing.T) {
	var msgs contract.Messages
	for range 10 {
		msgs = append(msgs, text(contract.RoleUser, strings.Repeat("x", 396))) // 100 tokens each
	}
	if got := CutPoint(msgs, 250); got != 7 {
		t.Errorf("cut = %d, want 7 (three messages reach 250 tokens)", got)
	}
	if got := CutPoint(msgs, 1_000_000); got != 0 {
		t.Errorf("everything fits: cut = %d, want 0", got)
	}
	if got := CutPoint(msgs, 0); got != 10 {
		t.Errorf("keep nothing: cut = %d, want 10", got)
	}
	if got := CutPoint(nil, 10); got != 0 {
		t.Errorf("empty: cut = %d", got)
	}
}

// TestCutPointNeverSplitsToolCalls is a property test: for random conversations and
// budgets, every tool result kept has its call kept too.
func TestCutPointNeverSplitsToolCalls(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for iter := range 2000 {
		var msgs contract.Messages
		n := 0
		for len(msgs) < 1+rng.IntN(30) {
			switch rng.IntN(3) {
			case 0:
				msgs = append(msgs, text(contract.RoleUser, strings.Repeat("u", rng.IntN(400))))
			case 1:
				msgs = append(msgs, text(contract.RoleAssistant, strings.Repeat("a", rng.IntN(400))))
			default:
				k := 1 + rng.IntN(4)
				am := &contract.AssistantMessage{}
				var rs contract.Messages
				for range k {
					n++
					id := fmt.Sprint(n)
					am.Content = append(am.Content, &contract.ToolCallBlock{ID: id, Name: "t", Args: json.RawMessage(`{}`)})
					rs = append(rs, &contract.ToolResultMessage{ToolCallID: id, Content: contract.Blocks{&contract.TextBlock{Text: strings.Repeat("r", rng.IntN(800))}}})
				}
				msgs = append(append(msgs, am), rs...)
			}
		}
		keep := rng.IntN(600)
		cut := CutPoint(msgs, keep)
		if cut < 0 || cut > len(msgs) {
			t.Fatalf("iter %d: cut %d out of range", iter, cut)
		}
		if cut == 0 {
			continue
		}
		calls := map[string]bool{}
		for _, m := range msgs[cut:] {
			switch m := m.(type) {
			case *contract.AssistantMessage:
				for _, c := range m.ToolCalls() {
					calls[c.ID] = true
				}
			case *contract.ToolResultMessage:
				if !calls[m.ToolCallID] {
					t.Fatalf("iter %d: cut %d keeps result %s without its call", iter, cut, m.ToolCallID)
				}
			}
		}
	}
}

func TestDigestCompact(t *testing.T) {
	now := time.UnixMilli(1_800_000_000_000)
	var msgs contract.Messages
	for range 6 {
		msgs = append(msgs, text(contract.RoleUser, strings.Repeat("x", 4000)))
	}
	d := &Digest{KeepRecentTokens: 2000, Clock: func() time.Time { return now }}
	if d.Name() != "digest" {
		t.Fatal(d.Name())
	}
	res, err := d.Compact(context.Background(), contract.CompactionInput{Messages: msgs, TargetTokens: 100_000})
	if err != nil || res == nil {
		t.Fatalf("%v %v", res, err)
	}
	if cutOf(res) != 4 || res.Summaries[0].Summary == "" || res.Summaries[0].Timestamp != now.UnixMilli() {
		t.Errorf("result %+v", res)
	}
	if string(res.Details) != `{"compactedMessages":4}` {
		t.Errorf("details %s", res.Details)
	}
	// The target caps the tail: half of 2000 is 1000 tokens, one message.
	res, _ = d.Compact(context.Background(), contract.CompactionInput{Messages: msgs, TargetTokens: 2000})
	if cutOf(res) != 5 {
		t.Errorf("capped keep index %d", cutOf(res))
	}
	// Nothing old enough.
	if res, err := (&Digest{}).Compact(context.Background(), contract.CompactionInput{Messages: msgs[:2]}); res != nil || err != nil {
		t.Errorf("small context: %v %v", res, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := d.Compact(ctx, contract.CompactionInput{Messages: msgs}); err == nil {
		t.Error("cancelled context: no error")
	}
}

func TestDigestText(t *testing.T) {
	msgs := contract.Messages{
		text(contract.RoleUser, "fix the failing test\nsecond line is dropped"),
		call("1", "read", `{"path":"a.go"}`), result("1", ""),
		call("2", "edit", `{"path":"b.go"}`), result("2", ""),
		call("3", "bash", `{"command":"go test ./..."}`), result("3", `{"exitCode":1}`),
		call("4", "bash", `{"command":"false"}`), &contract.ToolResultMessage{ToolCallID: "4", IsError: true},
		call("5", "grep", `{"pattern":"TODO"}`), result("5", ""),
		call("6", "write", `{"path":"c.go"}`), result("6", ""),
		text(contract.RoleAssistant, "All tests pass now."),
	}
	got := DigestText(msgs, 4000)
	for _, want := range []string{
		"14 messages were replaced",
		"User requests:\n- fix the failing test\n",
		"Files read:\n- a.go\n",
		"Files created or edited:\n- b.go\n- c.go\n",
		"Commands run:\n- go test ./... → exit 1\n- false → failed\n",
		"Searches:\n- grep TODO\n",
		"Last assistant reply before this point:\nAll tests pass now.",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "second line") {
		t.Error("multi-line request not cut to its first line")
	}
}

func TestDigestTextLimits(t *testing.T) {
	var msgs contract.Messages
	for i := range 30 {
		msgs = append(msgs, text(contract.RoleUser, fmt.Sprintf("request %d", i)))
	}
	got := DigestText(msgs, 4000)
	if !strings.Contains(got, "- (15 earlier omitted)\n- request 15\n") || strings.Contains(got, "request 14\n") {
		t.Errorf("section limit:\n%s", got)
	}
	if got := DigestText(msgs, 10); len([]rune(got)) > 41 {
		t.Errorf("budget of 10 tokens gave %d runes", len([]rune(got)))
	}
}

func TestDigestCarriesEarlierSummary(t *testing.T) {
	first := DigestText(contract.Messages{text(contract.RoleUser, "build the parser")}, 4000)
	prev := &contract.CompactionSummaryMessage{Summary: first}
	got := DigestText(contract.Messages{prev, text(contract.RoleUser, "now add tests")}, 4000)
	if !strings.Contains(got, "Summary of the conversation before that:\nUser requests:\n- build the parser") {
		t.Errorf("earlier summary not carried:\n%s", got)
	}
	if !strings.Contains(got, "User requests:\n- now add tests\n") || strings.Count(got, "[Earlier conversation compacted") != 1 {
		t.Errorf("digest:\n%s", got)
	}
}

func TestEstimateIgnoresUsageBeforeSummary(t *testing.T) {
	old := &contract.AssistantMessage{Timestamp: 1, Usage: &contract.Usage{InputTokens: 150_000}}
	sum := &contract.CompactionSummaryMessage{Timestamp: 2, Summary: "abcd"}
	if got := Estimate(&contract.Request{Messages: contract.Messages{sum, old}}); got != MessageTokens(sum)+MessageTokens(old) {
		t.Errorf("estimate %d: usage from before the compaction was trusted", got)
	}
	newer := &contract.AssistantMessage{Timestamp: 3, Usage: &contract.Usage{InputTokens: 100}}
	if got := Estimate(&contract.Request{Messages: contract.Messages{sum, newer}}); got != 100 {
		t.Errorf("estimate %d, want 100", got)
	}
}

// cutOf is the number of leading messages a prefix plan summarizes.
func cutOf(res *contract.CompactionResult) int {
	n := 0
	for _, d := range res.Plan {
		if d != contract.Summarize {
			break
		}
		n++
	}
	return n
}

// A pipe that hid a failure is not recorded as a plain "exit 0" (ISSUES.md #21).
func TestDigestTextKeepsAHiddenPipeFailure(t *testing.T) {
	msgs := contract.Messages{
		call("1", "bash", `{"command":"go test ./... | tail -5"}`), result("1", `{"exitCode":0,"pipeMasksFailure":true}`),
		call("2", "bash", `{"command":"go vet ./..."}`), result("2", `{"exitCode":0}`),
	}
	got := DigestText(msgs, 4000)
	for _, want := range []string{"go test ./... | tail -5 → exit 0 (a pipe hid a failure in the output)\n", "go vet ./... → exit 0\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
}
