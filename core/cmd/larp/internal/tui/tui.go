// Package tui is the larp binary's interactive mode (M7, D-071): a Bubble Tea program over an
// app.Runtime. It renders the agent's event stream (through teabridge) and forwards input; the
// agent, its session, model, credentials and permission layer are the runtime's (D-088, D-089). The
// permission layer's questions come here through teabridge's Approver (CORE-099).
package tui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/atotto/clipboard"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/app"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/teabridge"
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

// tuiState is what the status bar's pill shows.
type tuiState int

const (
	stateReady tuiState = iota
	stateWorking
	stateAborted
	stateError
)

// block is the kind of the last thing appended to the transcript, which decides spacing and labels.
type block int

const (
	blockNone block = iota
	blockUser
	blockAssistant
	blockOther
)

type tuiModel struct {
	ctx   context.Context
	rt    *app.Runtime
	agent *agent.Agent
	sub   *teabridge.Sub
	env   contract.ExecEnv
	done  chan struct{} // closed when the program ends

	// dialogs are the approval questions waiting for an answer; the first one is shown.
	dialogs  []*approvalDialog
	picker   *picker   // the model or provider picker, if open
	keyEntry *keyEntry // the API key prompt, if open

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
	last        block

	width    int
	height   int
	status   string
	state    tuiState
	running  bool
	quitting bool
}

func newTUIModel(ctx context.Context, rt *app.Runtime, initial []string) *tuiModel {
	ti := textinput.New()
	ti.Placeholder = "Ask anything, or /quit to exit..."
	ti.Prompt = "❯ "
	st := ti.Styles()
	st.Focused.Prompt = tuiBrandStyle
	st.Focused.Placeholder = tuiFaintStyle
	st.Blurred.Prompt = tuiFaintStyle
	st.Cursor.Color = colAccent
	ti.SetStyles(st)
	ti.Focus()

	a := rt.Agent()
	m := &tuiModel{
		ctx:         ctx,
		rt:          rt,
		agent:       a,
		sub:         teabridge.Subscribe(a, teabridge.Coalesce(16*time.Millisecond)),
		env:         rt.Env(),
		done:        make(chan struct{}),
		view:        viewport.New(viewport.WithWidth(80), viewport.WithHeight(20)),
		input:       ti,
		spin:        spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(lipgloss.NewStyle().Foreground(colTool))),
		activeTools: make(map[string]int),
		mdLines:     make(map[int]mdLineEntry),
		copyFn:      clipboard.WriteAll,
		md:          newMarkdownRenderer(76),
		pendingMsgs: append([]string(nil), initial...),
		width:       80,
		height:      24,
		status:      "ready",
	}
	m.seedHistory(a.Messages())
	if n := rt.Notice(); n != "" {
		m.appendInfo(n)
	}
	m.refresh()
	return m
}

// Run runs the TUI on rt until the person quits. initial messages are sent in turn, as if typed.
func Run(ctx context.Context, rt *app.Runtime, initial []string) error {
	m := newTUIModel(ctx, rt, initial)
	defer m.close()
	p := tea.NewProgram(m)
	// The agent was built before the program existed: questions from the permission layer and the
	// decision hooks come here from now on.
	rt.Agent().SetApprover(teabridge.NewApprover(p))
	defer rt.Agent().SetApprover(nil)
	_, err := p.Run()
	return err
}

// close stops the event subscription. It may be called more than once.
func (m *tuiModel) close() {
	m.sub.Close()
	select {
	case <-m.done:
	default:
		close(m.done)
	}
}

// quit aborts any run and ends the program.
func (m *tuiModel) quit() tea.Cmd {
	m.quitting = true
	for _, d := range m.dialogs {
		d.reply(contract.ApprovalResponse{Choice: contract.Deny})
	}
	m.dialogs = nil
	m.agent.Abort()
	m.close()
	return tea.Quit
}

func (m *tuiModel) seedHistory(msgs contract.Messages) {
	for _, msg := range msgs {
		switch msg := msg.(type) {
		case *contract.UserMessage:
			if text := msg.Content.Text(); text != "" {
				m.appendUser(text)
			}
		case *contract.AssistantMessage:
			if text := msg.Content.Text(); text != "" {
				m.appendAssistantMarkdown(text)
			}
		case *contract.ToolResultMessage:
			m.startAssistantBlock()
			m.lines = append(m.lines, renderToolEnd(msg.IsError, msg.ToolName+": "+firstLine(msg.Content.Text()), 0, m.width))
		}
	}
}

// Init implements tea.Model: it starts the event wait and sends the first message.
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

