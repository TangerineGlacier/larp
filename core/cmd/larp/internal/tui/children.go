package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/subagent"
)

// Subagents and background jobs (TUI-023): a running subagent call shows a line per child (its
// state, turns, tokens and last tool); /children lists the session's children and opens one's
// transcript read-only; /jobs lists the background jobs, shows one's output, and kills one (after
// asking).

// childStatus reads a subagent's status update; false for any other update.
func childStatus(u contract.ToolUpdate) (subagent.Status, bool) {
	if u.Kind != contract.UpdateDetails {
		return subagent.Status{}, false
	}
	var su subagent.StatusUpdate
	if json.Unmarshal(u.Details, &su) != nil || su.Child.Tag == "" {
		return subagent.Status{}, false
	}
	return su.Child, true
}

// renderChildren draws a running subagent call's children, one line each.
func renderChildren(children []subagent.Status, width int) string {
	out := make([]string, len(children))
	for i, c := range children {
		lead := "    "
		if i == 0 {
			lead = tuiFaintStyle.Render("  ⎿ ")
		}
		mark := tuiToolStyle.Render("◌")
		switch c.State {
		case "done":
			mark = tuiOkStyle.Render("✓")
		case "failed":
			mark = tuiErrorStyle.Render("✗")
		}
		parts := []string{c.State}
		if c.Turns > 0 {
			parts = append(parts, plural(c.Turns, "turn"))
		}
		if c.Tokens > 0 {
			parts = append(parts, shortTokens(c.Tokens)+" tokens")
		}
		if c.LastTool != "" && c.State == "running" {
			parts = append(parts, c.LastTool)
		}
		line := lead + mark + " " + tuiToolName.Render(c.Tag) + " " + tuiStatusStyle.Render(c.Task) +
			tuiFaintStyle.Render(" · "+strings.Join(parts, " · "))
		out[i] = ansi.Truncate(line, max(width-1, 8), "…")
	}
	return strings.Join(out, "\n")
}

// updateChild records a child's status and redraws its call's progress block.
func (m *tuiModel) updateChild(callID string, st subagent.Status) {
	list := m.children[callID]
	if i := slices.IndexFunc(list, func(c subagent.Status) bool { return c.Index == st.Index }); i >= 0 {
		list[i] = st
	} else {
		list = append(list, st)
		slices.SortFunc(list, func(a, b subagent.Status) int { return a.Index - b.Index })
	}
	m.children[callID] = list
	if b, ok := m.activeTools[callID]; ok {
		shown := slices.Clone(list)
		b.set(func(w int) string { return renderChildren(shown, w) })
	}
}

// ---- /children ----

func (m *tuiModel) cmdChildren(string) tea.Cmd {
	if m.running {
		m.fail("subagents can be opened once the agent is idle (esc aborts)")
		return nil
	}
	kids := m.rt.Children()
	if len(kids) == 0 {
		m.fail("no subagents ran in this session yet")
		return nil
	}
	var items []pickItem
	for i := len(kids) - 1; i >= 0; i-- { // the latest first
		c := kids[i]
		parts := []string{c.EndReason}
		if c.Error != "" {
			parts[0] = "failed"
		}
		parts = append(parts, plural(c.ToolCalls, "tool call"))
		if t := c.Usage.InputTokens + c.Usage.OutputTokens; t > 0 {
			parts = append(parts, shortTokens(t)+" tokens")
		}
		if c.DurationMs > 0 {
			parts = append(parts, (time.Duration(c.DurationMs) * time.Millisecond).Round(100*time.Millisecond).String())
		}
		if c.Session == "" {
			parts = append(parts, "not saved")
		}
		items = append(items, pickItem{value: c.Session, label: c.Agent + ": " + truncate(c.Task, 60), detail: strings.Join(parts, " · "), ready: c.Session != ""})
	}
	m.picker = newPicker(pickChild, "Subagents of this session (enter opens one's transcript)", items, m.width, m.view.Height())
	m.layout()
	return nil
}

// openChild shows a child's transcript, read only, until esc.
func (m *tuiModel) openChild(id, title string) {
	if id == "" {
		m.fail("that subagent's session was not saved")
		return
	}
	msgs, err := m.rt.ChildMessages(m.ctx, id)
	if err != nil {
		m.appendError("children", err.Error())
		m.refresh()
		return
	}
	m.enterViewer("Subagent " + title)
	m.seedHistory(msgs)
	m.refresh()
	m.view.SetYOffset(0)
}

// ---- /jobs ----

