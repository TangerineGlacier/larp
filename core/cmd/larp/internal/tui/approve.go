package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TangerineGlacier/larp/core/approval"
)

// approvalMsg delivers a question from the approval gate.
type approvalMsg struct{ p *approval.Pending }

// approvalPreviewLines caps the preview shown in the question.
const approvalPreviewLines = 12

// waitApproval waits for the gate's next question. It returns nil when the runtime asks nothing.
func (m *tuiModel) waitApproval() tea.Cmd {
	if m.approvals == nil {
		return nil
	}
	reqs, done := m.approvals.Requests(), m.done
	return func() tea.Msg {
		select {
		case p := <-reqs:
			return approvalMsg{p}
		case <-done:
			return nil
		}
	}
}

// showApproval puts a question on screen and waits for the next one.
func (m *tuiModel) showApproval(p *approval.Pending) tea.Cmd {
	if p.Expired() {
		return m.waitApproval()
	}
	m.pending = p
	m.status = "waiting for your approval"
	m.layout()
	return m.waitApproval()
}

// approvalKey answers the open question.
func (m *tuiModel) approvalKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.pending
	var ans approval.Answer
	var note string
	switch msg.String() {
	case "y", "Y", "enter":
		ans, note = approval.Answer{Decision: approval.Allow}, "allowed"
	case "a", "A":
		ans, note = approval.Answer{Decision: approval.AllowTool}, fmt.Sprintf("allowed %s for this session", p.Call.ToolName)
	case "n", "N", "esc":
		ans, note = approval.Answer{Decision: approval.Deny}, "denied: type your instructions"
	case "shift+tab":
		m.cycleApprovalMode()
		if !approval.Needs(m.rt.ApprovalMode(), p.Assessment) {
			ans, note = approval.Answer{Decision: approval.Allow}, "allowed (approval mode "+string(m.rt.ApprovalMode())+")"
			break
		}
		return nil
	default:
		return nil
	}
	p.Respond(ans)
	m.pending = nil
	m.status = p.Call.ToolName + " " + note
	m.layout()
	return nil
}

// renderApproval renders the open question: what the call does, why it asks, a preview, and the
// keys.
func (m *tuiModel) renderApproval() string {
	p := m.pending
	border := colTool
	risk := tuiToolStyle
	if p.Risk == approval.RiskDestructive {
		border, risk = colErr, tuiErrorStyle
	}
	width := max(m.width, 20)
	inner := width - 4
	head := risk.Bold(true).Render("Allow "+p.Call.ToolName+"?") + "  " + tuiStatusStyle.Render(truncate(p.Summary, inner-lipgloss.Width(p.Call.ToolName)-10))
	lines := []string{head}
	if p.Reason != "" {
		lines = append(lines, risk.Render(p.Risk.String()+": "+p.Reason))
	}
	if p.Preview != "" {
		pv := strings.Split(p.Preview, "\n")
		more := 0
		if len(pv) > approvalPreviewLines {
			more = len(pv) - approvalPreviewLines
			pv = pv[:approvalPreviewLines]
		}
		for _, l := range pv {
			l = truncate(strings.ReplaceAll(l, "\t", "    "), inner)
			switch {
			case strings.HasPrefix(l, "+ "):
				lines = append(lines, tuiOkStyle.Render(l))
			case strings.HasPrefix(l, "- "):
				lines = append(lines, tuiErrorStyle.Render(l))
			default:
				lines = append(lines, tuiFaintStyle.Render(l))
			}
		}
		if more > 0 {
			lines = append(lines, tuiFaintStyle.Render(fmt.Sprintf("… %d more lines", more)))
		}
	}
	lines = append(lines, keyHints("y", "yes", "a", "always allow "+p.Call.ToolName, "n", "no", "⇧tab", "mode: "+string(m.rt.ApprovalMode())))
	return tuiInputFrame.BorderForeground(border).Width(width).Render(strings.Join(lines, "\n"))
}
