package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/TangerineGlacier/larp/core/agent"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

// busy reports a session command refused because the agent is working.
func (m *tuiModel) busy(err error) bool {
	if errors.Is(err, agent.ErrBusy) || (err == nil && m.running) {
		m.fail("sessions can change once the agent is idle (esc aborts)")
		return true
	}
	return false
}

func (m *tuiModel) cmdNew(string) tea.Cmd {
	if m.busy(nil) {
		return nil
	}
	if err := m.rt.NewSession(m.ctx); err != nil {
		if !m.busy(err) {
			m.appendError("new", err.Error())
		}
		return nil
	}
	cmd := m.switched("")
	m.appendInfo("New session.")
	m.refresh()
	return cmd
}

func (m *tuiModel) cmdResume(args string) tea.Cmd {
	if m.busy(nil) {
		return nil
	}
	if args != "" {
		return m.resume(args)
	}
	m.openSessionPicker(false)
	return nil
}

// openSessionPicker lists the directory's sessions to resume. atStart (larp --resume) leaves out
// the current session while nothing has been said in it: it is the one larp has just opened.
func (m *tuiModel) openSessionPicker(atStart bool) {
	list, err := m.rt.Sessions(m.ctx)
	if err != nil {
		m.appendError("resume", err.Error())
		return
	}
	cur := m.rt.Session().Header().ID
	now := time.Now()
	var items []pickItem
	for _, s := range list {
		if (s.ID != cur || atStart) && s.MessageCount == 0 && s.Name == "" && s.ParentSession == "" {
			continue // opened and left without a word: nothing to resume
		}
		label := s.Name
		if label == "" {
			label = oneLine(s.FirstUserText)
		}
		if label == "" {
			label = "(empty)"
		}
		detail := fmt.Sprintf("%s · %s", ago(now, time.UnixMilli(s.UpdatedAt)), plural(s.MessageCount, "message"))
		if s.ParentSession != "" {
			detail += " · fork"
		}
		items = append(items, pickItem{value: s.ID, label: truncate(label, 60), detail: detail + " · " + shortID(s.ID), ready: true, current: s.ID == cur})
	}
	if len(items) == 0 {
		m.fail("no earlier sessions in this directory yet")
		return
	}
	m.picker = newPicker(pickSession, "Resume a session", items, m.width, m.view.Height())
	m.layout()
}

// resume switches to the session with this ID (or ID prefix).
func (m *tuiModel) resume(id string) tea.Cmd {
	if list, err := m.rt.Sessions(m.ctx); err == nil {
		var matches []string
		for _, s := range list {
			if s.ID == id {
				matches = []string{s.ID}
				break
			}
			if strings.HasPrefix(s.ID, id) {
				matches = append(matches, s.ID)
			}
		}
		switch len(matches) {
		case 0:
			m.fail("no session " + id + " in this directory (/resume lists them)")
			return nil
		case 1:
			id = matches[0]
		default:
			m.status = fmt.Sprintf("%q matches %d sessions; type more of the ID", id, len(matches))
			return nil
		}
	}
	if id == m.rt.Session().Header().ID {
		m.status = "already in this session"
		return nil
	}
	if err := m.rt.ResumeSession(m.ctx, id); err != nil {
		if !m.busy(err) {
			m.appendError("resume", err.Error())
		}
		return nil
	}
	cmd := m.switched("")
	m.status = "resumed " + shortID(id)
	return cmd
}

func (m *tuiModel) cmdFork(string) tea.Cmd {
	if m.busy(nil) {
		return nil
	}
	points := m.rt.ForkPoints()
	if len(points) == 0 {
		m.fail("nothing to fork from yet")
		return nil
	}
	var items []pickItem
	for i := len(points) - 1; i >= 0; i-- { // the latest first
		p := points[i]
		items = append(items, pickItem{value: p.EntryID, label: truncate(oneLine(p.Text), 70), detail: fmt.Sprintf("message %d", i+1), ready: true})
	}
	m.picker = newPicker(pickFork, "Fork from a message (it comes back in the editor)", items, m.width, m.view.Height())
	m.layout()
	return nil
}

// fork branches a new session before the user message entryID.
func (m *tuiModel) fork(entryID string) tea.Cmd {
	text, err := m.rt.Fork(m.ctx, entryID)
	if err != nil {
		if !m.busy(err) {
			m.appendError("fork", err.Error())
		}
		return nil
	}
	cmd := m.switched(text)
	m.appendInfo("Forked into a new session; edit the message and press enter to send it.")
	m.refresh()
	return cmd
}

func (m *tuiModel) cmdName(args string) tea.Cmd {
	if args == "" {
		if name := m.rt.SessionName(); name != "" {
			m.status = "session name: " + name
		} else {
			m.fail("usage: /name <text>")
		}
		return nil
	}
	if err := m.rt.SetSessionName(m.ctx, args); err != nil {
		m.appendError("name", err.Error())
		return nil
	}
	m.status = "session named " + args
	return nil
}

// switched follows a session switch: the transcript, the subscription and the stats now belong to
// the runtime's new agent. prefill goes in the editor.
func (m *tuiModel) switched(prefill string) tea.Cmd {
	m.sub.Close()
	m.gen++
	m.agent = m.rt.Agent()
	if m.approver != nil {
		m.agent.SetApprover(m.approver) // the new agent asks here too, or every question is denied
	}
	m.sub = teabridge.Subscribe(m.agent, teabridge.Coalesce(16*time.Millisecond))

	m.blocks, m.codeBlocks = nil, nil
	clear(m.activeTools)
	clear(m.toolArgs)
	clear(m.toolOut)
	clear(m.children)
	m.stream.Reset()
	m.think.reset()
	m.last, m.state, m.phase = blockNone, stateReady, ""
	m.chatted = false
	m.steering, m.followUp = 0, 0
	m.editor.history, m.editor.histAt = nil, 0
	m.seedHistory(m.agent.Messages())
	if n := m.rt.Notice(); n != "" {
		m.appendInfo(n)
	}
	m.editor.setValue(prefill)
	m.refreshStats()
	m.refresh()
	m.view.GotoBottom()
	return m.next()
}

// ago says how long ago t was, coarsely.
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}

func shortID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
