package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
)

// footer renders the line under the status bar: context use, cost, cache reads and the thinking
// level (CORE-098).
func (m *tuiModel) footer() string {
	var parts []string
	if cu := m.ctxUsage; cu.ContextWindow > 0 {
		parts = append(parts, fmt.Sprintf("ctx %s %s/%s (%.0f%%)", gauge(cu.Percent), shortTokens(int64(cu.Tokens)), shortTokens(int64(cu.ContextWindow)), cu.Percent))
	} else if cu.Tokens > 0 {
		parts = append(parts, "ctx "+shortTokens(int64(cu.Tokens)))
	}
	if c := m.usage.Cost; c != nil {
		parts = append(parts, fmt.Sprintf("$%.4f", c.Total))
	}
	if r := m.usage.CacheReadTokens; r > 0 {
		parts = append(parts, "cache "+shortTokens(r)+" read")
	}
	if t := m.usage.InputTokens + m.usage.OutputTokens; t > 0 {
		parts = append(parts, shortTokens(m.usage.InputTokens)+" in / "+shortTokens(m.usage.OutputTokens)+" out")
	}
	parts = append(parts, "thinking "+string(m.thinkingLevel()))
	return " " + tuiFaintStyle.Render(truncate(strings.Join(parts, " · "), m.width-2))
}

// gauge draws a percentage as five blocks.
func gauge(pct float64) string {
	n := min(max(int(pct/20+0.5), 0), 5)
	return strings.Repeat("▰", n) + strings.Repeat("▱", 5-n)
}

func (m *tuiModel) thinkingLevel() contract.ThinkingLevel {
	if l := m.agent.Thinking(); l != "" {
		return l
	}
	return contract.ThinkingOff
}

// cycleThinking moves to the model's next supported thinking level (ctrl+t).
func (m *tuiModel) cycleThinking() {
	levels := contract.SupportedThinkingLevels(m.agent.Provider().Info())
	i := slices.Index(levels, m.thinkingLevel())
	m.setThinking(levels[(i+1)%len(levels)])
}

func (m *tuiModel) cmdThinking(args string) tea.Cmd {
	if args == "" {
		m.cycleThinking()
		return nil
	}
	level := contract.ThinkingLevel(strings.ToLower(args))
	if !contract.ValidThinkingLevel(level) {
		m.status = "thinking levels: off, minimal, low, medium, high, xhigh, max"
		return nil
	}
	m.setThinking(level)
	return nil
}

func (m *tuiModel) setThinking(level contract.ThinkingLevel) {
	got, err := m.agent.SetThinking(level)
	switch {
	case errors.Is(err, agent.ErrBusy):
		m.status = "the thinking level can change once the agent is idle"
	case err != nil:
		m.status = err.Error()
	case got != level:
		m.status = fmt.Sprintf("thinking %s (%s is not supported by this model)", got, level)
	default:
		m.status = "thinking " + string(got)
	}
}
