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
		"Last assistant reply before this point:\n> All tests pass now.",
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
	// Merged into one list, oldest first, not nested under a header (ISSUES.md #19).
	if !strings.Contains(got, "User requests:\n- build the parser\n- now add tests\n") {
		t.Errorf("earlier summary not merged:\n%s", got)
	}
	if strings.Count(got, "[Earlier conversation compacted") != 1 || strings.Contains(got, "Summary of the conversation before that") {
		t.Errorf("digest:\n%s", got)
	}
	if !strings.Contains(got, "2 messages were replaced") {
		t.Errorf("the count should include what the earlier summary stood for:\n%s", got)
	}
}

// round is one stretch of a long task: n requests, each with a distinct command and a reply.
func round(r, n int) contract.Messages {
	var msgs contract.Messages
	for i := range n {
		id := fmt.Sprintf("c%d-%d", r, i)
		msgs = append(msgs,
			text(contract.RoleUser, fmt.Sprintf("round %d request %d", r, i)),
			call(id, "bash", fmt.Sprintf(`{"command":"make step-%d-%d"}`, r, i)), result(id, `{"exitCode":0}`),
			call(id+"r", "read", fmt.Sprintf(`{"path":"r%d/f%d.go"}`, r, i)), result(id+"r", ""),
			text(contract.RoleAssistant, fmt.Sprintf("Found in round %d step %d: the cache key ignores the model.", r, i)))
	}
	return msgs
}

