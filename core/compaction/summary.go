package compaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// SummaryPrompt is the system prompt of the Summary compactor.
const SummaryPrompt = `You compress the earlier part of a conversation between a user and a coding agent so the agent can continue the work without it. You will get a transcript. Write a summary for the agent, not for the user, in these sections:

## Goal
What the user wants overall, in their words where possible.

## Decisions and constraints
Choices made, approaches rejected and why, user preferences and instructions that still apply.

## Files
Files read, created or changed, each with one line on what matters about it now.

## Progress
What has been done, including commands run and their outcomes (tests passing or failing).

## Open tasks
What remains, including anything the agent promised to do next.

Be specific: keep paths, names, error messages and numbers exactly. Leave out pleasantries and anything that no longer matters. Do not invent anything that is not in the transcript. Keep the whole summary under 600 words: a longer one is cut off and thrown away. Write only the summary.`

// Summary is a Compactor that asks the model to summarize the compacted messages. It falls
// back to Digest (with a warning) when the call fails, times out, is truncated, or
// returns an empty or over-long summary. Usage of the call is always reported.
type Summary struct {
	// KeepRecentTokens is how much recent conversation stays verbatim (0 = 20k).
	KeepRecentTokens int
	// MaxSummaryTokens caps the summary (0 = 2000).
	MaxSummaryTokens int
	// Timeout bounds the model call (0 = 2 minutes). Cancelling the caller's context is an
	// abort, not a fallback.
	Timeout time.Duration
	// Clock stamps the summary message; nil means time.Now.
	Clock func() time.Time
}

var _ contract.Compactor = (*Summary)(nil)

// Name implements contract.Compactor.
func (s *Summary) Name() string { return "summary" }

// Compact implements contract.Compactor.
func (s *Summary) Compact(ctx context.Context, in contract.CompactionInput) (*contract.CompactionResult, error) {
	digest := &Digest{KeepRecentTokens: s.KeepRecentTokens, Clock: s.Clock}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	keep := s.KeepRecentTokens
	if keep <= 0 {
		keep = Settings{}.KeepRecent()
	}
	if in.TargetTokens > 0 {
		keep = min(keep, in.TargetTokens/2)
	}
	cut := CutPoint(in.Messages, keep)
	if cut == 0 {
		return nil, nil
	}
	fallback := func(usage *contract.Usage, reason string) (*contract.CompactionResult, error) {
		res, err := digest.Compact(ctx, in)
		if err != nil || res == nil {
			return res, err
		}
		res.Usage = usage
		res.Warning = "Summary compaction fell back to the digest: " + reason
		res.Details = mergeDetails(res.Details, map[string]string{"fallback": reason})
		return res, nil
	}
	text, usage, err := s.SummarizeRun(ctx, in, in.Messages[:cut])
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case err != nil:
		return fallback(usage, err.Error())
	}
	clock := s.Clock
	if clock == nil {
		clock = time.Now
	}
	details, _ := json.Marshal(map[string]int{"compactedMessages": cut})
	res := contract.PrefixPlan(len(in.Messages), cut, &contract.CompactionSummaryMessage{
		Timestamp: clock().UnixMilli(), Summary: text, TokensBefore: in.EstimatedTokens,
	})
	if res == nil {
		return nil, nil
	}
	res.Details, res.Usage = details, usage
	return res, nil
}

// RunSummarizer summarizes a stretch of the conversation with the model, for the compactors that
// replace parts of it (Decision, CORE-111).
type RunSummarizer interface {
	// SummarizeRun returns the summary text of run, with the model that in names, and the usage of
	// the call (set even when err is not). An error means no usable summary: the caller falls back.
	SummarizeRun(ctx context.Context, in contract.CompactionInput, run contract.Messages) (string, *contract.Usage, error)
}

var _ RunSummarizer = (*Summary)(nil)

