package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/prompt"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

var (
	tuiUserStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#3FA7D6")).Bold(true)
	tuiToolStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB74D"))
	tuiErrorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#EF5350"))
	tuiStatusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#7A7A7A"))
	tuiOkStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#81C784"))
)

type mdLineEntry struct {
	raw       string
	baseIndex int
}

type clipboardCopiedMsg struct {
	index int
	lines int
	err   error
}

type tuiModel struct {
	ctx    context.Context
	agent  *agent.Agent
	sub    *teabridge.Sub
	skills []prompt.Skill
	env    contract.ExecEnv

	view  viewport.Model
	input textinput.Model
	spin  spinner.Model

	lines       []string
	mdLines     map[int]mdLineEntry // line index -> raw markdown for resize re-wrapping
	codeBlocks  []codeBlock
	copyFn      func(string) error
	stream      strings.Builder
	activeTools map[string]int
	pendingMsgs []string
	md          *markdownRenderer

	status   string
	running  bool
	quitting bool
}

func newTUIModel(ctx context.Context, a *agent.Agent, skills []prompt.Skill, env contract.ExecEnv, initial []string) *tuiModel {
	ti := textinput.New()
	ti.Placeholder = "Ask anything, or /quit to exit..."
	ti.Focus()
	ti.Prompt = "> "

	m := &tuiModel{
		ctx:         ctx,
		agent:       a,
		sub:         teabridge.Subscribe(a, teabridge.Coalesce(16*time.Millisecond)),
		skills:      skills,
		env:         env,
		view:        viewport.New(viewport.WithWidth(80), viewport.WithHeight(20)),
		input:       ti,
		spin:        spinner.New(),
		activeTools: make(map[string]int),
		mdLines:     make(map[int]mdLineEntry),
		copyFn:      clipboard.WriteAll,
		md:          newMarkdownRenderer(78),
		pendingMsgs: append([]string(nil), initial...),
		status:      "ready",
	}
	m.seedHistory(a.Messages())
	m.refresh()
	return m
}

func runTUI(ctx context.Context, a *agent.Agent, skills []prompt.Skill, env contract.ExecEnv, initial []string) error {
	m := newTUIModel(ctx, a, skills, env, initial)
	defer m.sub.Close()
	_, err := tea.NewProgram(m).Run()
	return err
}

func (m *tuiModel) seedHistory(msgs contract.Messages) {
	for _, msg := range msgs {
		switch msg := msg.(type) {
		case *contract.UserMessage:
			if text := msg.Content.Text(); text != "" {
				m.lines = append(m.lines, tuiUserStyle.Render("User: ")+text)
			}
		case *contract.AssistantMessage:
			if text := msg.Content.Text(); text != "" {
				m.appendAssistantMarkdown(text)
			}
		case *contract.ToolResultMessage:
			mark := tuiOkStyle.Render("✓")
			if msg.IsError {
				mark = tuiErrorStyle.Render("✗")
			}
			m.lines = append(m.lines, tuiToolStyle.Render(fmt.Sprintf("  %s %s: %s", mark, msg.ToolName, firstLine(msg.Content.Text()))))
		}
	}
}

func (m *tuiModel) Init() tea.Cmd {
	cmds := []tea.Cmd{m.sub.Next(), textinput.Blink}
	if len(m.pendingMsgs) > 0 {
		msg := m.pendingMsgs[0]
		m.pendingMsgs = m.pendingMsgs[1:]
		m.sendPrompt(msg)
		cmds = append(cmds, m.spin.Tick)
	}
	return tea.Batch(cmds...)
}