func (m *tuiModel) cmdJobs(string) tea.Cmd {
	if m.running {
		m.fail("jobs can be opened once the agent is idle (esc aborts)")
		return nil
	}
	jobs := m.rt.Jobs()
	if len(jobs) == 0 {
		m.fail("no background jobs in this session")
		return nil
	}
	var items []pickItem
	for i := len(jobs) - 1; i >= 0; i-- {
		j := jobs[i]
		label := "#" + strconv.Itoa(j.ID) + " " + j.Command
		if j.Name != "" {
			label = "#" + strconv.Itoa(j.ID) + " " + j.Name + ": " + j.Command
		}
		items = append(items, pickItem{value: strconv.Itoa(j.ID), label: truncate(label, 70), detail: j.Summary, ready: true, current: j.State == "running"})
	}
	m.picker = newPicker(pickJob, "Background jobs (enter shows the output · ctrl+x kills)", items, m.width, m.view.Height())
	m.layout()
	return nil
}

// openJob shows a job's output, read only, until esc.
func (m *tuiModel) openJob(id int) {
	out, err := m.rt.JobOutput(id)
	if err != nil {
		m.fail(err.Error())
		return
	}
	m.enterViewer(fmt.Sprintf("Background job #%d", id))
	text := strings.TrimSpace(out)
	if text == "" {
		text = "(no output yet)"
	}
	m.add(kindPlain, func(w int) string {
		var lines []string
		for _, l := range strings.Split(text, "\n") {
			lines = append(lines, "  "+tuiStatusStyle.Render(ansi.Truncate(expandTabs(l), max(w-3, 8), "…")))
		}
		return strings.Join(lines, "\n")
	})
	m.refresh()
}

// askKillJob asks before killing a job (ctrl+x in /jobs).
func (m *tuiModel) askKillJob(id int) {
	m.confirm = &confirm{
		question: fmt.Sprintf("Kill background job #%d?", id),
		yes: func() {
			if err := m.rt.KillJob(m.ctx, id); err != nil {
				m.fail(err.Error())
				return
			}
			m.appendInfo(fmt.Sprintf("Killed background job #%d.", id))
			m.refresh()
		},
	}
	m.layout()
}

// ---- a read-only view of another transcript ----

// viewer is the transcript put aside while another (a child's, a job's output) is shown.
type viewer struct {
	title      string
	blocks     []*block
	codeBlocks []codeBlock
	last       lastKind
	chatted    bool
	offset     int
}

// enterViewer puts the transcript aside for a read-only view.
func (m *tuiModel) enterViewer(title string) {
	m.viewing = &viewer{title: title, blocks: m.blocks, codeBlocks: m.codeBlocks, last: m.last, chatted: m.chatted, offset: m.view.YOffset()}
	m.blocks, m.codeBlocks, m.last = nil, nil, blockNone
	m.chatted = true // no start screen in a viewer
	m.layout()
}

// leaveViewer brings the transcript back.
func (m *tuiModel) leaveViewer() {
	v := m.viewing
	m.viewing = nil
	m.blocks, m.codeBlocks, m.last, m.chatted = v.blocks, v.codeBlocks, v.last, v.chatted
	m.layout()
	m.refresh()
	m.view.SetYOffset(v.offset)
}

// viewerKey handles keys while a viewer is open: esc closes it, the rest scroll.
func (m *tuiModel) viewerKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		m.leaveViewer()
	case "up", "k":
		m.view.SetYOffset(m.view.YOffset() - 1)
	case "down", "j":
		m.view.SetYOffset(m.view.YOffset() + 1)
	case "home", "g":
		m.view.SetYOffset(0)
	case "end", "G":
		m.view.GotoBottom()
	case "ctrl+o":
		m.toggleLatest()
	default:
		m.view, _ = m.view.Update(msg)
	}
	return nil
}

// viewerBar is what replaces the editor while a viewer is open.
func (m *tuiModel) viewerBar() string {
	line := " " + tuiBrandStyle.Render("◆ "+m.viewing.title) + tuiStatusStyle.Render("  read only · esc returns · ↑↓ pgup pgdn scroll · ^o expand")
	return lipgloss.NewStyle().MaxWidth(max(m.width, 1)).Render(line)
}

// ---- a yes/no question ----

// confirm is a yes/no question in place of the editor; y runs yes, anything else cancels.
type confirm struct {
	question string
	yes      func()
}

func (m *tuiModel) confirmKey(msg tea.KeyPressMsg) tea.Cmd {
	c := m.confirm
	m.confirm = nil
	m.layout()
	if msg.String() == "y" {
		c.yes()
	} else {
		m.status = "cancelled"
	}
	return nil
}

func (m *tuiModel) confirmBar() string {
	return tuiInputFrame.Width(max(m.width, 12)).Render(tuiToolName.Render(m.confirm.question) + tuiStatusStyle.Render("  y yes · any other key no"))
}
