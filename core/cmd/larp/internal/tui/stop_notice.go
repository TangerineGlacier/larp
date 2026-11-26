package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// A reply that stops short says why in the transcript: cut off at the output limit, empty, a
// provider error (rate limit, auth, overload, network), the turn limit, or a model that has gone
// quiet. Without these a reply that just ends looked like nothing had happened.

// stallAfter is how long without an event from a running agent before the status says so.
const stallAfter = 30 * time.Second

// replyNotice is what to say about an assistant message that ended short, or "".
func replyNotice(msg *contract.AssistantMessage) (label, text string) {
	switch msg.StopReason {
	case contract.StopMaxTokens:
		n := ""
		if msg.Usage != nil && msg.Usage.OutputTokens > 0 {
			n = fmt.Sprintf(" (%s tokens)", shortTokens(msg.Usage.OutputTokens))
		}
		return "cut off", "The reply was cut off: it reached the model's output limit" + n + ". Say \"continue\" to have it go on, " +
			"or raise Max output tokens in /settings (maxOutputTokens)."
	case contract.StopEndTurn, "":
		if len(msg.ToolCalls()) > 0 || strings.TrimSpace(msg.Content.Text()) != "" {
			return "", ""
		}
		for _, b := range msg.Content {
			if t, ok := b.(*contract.ThinkingBlock); ok && (t.Redacted || strings.TrimSpace(t.Thinking) != "") {
				return "no answer", "The model thought but sent no answer. Send your message again, or say \"continue\"."
			}
		}
		return "empty reply", "The model sent an empty reply (no text and no tool calls). Send your message again, or try another model with /model."
	}
	return "", "" // errors come as an ErrorEvent; an abort is the person's own
}

// providerErrorText is a provider failure as the transcript shows it: what happened, in words,
// then the provider's own message.
func providerErrorText(code, message string) (label, text string) {
	var why string
	switch contract.ErrorCode(code) {
	case contract.ErrRateLimit:
		label, why = "rate limit", "The provider's rate or usage limit was hit, and retrying did not get through. Wait a little and send again, or switch model with /model."
	case contract.ErrOverloaded:
		label, why = "overloaded", "The provider is overloaded and retrying did not help. Try again shortly, or switch model with /model."
	case contract.ErrAuth:
		label, why = "auth", "The provider refused the API key. Check it with /login."
	case contract.ErrNetwork:
		label, why = "network", "The connection to the provider failed or timed out before the reply finished."
	case contract.ErrContextOverflow:
		label, why = "too long", "The conversation is too long for the model, even after compacting. Try /compact with a focus, or /new."
	case contract.ErrInvalidRequest:
		label, why = "rejected", "The provider rejected the request."
	default:
		label, why = "reply stopped", "The model's reply stopped unexpectedly."
	}
	if message = strings.TrimSpace(message); message != "" {
		why += " Provider said: " + message
	}
	return label, why
}

// stallStatus is the status while the agent has been silent for since, or "" when it has not
// been silent for long.
func stallStatus(since time.Duration) string {
	if since < stallAfter {
		return ""
	}
	return fmt.Sprintf("no response from the model for %ds: still waiting (esc aborts)", int(since.Seconds()))
}

// checkStall says in the status when a run has gone quiet: no event for stallAfter while the
// model, not a tool or a question to the person, is what the run waits on.
func (m *tuiModel) checkStall() {
	if !m.running || m.lastEvent.IsZero() || len(m.activeTools) > 0 || len(m.dialogs) > 0 || m.phase == "COMPACT" {
		return
	}
	if s := stallStatus(time.Since(m.lastEvent)); s != "" {
		m.status, m.stalled = s, true
	}
}

// smallWindow is a context window that larp's own prompt and tools nearly fill.
const smallWindow = 16_000

// compactionSkippedNote explains an automatic compaction that found nothing to drop. On a small
// window the cause is the window itself (the prompt and tools fill it), which only a larger
// context on the server fixes.
func compactionSkippedNote(msg string, window int) string {
	if window > 0 && window < smallWindow {
		return fmt.Sprintf("This model's context window is only %s tokens, and larp's prompt and tools take most of it, "+
			"so there is little room for the conversation and nothing to compact yet. Give the model more context "+
			"(llama.cpp: -c 32768; LM Studio: the context length when loading; Ollama: num_ctx), or pick another model with /model.",
			thousands(window))
	}
	return msg + " (shown once a session)"
}
