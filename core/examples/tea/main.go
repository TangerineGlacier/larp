// Command tea renders a scripted agent run in a Bubble Tea program: a starting point for
// the TUI workstream, showing how the engine plugs into Bubble Tea through teabridge.
//
//	go run ./examples/tea        # q or ctrl+c quits (and aborts the run)
package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/sreevatsansridhar/larp/core/agent"
	"github.com/sreevatsansridhar/larp/core/contract"
	"github.com/sreevatsansridhar/larp/core/larptest"
	"github.com/sreevatsansridhar/larp/core/teabridge"
)

var (
	userStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#3FA7D6")).Bold(true)
	toolStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFB74D"))
	errorStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#EF5350"))
	statusStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#7a7a7a"))
)

// model renders the transcript of one agent run.
type model struct {
	agent    *agent.Agent
	sub      *teabridge.Sub
	spin     spinner.Model
	view     viewport.Model
	lines    []string // finished transcript lines
	stream   strings.Builder
	status   string
	running  bool
	quitting bool
}

func newModel(a *agent.Agent) *model {
	return &model{
		agent: a, sub: teabridge.Subscribe(a, teabridge.Coalesce(16*time.Millisecond)),
		spin: spinner.New(), view: viewport.New(viewport.WithWidth(80), viewport.WithHeight(20)),
		running: true, status: "starting",
	}
}

func (m *model) Init() tea.Cmd { return tea.Batch(m.sub.Next(), m.spin.Tick) }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if s := msg.String(); s == "q" || s == "ctrl+c" {
			m.quitting = true
			m.agent.Abort()
			m.sub.Close()
			return m, tea.Quit
		}
	case tea.WindowSizeMsg:
		m.view.SetWidth(msg.Width)
		m.view.SetHeight(max(msg.Height-2, 1))
	case teabridge.EventMsg:
		m.apply(msg.Event)
		m.refresh()
		return m, m.sub.Next()
	case teabridge.ClosedMsg:
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		if !m.running {
			cmd = nil
		}
		return m, cmd
	}
	var cmd tea.Cmd
	m.view, cmd = m.view.Update(msg)
	return m, cmd
}

// apply folds one engine event into the transcript.
func (m *model) apply(e contract.Event) {
	switch e := e.(type) {
	case *contract.MessageEnd:
		switch msg := e.Message.(type) {
		case *contract.UserMessage:
			m.lines = append(m.lines, userStyle.Render("you: ")+msg.Content.Text())
		case *contract.AssistantMessage:
			m.stream.Reset()
			if text := msg.Content.Text(); text != "" {
				m.lines = append(m.lines, text)
			}
		}
	case *contract.TextDelta:
		m.stream.WriteString(e.Delta)
		m.status = "writing"
	case *contract.ThinkingDelta:
		m.status = "thinking"
	case *contract.ToolExecutionStart:
		m.status = "running " + e.ToolName
		m.lines = append(m.lines, toolStyle.Render(fmt.Sprintf("→ %s %s", e.ToolName, e.Args)))
	case *contract.ToolExecutionEnd:
		mark := "✓"
		if e.Result.IsError {
			mark = errorStyle.Render("✗")
		}
		m.lines = append(m.lines, toolStyle.Render(fmt.Sprintf("  %s %s", mark, firstLine(e.Result.Content.Text()))))
	case *contract.ErrorEvent:
		m.lines = append(m.lines, errorStyle.Render("error: "+e.Message))
	case *contract.AgentEnd:
		m.running = false
		m.status = fmt.Sprintf("%s · %d turns · %d in / %d out tokens", e.Reason, e.Turns, e.Usage.InputTokens, e.Usage.OutputTokens)
	}
}

func (m *model) refresh() {
	content := strings.Join(m.lines, "\n")
	if m.stream.Len() > 0 {
		content += "\n" + m.stream.String()
	}
	m.view.SetContent(content)
	m.view.GotoBottom()
}

func (m *model) View() tea.View {
	if m.quitting {
		return tea.NewView("")
	}
	status := m.status
	if m.running {
		status = m.spin.View() + " " + status
	}
	return tea.NewView(m.view.View() + "\n" + statusStyle.Render(status+" · q to quit"))
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

func demoProvider() contract.Provider {
	return larptest.NewMockProvider(
		larptest.Turn().Delay(15*time.Millisecond).Chunk(3).Thinking("Plan: look around first.", "sig").
			Text("Let me look at the project.").ToolCall("ls", `{"path":"."}`).Build(),
		larptest.Turn().Delay(15*time.Millisecond).Chunk(3).
			Text("There is no ls tool registered in this demo, so I'll stop here. The engine turned the unknown tool into an error result instead of crashing.").Build(),
	)
}

func main() {
	a, err := agent.New(agent.Options{Provider: demoProvider()})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	m := newModel(a)
	if _, err := a.PromptText(context.Background(), "What's in this project?"); err != nil {
		a.Close()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, runErr := tea.NewProgram(m).Run()
	a.Close()
	if runErr != nil {
		fmt.Fprintln(os.Stderr, runErr)
		os.Exit(1)
	}
}