func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.view.SetWidth(msg.Width)
		m.view.SetHeight(max(msg.Height-3, 1))
		m.input.SetWidth(max(msg.Width-4, 10))
		m.md.SetWidth(max(msg.Width-2, 20))
		for idx, entry := range m.mdLines {
			if idx < len(m.lines) {
				rendered, _ := m.md.RenderWithBlocks(entry.raw, entry.baseIndex)
				m.lines[idx] = rendered
			}
		}
		m.refresh()
		return m, nil

	case clipboardCopiedMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("copied code #%d via terminal (system clipboard: %v)", msg.index, msg.err)
		} else {
			m.status = fmt.Sprintf("copied code #%d (%d lines)", msg.index, msg.lines)
		}
		return m, nil

	case teabridge.EventMsg:
		wasRunning := m.running
		m.apply(msg.Event)
		m.refresh()
		cmds := []tea.Cmd{m.sub.Next()}
		if !wasRunning && m.running {
			cmds = append(cmds, m.spin.Tick)
		}
		return m, tea.Batch(cmds...)

	case teabridge.ClosedMsg:
		m.running = false
		return m, nil

	case spinner.TickMsg:
		if !m.running {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c":
			m.quitting = true
			m.agent.Abort()
			m.sub.Close()
			return m, tea.Quit
		case "esc":
			if m.running {
				m.agent.Abort()
				m.status = "aborting..."
			}
			return m, nil
		case "ctrl+y":
			return m, m.copyCodeBlock(0)
		case "enter":
			return m, m.handleSubmit()
		case "pgup", "pgdown", "up", "down":
			var cmd tea.Cmd
			m.view, cmd = m.view.Update(msg)
			return m, cmd
		}
	}

	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *tuiModel) handleSubmit() tea.Cmd {
	text := strings.TrimSpace(m.input.Value())
	if text == "" {
		return nil
	}
	m.input.SetValue("")
	if text == "/quit" || text == "/exit" {
		m.quitting = true
		m.agent.Abort()
		m.sub.Close()
		return tea.Quit
	}
	if text == "/copy" || strings.HasPrefix(text, "/copy ") {
		idx := 0
		if rest := strings.TrimSpace(strings.TrimPrefix(text, "/copy")); rest != "" {
			n, err := strconv.Atoi(rest)
			if err != nil || n < 1 {
				m.status = "usage: /copy [block-number]"
				return nil
			}
			idx = n
		}
		return m.copyCodeBlock(idx)
	}
	if m.running {
		if _, _, err := m.agent.Steer(m.ctx, contract.Blocks{&contract.TextBlock{Text: text}}); err != nil {
			m.lines = append(m.lines, tuiErrorStyle.Render("steer error: "+err.Error()))
			m.refresh()
		}
		return nil
	}
	m.sendPrompt(text)
	if m.running {
		return m.spin.Tick
	}
	return nil
}

func (m *tuiModel) sendPrompt(text string) {
	expanded, _, err := prompt.ExpandSkillCommand(m.ctx, text, m.skills, m.env)
	if err != nil {
		m.lines = append(m.lines, tuiErrorStyle.Render("skill error: "+err.Error()))
		m.refresh()
		return
	}
	m.running = true
	m.status = "starting"
	if _, err := m.agent.PromptText(m.ctx, expanded); err != nil {
		m.running = false
		m.status = "error"
		m.lines = append(m.lines, tuiErrorStyle.Render("error: "+err.Error()))
		m.refresh()
	}
}

