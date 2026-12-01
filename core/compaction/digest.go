package compaction

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// CutPoint returns the index of the first message to keep so that about keepTokens of
// recent conversation stay verbatim. The cut never separates a tool call from its result:
// the kept part never starts with a tool result. It returns 0 when there is nothing worth
// compacting.
func CutPoint(msgs contract.Messages, keepTokens int) int {
	tail := 0
	cut := len(msgs)
	for cut > 0 && tail < keepTokens {
		cut--
		tail += MessageTokens(msgs[cut])
	}
	return SafeCut(msgs, cut)
}

// SafeCut moves a proposed cut back to the nearest index whose kept part does not start
// with a tool result (so every kept result has its call). It returns 0 if there is none.
func SafeCut(msgs contract.Messages, cut int) int {
	if cut <= 0 {
		return 0
	}
	if cut > len(msgs) {
		cut = len(msgs)
	}
	for cut > 0 && cut < len(msgs) {
		if _, isResult := msgs[cut].(*contract.ToolResultMessage); !isResult {
			return cut
		}
		cut--
	}
	return cut
}

// Digest is the default Compactor: a deterministic summary of the compacted messages
// (requests, files touched, commands run, the last reply), with no model call. It cannot
// fail because of the provider.
type Digest struct {
	// KeepRecentTokens is how much recent conversation stays verbatim (0 = 20k).
	KeepRecentTokens int
	// Clock stamps the summary message; nil means time.Now.
	Clock func() time.Time
}

var _ contract.Compactor = (*Digest)(nil)

// Name implements contract.Compactor.
func (d *Digest) Name() string { return "digest" }

// Compact implements contract.Compactor.
func (d *Digest) Compact(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	keep := d.KeepRecentTokens
	if keep <= 0 {
		keep = Settings{}.KeepRecent()
	}
	if in.TargetTokens > 0 {
		keep = min(keep, in.TargetTokens/2)
	}
	cut := CutPoint(in.Messages, keep)
	if cut == 0 {
		return nil, nil // nothing old enough to compact
	}
	budget := in.TargetTokens / 4
	if budget <= 0 {
		budget = 4000
	}
	text := DigestText(in.Messages[:cut], budget)
	clock := d.Clock
	if clock == nil {
		clock = time.Now
	}
	summary := &contract.CompactionSummaryMessage{
		Timestamp: clock().UnixMilli(), Summary: text, TokensBefore: in.EstimatedTokens,
	}
	details, _ := json.Marshal(map[string]int{"compactedMessages": cut})
	res := contract.PrefixPlan(len(in.Messages), cut, summary)
	if res == nil {
		return nil, nil
	}
	res.Details = details
	return res, nil
}

// DigestText summarizes messages within about budgetTokens.
func DigestText(msgs contract.Messages, budgetTokens int) string {
	var (
		requests      []string
		read, changed = map[string]bool{}, map[string]bool{}
		commands      []string
		searches      []string
		lastReply     string
		exitCodes     = map[string]string{}
		earlier       string
	)
	for _, m := range msgs {
		switch m := m.(type) {
		case *contract.CompactionSummaryMessage:
			earlier = m.Summary // an earlier compaction: carried forward
		case *contract.UserMessage:
			if t := firstLine(m.Content.Text(), 200); t != "" {
				requests = append(requests, t)
			}
		case *contract.CustomMessage:
			if t := firstLine(m.Content.Text(), 200); t != "" {
				requests = append(requests, t)
			}
		case *contract.BranchSummaryMessage:
			if t := firstLine(m.Summary, 200); t != "" {
				requests = append(requests, "(branch) "+t)
			}
		case *contract.BashExecutionMessage: // a command the user ran
			if !m.ExcludeFromContext {
				cmd := firstLine(m.Command, 160)
				if m.ExitCode != nil {
					cmd += fmt.Sprintf(" → exit %d", *m.ExitCode)
				}
				commands = append(commands, cmd)
			}
		case *contract.AssistantMessage:
			if t := strings.TrimSpace(m.Content.Text()); t != "" {
				lastReply = t
			}
		case *contract.ToolResultMessage:
			var d struct {
				ExitCode         *int `json:"exitCode"`
				PipeMasksFailure bool `json:"pipeMasksFailure"`
			}
			if json.Unmarshal(m.Details, &d) == nil && d.ExitCode != nil {
				exitCodes[m.ToolCallID] = fmt.Sprintf("exit %d", *d.ExitCode)
				if d.PipeMasksFailure {
					exitCodes[m.ToolCallID] += " (a pipe hid a failure in the output)"
				}
			} else if m.IsError {
				exitCodes[m.ToolCallID] = "failed"
			}
		}
	}
	for _, m := range msgs { // walk again to list commands and searches in call order
		am, ok := m.(*contract.AssistantMessage)
		if !ok {
			continue
		}
		for _, c := range am.ToolCalls() {
			var args map[string]any
			_ = json.Unmarshal(c.Args, &args)
			str := func(k string) string { s, _ := args[k].(string); return s }
			switch c.Name {
			case "read":
				read[str("path")] = true
			case "write", "edit":
				changed[str("path")] = true
			case "bash":
				cmd := firstLine(str("command"), 160)
				if code := exitCodes[c.ID]; code != "" {
					cmd += " → " + code
				}
				commands = append(commands, cmd)
			case "grep", "find":
				searches = append(searches, c.Name+" "+firstLine(str("pattern"), 80))
			}
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "[Earlier conversation compacted: %d messages were replaced by this summary to save context. The full history is still in the session file.]\n", len(msgs))
	section := func(title string, items []string, limit int) {
		if len(items) == 0 {
			return
		}
		sb.WriteString("\n" + title + ":\n")
		start := max(0, len(items)-limit)
		if start > 0 {
			fmt.Fprintf(&sb, "- (%d earlier omitted)\n", start)
		}
		for _, it := range items[start:] {
			sb.WriteString("- " + it + "\n")
		}
	}
	if earlier != "" {
		_, body, _ := strings.Cut(earlier, "\n")
		sb.WriteString("\nSummary of the conversation before that:\n" + truncateText(strings.TrimSpace(body), budgetTokens*bytesPerToken/3) + "\n")
	}
	section("User requests", requests, 15)
	section("Files read", sortedKeys(read), 40)
	section("Files created or edited", sortedKeys(changed), 40)
	section("Commands run", commands, 20)
	section("Searches", searches, 15)
	if lastReply != "" {
		sb.WriteString("\nLast assistant reply before this point:\n" + truncateText(lastReply, 2000) + "\n")
	}
	return truncateText(sb.String(), budgetTokens*bytesPerToken)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func firstLine(s string, maxRunes int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return truncateText(line, maxRunes)
}

// truncateText cuts s to at most n runes, marking the cut.
func truncateText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