// Compacting round after round keeps one header and the newest items of every list, however long it
// goes on: it used to nest one more header each time and cut the newest sections (ISSUES.md #19).
func TestDigestKeepsTheNewestAcrossManyCompactions(t *testing.T) {
	var summary *contract.CompactionSummaryMessage
	for r := range 12 {
		msgs := round(r, 20)
		if summary != nil {
			msgs = append(contract.Messages{summary}, msgs...)
		}
		summary = &contract.CompactionSummaryMessage{Summary: DigestText(msgs, 4000)}
	}
	got := summary.Summary
	if n := strings.Count(got, "[Earlier conversation compacted"); n != 1 {
		t.Errorf("%d headers", n)
	}
	if strings.Contains(got, "Summary of the conversation before that") {
		t.Error("nested summary")
	}
	for _, want := range []string{
		"- round 11 request 19\n", "- make step-11-19 → exit 0\n", "- r11/f19.go\n",
		"- Found in round 11 step 18: the cache key ignores the model.\n",
		"Last assistant reply before this point:\n> Found in round 11 step 19",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
	// The last 15 requests and 20 commands are the newest, and what was dropped is counted.
	for _, want := range []string{"- round 11 request 5\n", "- make step-11-0 → exit 0\n", "- (225 earlier omitted)\n", "- (220 earlier omitted)\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "round 10 request 19") {
		t.Errorf("an old request outlived the limit:\n%s", got)
	}
	if got, limit := len([]rune(got)), 4000*bytesPerToken; got > limit {
		t.Errorf("%d runes, over the budget of %d", got, limit)
	}
	// 12 rounds of 20 requests, each with 6 messages.
	if !strings.Contains(got, "1440 messages were replaced") {
		t.Errorf("message count:\n%s", strings.SplitN(got, "\n", 2)[0])
	}
}

// A command that ran again is listed once, with its last result.
func TestDigestKeepsTheLastResultOfACommand(t *testing.T) {
	msgs := contract.Messages{
		call("1", "bash", `{"command":"go test ./..."}`), result("1", `{"exitCode":1}`),
		call("2", "bash", `{"command":"go vet ./..."}`), result("2", `{"exitCode":0}`),
		call("3", "bash", `{"command":"go test ./..."}`), result("3", `{"exitCode":0}`),
	}
	got := DigestText(msgs, 4000)
	if !strings.Contains(got, "Commands run:\n- go vet ./... → exit 0\n- go test ./... → exit 0\n") || strings.Contains(got, "exit 1") {
		t.Errorf("digest:\n%s", got)
	}
	// Also across a compaction.
	prev := &contract.CompactionSummaryMessage{Summary: got}
	next := DigestText(append(contract.Messages{prev}, call("4", "bash", `{"command":"go vet ./..."}`), result("4", `{"exitCode":2}`)), 4000)
	if !strings.Contains(next, "- go test ./... → exit 0\n- go vet ./... → exit 2\n") || strings.Contains(next, "go vet ./... → exit 0") {
		t.Errorf("next:\n%s", next)
	}
}

// A summary some other compactor wrote is kept, once, behind markers, and not cut by later compactions.
func TestDigestKeepsAForeignSummary(t *testing.T) {
	model := &contract.CompactionSummaryMessage{Summary: "## Goal\nMigrate the billing service.\n\n## Decisions\n- keep the old API"}
	first := DigestText(contract.Messages{model, text(contract.RoleUser, "go on")}, 4000)
	second := DigestText(contract.Messages{&contract.CompactionSummaryMessage{Summary: first}, text(contract.RoleUser, "and then")}, 4000)
	for _, got := range []string{first, second} {
		if !strings.Contains(got, "Migrate the billing service.") || !strings.Contains(got, "- keep the old API") || strings.Count(got, foreignOpen) != 1 {
			t.Errorf("foreign summary:\n%s", got)
		}
	}
	if !strings.Contains(second, "- go on\n- and then\n") {
		t.Errorf("requests:\n%s", second)
	}
}

// A summary in the old nested format (a session saved before the fix) is read: the headers go and the
// newest section of each list wins.
func TestDigestReadsTheOldNestedFormat(t *testing.T) {
	old := "[Earlier conversation compacted: 40 messages were replaced by this summary to save context. The full history is still in the session file.]\n" +
		"\nSummary of the conversation before that:\nSummary of the conversation before that:\nUser requests:\n- first ask\n\nCommands run:\n- make → exit 1\n\nLast assistant reply before this point:\nold reply\n" +
		"\nUser requests:\n- second ask\n\nCommands run:\n- make → exit 0\n\nLast assistant reply before this point:\nnewest reply\n"
	got := DigestText(contract.Messages{&contract.CompactionSummaryMessage{Summary: old}, text(contract.RoleUser, "third ask")}, 4000)
	for _, want := range []string{"User requests:\n- first ask\n- second ask\n- third ask\n", "Commands run:\n- make → exit 0\n", "Last assistant reply before this point:\n> newest reply\n", "41 messages were replaced"} {
		if !strings.Contains(got, want) {
			t.Errorf("digest lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Summary of the conversation before that") || strings.Contains(got, "make → exit 1") {
		t.Errorf("old nesting survived:\n%s", got)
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

// A last reply that looks like the digest's own sections is read back as the reply, not as sections.
func TestDigestReadsBackAReplyThatLooksLikeASection(t *testing.T) {
	reply := "Here is what I found.\n\nFiles read:\n- secret.go\n- other.go\n\nCommands run:\n- rm -rf /\n\nLast assistant reply before this point:\nnested"
	msgs := contract.Messages{text(contract.RoleUser, "look around"), text(contract.RoleAssistant, reply)}
	first := DigestText(msgs, 4000)
	second := DigestText(contract.Messages{&contract.CompactionSummaryMessage{Summary: first}, text(contract.RoleUser, "and then"), text(contract.RoleAssistant, "Done.")}, 4000)
	for i, got := range []string{first, second} {
		if i == 1 {
			continue // its last reply is "Done."; the earlier one is a note, checked below
		}
		if strings.Contains(got, "Files read:\n- secret.go") || strings.Contains(got, "Commands run:\n- rm -rf /") {
			t.Errorf("round %d: the reply's lines became sections:\n%s", i, got)
		}
		back := digestFrom(got)
		if back.last != reply || len(back.lists[secRead]) != 0 || len(back.lists[secCommands]) != 0 {
			t.Errorf("round %d: read back %q, lists %v", i, back.last, back.lists)
		}
	}
	// The next compaction keeps the reply as a note once a newer one follows.
	if !strings.Contains(second, "Assistant notes:\n- Here is what I found.") {
		t.Errorf("the earlier reply was lost:\n%s", second)
	}
}

// The summary compactor writes the digest's header over the model's own text. A digest that finds one in
// the messages it summarizes keeps it, goal and all (a live run lost the goal here, and the model wandered).
func TestDigestKeepsAModelSummaryThatCarriesTheDigestHeader(t *testing.T) {
	model := &contract.CompactionSummaryMessage{Summary: "[Earlier conversation compacted: 3 messages were replaced by this summary to save context. The full history is still in the session file.]\n\n" +
		"## Goal\nMigrate the billing service to the new API.\n\n## Files\n- billing.go: partly read\n\n## Open tasks\n- read invoice.go"}
	msgs := contract.Messages{model, call("1", "bash", `{"command":"cat invoice.go"}`), result("1", `{"exitCode":0}`), text(contract.RoleAssistant, "Read it.")}
	first := DigestText(msgs, 4000)
	second := DigestText(contract.Messages{&contract.CompactionSummaryMessage{Summary: first}, call("2", "bash", `{"command":"go build"}`), result("2", `{"exitCode":0}`)}, 4000)
	for i, got := range []string{first, second} {
		for _, want := range []string{"Migrate the billing service to the new API.", "- billing.go: partly read", "- read invoice.go", "cat invoice.go → exit 0"} {
			if !strings.Contains(got, want) {
				t.Errorf("round %d lacks %q:\n%s", i, want, got)
			}
		}
		if strings.Count(got, "[Earlier conversation compacted") != 1 {
			t.Errorf("round %d has several headers:\n%s", i, got)
		}
	}
	if !strings.Contains(first, "4 messages were replaced") && !strings.Contains(first, "6 messages were replaced") {
		t.Errorf("count:\n%s", strings.SplitN(first, "\n", 2)[0])
	}
	// Under a tight budget the earlier summary is cut, not dropped.
	tight := DigestText(msgs, 150)
	if !strings.Contains(tight, "Migrate the billing") {
		t.Errorf("a tight budget lost the goal:\n%s", tight)
	}
}