func (m *tuiModel) apply(e contract.Event) {
	switch e := e.(type) {
	case *contract.AgentStart:
		m.running = true
		m.status = "starting"
	case *contract.TurnStart:
		m.status = fmt.Sprintf("turn %d", e.Turn)
	case *contract.ThinkingDelta:
		m.status = "thinking"
	case *contract.TextDelta:
		m.stream.WriteString(e.Delta)
		m.status = "writing"
	case *contract.ToolExecutionStart:
		m.status = "running " + e.ToolName
		m.lines = append(m.lines, tuiToolStyle.Render(fmt.Sprintf("→ %s %s", e.ToolName, e.Args)))
		m.lines = append(m.lines, tuiStatusStyle.Render("  …"))
		m.activeTools[e.ToolCallID] = len(m.lines) - 1
	case *contract.ToolExecutionUpdate:
		if idx, ok := m.activeTools[e.ToolCallID]; ok && idx < len(m.lines) {
			text := e.Update.Chunk
			if text == "" {
				text = e.Update.Message
			}
			if preview := lastNonEmptyLine(text); preview != "" {
				m.lines[idx] = tuiStatusStyle.Render("  … " + preview)
			}
		}
	case *contract.ToolExecutionEnd:
		mark := tuiOkStyle.Render("✓")
		if e.Result.IsError {
			mark = tuiErrorStyle.Render("✗")
		}
		summary := tuiToolStyle.Render(fmt.Sprintf("  %s %s (%dms)", mark, firstLine(e.Result.Content.Text()), e.DurationMs))
		if idx, ok := m.activeTools[e.ToolCallID]; ok && idx < len(m.lines) {
			m.lines[idx] = summary
			delete(m.activeTools, e.ToolCallID)
		} else {
			m.lines = append(m.lines, summary)
		}
	case *contract.MessageEnd:
		switch msg := e.Message.(type) {
		case *contract.UserMessage:
			m.lines = append(m.lines, tuiUserStyle.Render("User: ")+msg.Content.Text())
		case *contract.AssistantMessage:
			m.stream.Reset()
			if text := msg.Content.Text(); text != "" {
				m.appendAssistantMarkdown(text)
			}
		}
	case *contract.ProviderRetry:
		m.status = fmt.Sprintf("retrying (%d)", e.Attempt)
	case *contract.CompactionStart:
		m.status = "compacting"
	case *contract.ErrorEvent:
		m.lines = append(m.lines, tuiErrorStyle.Render("error: "+e.Message))
	case *contract.AgentEnd:
		m.running = false
		clear(m.activeTools)
		m.status = fmt.Sprintf("%s · %d turns · %d in / %d out", e.Reason, e.Turns, e.Usage.InputTokens, e.Usage.OutputTokens)
		if len(m.pendingMsgs) > 0 && e.Reason == contract.EndCompleted {
			next := m.pendingMsgs[0]
			m.pendingMsgs = m.pendingMsgs[1:]
			m.sendPrompt(next)
		}
	}
}

func (m *tuiModel) appendAssistantMarkdown(text string) {
	base := len(m.codeBlocks) + 1
	rendered, blocks := m.md.RenderWithBlocks(text, base)
	m.mdLines[len(m.lines)] = mdLineEntry{raw: text, baseIndex: base}
	m.codeBlocks = append(m.codeBlocks, blocks...)
	m.lines = append(m.lines, rendered)
}

func (m *tuiModel) copyCodeBlock(index int) tea.Cmd {
	all := m.codeBlocks
	if m.stream.Len() > 0 {
		_, streaming := splitFencedCodeBlocks(m.stream.String())
		if len(streaming) > 0 {
			all = append(append([]codeBlock(nil), all...), streaming...)
		}
	}
	if len(all) == 0 {
		m.status = "no code blocks to copy"
		return nil
	}
	if index == 0 {
		index = len(all)
	}
	if index < 1 || index > len(all) {
		m.status = fmt.Sprintf("code block #%d not found (1..%d)", index, len(all))
		return nil
	}
	code := all[index-1].code
	lineCount := strings.Count(code, "\n") + 1
	copyFn := m.copyFn
	sysCmd := func() tea.Msg {
		var err error
		if copyFn != nil {
			err = copyFn(code)
		}
		return clipboardCopiedMsg{index: index, lines: lineCount, err: err}
	}
	return tea.Batch(tea.SetClipboard(code), sysCmd)
}

func (m *tuiModel) refresh() {
	content := strings.Join(m.lines, "\n")
	if m.stream.Len() > 0 {
		if content != "" {
			content += "\n"
		}
		rendered, _ := m.md.RenderWithBlocks(m.stream.String(), len(m.codeBlocks)+1)
		content += rendered
	}
	m.view.SetContent(content)
	m.view.GotoBottom()
}

func (m *tuiModel) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	status := m.status
	hint := "enter: send · /quit or ctrl+c: quit"
	if m.running {
		status = m.spin.View() + " " + status
		hint = "enter: steer · esc: abort · ctrl+c: quit"
	}
	return tea.NewView(m.view.View() + "\n" + m.input.View() + "\n" + tuiStatusStyle.Render(status+" · "+hint))
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func lastNonEmptyLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}