// Update implements tea.Model.
func (m *tuiModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.view.SetWidth(msg.Width)
		m.layout()
		m.input.SetWidth(max(msg.Width-8, 10))
		m.picker.setWidth(msg.Width)
		m.keyEntry.setWidth(msg.Width)
		m.md.SetWidth(max(msg.Width-4, 20))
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

	case teabridge.ApprovalRequestMsg:
		m.openApproval(msg)
		return m, nil

	case teabridge.ApprovalEndedMsg:
		why := "approval cancelled"
		if msg.TimedOut {
			why = "approval timed out: denied"
		}
		m.dropApproval(msg.ToolCallID, why)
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
		if msg.String() == "ctrl+c" {
			return m, m.quit()
		}
		if len(m.dialogs) > 0 {
			cmd, _ := m.approvalKey(msg)
			return m, cmd
		}
		if m.keyEntry != nil {
			return m, m.keyEntryKey(msg)
		}
		if m.picker != nil {
			return m, m.pickerKey(msg)
		}
		switch msg.String() {
		case "shift+tab":
			m.cyclePermissionMode()
			return m, nil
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
	if cmd, ok := m.runCommand(text); ok {
		return cmd
	}
	if m.running {
		if _, _, err := m.agent.Steer(m.ctx, contract.Blocks{&contract.TextBlock{Text: text}}); err != nil {
			m.appendError("steer error", err.Error())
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
	expanded, err := m.rt.Expand(m.ctx, text)
	if err != nil {
		m.appendError("skill error", err.Error())
		m.refresh()
		return
	}
	m.running = true
	m.state = stateWorking
	m.status = "starting"
	if _, err := m.agent.PromptText(m.ctx, expanded); err != nil {
		m.running = false
		m.state = stateError
		m.status = "error"
		m.appendError("error", err.Error())
		m.refresh()
	}
}

func (m *tuiModel) apply(e contract.Event) {
	switch e := e.(type) {
	case *contract.AgentStart:
		m.running = true
		m.state = stateWorking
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
		m.startAssistantBlock()
		m.lines = append(m.lines, renderToolStart(e.ToolName, e.Args, m.width))
		m.lines = append(m.lines, renderToolProgress("", m.width))
		m.activeTools[e.ToolCallID] = len(m.lines) - 1
	case *contract.ToolExecutionUpdate:
		if idx, ok := m.activeTools[e.ToolCallID]; ok && idx < len(m.lines) {
			text := e.Update.Chunk
			if text == "" {
				text = e.Update.Message
			}
			if preview := lastNonEmptyLine(text); preview != "" {
				m.lines[idx] = renderToolProgress(preview, m.width)
			}
		}
	case *contract.ToolExecutionEnd:
		summary := renderToolEnd(e.Result.IsError, firstLine(e.Result.Content.Text()), e.DurationMs, m.width)
		if idx, ok := m.activeTools[e.ToolCallID]; ok && idx < len(m.lines) {
			m.lines[idx] = summary
			delete(m.activeTools, e.ToolCallID)
		} else {
			m.lines = append(m.lines, summary)
		}
	case *contract.MessageEnd:
		switch msg := e.Message.(type) {
		case *contract.UserMessage:
			m.appendUser(msg.Content.Text())
		case *contract.AssistantMessage:
			m.stream.Reset()
			if text := msg.Content.Text(); text != "" {
				m.appendAssistantMarkdown(text)
			}
		}
	case *contract.DecisionMade:
		m.showDecision(e)
	case *contract.ApprovalResolved:
		m.dropApproval(e.ToolCallID, "") // answered elsewhere, timed out, or aborted
	case *contract.ProviderRetry:
		m.status = fmt.Sprintf("retrying (%d)", e.Attempt)
	case *contract.CompactionStart:
		m.status = "compacting"
	case *contract.ErrorEvent:
		m.appendError("error", e.Message)
	case *contract.AgentEnd:
		m.running = false
		clear(m.activeTools)
		switch e.Reason {
		case contract.EndAborted:
			m.state = stateAborted
		case contract.EndError:
			m.state = stateError
		default:
			m.state = stateReady
		}
		m.status = fmt.Sprintf("%s · %d turns · %s in / %s out", e.Reason, e.Turns, shortTokens(e.Usage.InputTokens), shortTokens(e.Usage.OutputTokens))
		if len(m.pendingMsgs) > 0 && e.Reason == contract.EndCompleted {
			next := m.pendingMsgs[0]
			m.pendingMsgs = m.pendingMsgs[1:]
			m.sendPrompt(next)
		}
	}
}

// gap separates a new block from the one before it.
func (m *tuiModel) gap() {
	if len(m.lines) > 0 {
		m.lines = append(m.lines, "")
	}
}

func (m *tuiModel) appendUser(text string) {
	m.gap()
	m.lines = append(m.lines, renderUser(text, m.width))
	m.last = blockUser
}

// startAssistantBlock labels the reply the first time something of it (text or a tool call) appears.
func (m *tuiModel) startAssistantBlock() {
	if m.last == blockAssistant {
		return
	}
	m.gap()
	m.lines = append(m.lines, assistantLabel())
	m.last = blockAssistant
}

func (m *tuiModel) appendError(label, msg string) {
	m.gap()
	m.lines = append(m.lines, renderError(label, msg))
	m.last = blockOther
}

// appendInfo adds a note from larp itself (command results, hints).
func (m *tuiModel) appendInfo(text string) {
	m.gap()
	m.lines = append(m.lines, renderInfo(text, m.width))
	m.last = blockOther
}

func (m *tuiModel) appendAssistantMarkdown(text string) {
	m.startAssistantBlock()
	if !m.afterLabel() {
		m.lines = append(m.lines, "") // text after this reply's tool calls
	}
	base := len(m.codeBlocks) + 1
	rendered, blocks := m.md.RenderWithBlocks(text, base)
	m.mdLines[len(m.lines)] = mdLineEntry{raw: text, baseIndex: base}
	m.codeBlocks = append(m.codeBlocks, blocks...)
	m.lines = append(m.lines, rendered)
}

// afterLabel reports whether the transcript ends with the assistant label.
func (m *tuiModel) afterLabel() bool {
	return len(m.lines) > 0 && m.lines[len(m.lines)-1] == assistantLabel()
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
		// Laid out as appendAssistantMarkdown will lay out the finished message.
		var head []string
		switch {
		case m.last != blockAssistant:
			if content != "" {
				head = append(head, "")
			}
			head = append(head, assistantLabel())
		case !m.afterLabel():
			head = append(head, "")
		}
		rendered, _ := m.md.RenderWithBlocks(m.stream.String(), len(m.codeBlocks)+1)
		if content != "" {
			content += "\n"
		}
		content += strings.Join(append(head, rendered), "\n")
	}
	m.view.SetContent(content)
	m.view.GotoBottom()
}

// bottom renders what sits between the transcript and the status bar: the approval question, the
// API key prompt, or the input.
func (m *tuiModel) bottom() string {
	switch {
	case len(m.dialogs) > 0:
		return m.approvalView()
	case m.keyEntry != nil:
		return m.keyEntry.view(m.width)
	}
	frame := tuiInputFrame.Width(max(m.width, 12))
	if m.running {
		frame = frame.BorderForeground(colFaint)
	}
	return frame.Render(m.input.View())
}

// layout gives the transcript (or the picker) the rows the header, the bottom and the status bar
// leave.
func (m *tuiModel) layout() {
	h := max(m.height-2-lipgloss.Height(m.bottom()), 1)
	if h != m.view.Height() {
		m.view.SetHeight(h)
		m.view.GotoBottom()
	}
	m.picker.setHeight(h)
}

// View implements tea.Model.
func (m *tuiModel) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	var hints string
	switch {
	case len(m.dialogs) > 0:
		hints = m.approvalHints()
	case m.keyEntry != nil:
		hints = keyHints("enter", "save", "esc", "cancel")
	case m.picker != nil:
		hints = keyHints("↑↓", "move", "enter", "select", "esc", "close")
	case m.running:
		hints = keyHints("enter", "steer", "esc", "abort", "⇧tab", "permissions")
	default:
		hints = keyHints("enter", "send", "/help", "commands", "⇧tab", "permissions")
	}
	status := m.status
	if m.running {
		status = m.spin.View() + " " + status
	}
	label, color := m.pill()
	body := m.view.View()
	if m.picker != nil {
		body = m.picker.view()
	}
	m.layout()
	return tea.NewView(strings.Join([]string{
		m.header(),
		body,
		m.bottom(),
		statusBar(label, color, status, hints, m.width),
	}, "\n"))
}

func (m *tuiModel) pill() (string, color.Color) {
	switch {
	case len(m.dialogs) > 0:
		return "APPROVE?", colTool
	case m.running:
		return "WORKING", colTool
	case m.state == stateAborted:
		return "ABORTED", colErr
	case m.state == stateError:
		return "ERROR", colErr
	}
	return "READY", colOK
}

// header shows the brand, the model and the working directory.
func (m *tuiModel) header() string {
	var parts []string
	if p := m.agent.Provider(); p != nil {
		info := p.Info()
		parts = append(parts, info.Provider+"/"+info.ID)
	}
	if m.rt != nil {
		parts = append(parts, "permissions: "+string(m.rt.PermissionMode()))
	}
	if m.env != nil {
		cwd := m.env.CWD()
		if home, err := os.UserHomeDir(); err == nil && home != "" && strings.HasPrefix(cwd, home) {
			cwd = "~" + strings.TrimPrefix(cwd, home)
		}
		parts = append(parts, cwd)
	}
	brand := " " + tuiBrandStyle.Render("◆ larp")
	if len(parts) == 0 {
		return brand
	}
	return brand + "  " + tuiStatusStyle.Render(truncate(strings.Join(parts, " · "), m.width-lipgloss.Width(brand)-3))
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