// SummarizeRun implements RunSummarizer: it asks the model, through in.Provider, for a summary of
// run in the form SummaryPrompt describes, with in.Instructions as extra guidance. It fails when
// there is no provider, the call fails or times out, or the summary is empty or over-long.
func (s *Summary) SummarizeRun(ctx context.Context, in contract.CompactionInput, run contract.Messages) (string, *contract.Usage, error) {
	if in.Provider == nil {
		return "", nil, errors.New("no provider")
	}
	maxOut := s.MaxSummaryTokens
	if maxOut <= 0 {
		maxOut = 2000
	}
	window := in.Model.ContextWindow
	if window <= 0 {
		window = 100_000
	}
	inputBudget := max(window-maxOut-4000, 2000) // room for the prompt and framing
	transcript := Transcript(run, inputBudget)
	framing := "Summarize the transcript above as instructed."
	if extra := strings.TrimSpace(in.Instructions); extra != "" {
		framing += "\n\nAdditional instructions from the user for this summary:\n" + extra
	}
	req := &contract.Request{
		Messages: contract.Messages{
			&contract.SystemMessage{Sections: []contract.Section{{Name: "compaction", Text: SummaryPrompt}}},
			&contract.UserMessage{Content: contract.Blocks{&contract.TextBlock{
				Text: "<transcript>\n" + transcript + "\n</transcript>\n\n" + framing,
			}}},
		},
		MaxOutputTokens: maxOut,
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Minute
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	text, usage, err := collect(callCtx, in.Provider, req)
	switch {
	case ctx.Err() != nil:
		return "", usage, ctx.Err()
	case err != nil:
		return "", usage, err
	case strings.TrimSpace(text) == "":
		return "", usage, errors.New("the model returned an empty summary")
	case textTokens(text) > maxOut*3/2:
		return "", usage, fmt.Errorf("the summary was too long (about %d tokens, limit %d)", textTokens(text), maxOut)
	}
	header := fmt.Sprintf("[Earlier conversation compacted: %d messages were replaced by this summary to save context. The full history is still in the session file.]\n\n", len(run))
	return header + strings.TrimSpace(text), usage, nil
}

// collect runs one provider call and returns its text and usage (usage may be set even
// when err is not nil).
func collect(ctx context.Context, p contract.Provider, req *contract.Request) (text string, usage *contract.Usage, err error) {
	ch, err := safeStream(ctx, p, req)
	if err != nil {
		return "", nil, err
	}
	if ch == nil {
		return "", nil, errors.New("provider returned a nil stream")
	}
	var sb strings.Builder
	var u contract.Usage
	sawUsage := false
	usageOf := func() *contract.Usage {
		if !sawUsage {
			return nil
		}
		return &u
	}
	for {
		select {
		case <-ctx.Done():
			go drain(ch)
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", usageOf(), errors.New("the summary call timed out")
			}
			return "", usageOf(), ctx.Err()
		case ev, ok := <-ch:
			if !ok {
				return "", usageOf(), errors.New("the stream ended without a result")
			}
			switch ev := ev.(type) {
			case *contract.StreamTextDelta:
				sb.WriteString(ev.Delta)
			case *contract.StreamUsage:
				u, sawUsage = ev.Usage.Apply(u), true
			case *contract.StreamError:
				go drain(ch)
				return "", usageOf(), &ev.Error
			case *contract.StreamDone:
				go drain(ch)
				if ev.StopReason == contract.StopMaxTokens {
					return "", usageOf(), errors.New("the summary was cut off at the output limit")
				}
				return sb.String(), usageOf(), nil
			}
		}
	}
}

func safeStream(ctx context.Context, p contract.Provider, req *contract.Request) (ch <-chan contract.ProviderEvent, err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("provider panicked: %v", v)
		}
	}()
	return p.Stream(ctx, req), nil
}

// drain consumes the rest of a stream so the provider is not blocked.
func drain(ch <-chan contract.ProviderEvent) {
	for range ch {
	}
}

func mergeDetails(raw json.RawMessage, extra map[string]string) json.RawMessage {
	m := map[string]json.RawMessage{}
	_ = json.Unmarshal(raw, &m)
	for k, v := range extra {
		b, _ := json.Marshal(v)
		m[k] = b
	}
	out, _ := json.Marshal(m)
	return out
}

// Transcript renders messages as plain text for a summarizer, within about budgetTokens.
// Long tool results are shortened, thinking is left out, and when the whole does not fit
// the oldest part is dropped (an earlier compaction summary is always kept).
func Transcript(msgs contract.Messages, budgetTokens int) string {
	var earlier string
	var parts []string
	for _, m := range msgs {
		switch m := m.(type) {
		case *contract.CompactionSummaryMessage:
			earlier = "## Summary of the conversation before this transcript\n" + m.Summary
		case *contract.UserMessage:
			parts = append(parts, "## User\n"+blocksText(m.Content, 8000))
		case *contract.CustomMessage:
			parts = append(parts, "## User (injected by an extension)\n"+blocksText(m.Content, 8000))
		case *contract.BranchSummaryMessage:
			parts = append(parts, "## Summary of a branch the conversation came back from\n"+truncateText(m.Summary, 8000))
		case *contract.BashExecutionMessage:
			if !m.ExcludeFromContext {
				parts = append(parts, "## User ran a command\n"+truncateText(m.Text(), 8000))
			}
		case *contract.AssistantMessage:
			var sb strings.Builder
			sb.WriteString("## Assistant\n")
			if t := blocksText(m.Content, 8000); t != "" {
				sb.WriteString(t + "\n")
			}
			for _, c := range m.ToolCalls() {
				fmt.Fprintf(&sb, "[tool call %s %s: %s]\n", c.ID, c.Name, truncateText(string(c.Args), 1000))
			}
			if m.StopReason == contract.StopError {
				sb.WriteString("[this response failed: " + m.ErrorMessage + "]\n")
			}
			parts = append(parts, strings.TrimRight(sb.String(), "\n"))
		case *contract.ToolResultMessage:
			status := "ok"
			if m.IsError {
				status = "error"
			}
			parts = append(parts, fmt.Sprintf("## Tool result %s %s (%s)\n%s", m.ToolCallID, m.ToolName, status, blocksText(m.Content, 2000)))
		}
	}
	budget := budgetTokens * bytesPerToken
	if earlier != "" {
		earlier = truncateText(earlier, budget/3)
		budget -= len(earlier)
	}
	start, size := len(parts), 0
	for start > 0 && size+len(parts[start-1])+2 <= budget {
		start--
		size += len(parts[start]) + 2
	}
	out := parts[start:]
	if start > 0 {
		out = append([]string{fmt.Sprintf("[%d earlier messages omitted]", start)}, out...)
	}
	if earlier != "" {
		out = append([]string{earlier}, out...)
	}
	return strings.Join(out, "\n\n")
}

func blocksText(blocks contract.Blocks, maxRunes int) string {
	var parts []string
	for _, b := range blocks {
		switch b := b.(type) {
		case *contract.TextBlock:
			parts = append(parts, b.Text)
		case *contract.ImageBlock:
			parts = append(parts, "[image]")
		}
	}
	return truncateText(strings.Join(parts, "\n"), maxRunes)
}
