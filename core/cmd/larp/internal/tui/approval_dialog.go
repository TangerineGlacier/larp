package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/teabridge"
)

// approvalDialog is the question a hook asked about one tool call (CORE-099). While one is open
// it takes the place of the input: the user answers it with allow once, allow always or deny,
// and a denial can carry a note for the model.
type approvalDialog struct {
	req    contract.ApprovalRequest
	reply  func(contract.ApprovalResponse)
	offers []contract.ApprovalChoice
	sel    int
	// noting is set while the user types the note that goes with a denial.
	noting bool
	note   textinput.Model
	// choosing is set while the user picks how wide "allow always" is (TUI-013).
	choosing bool
	scopes   []scope
	scopeSel int
	save     bool // also save the rule to settings.json
}

// choiceLabel is how the dialog names a choice.
func choiceLabel(c contract.ApprovalChoice) string {
	switch c {
	case contract.AllowOnce:
		return "Allow once"
	case contract.AllowAlways:
		return "Allow always"
	}
	return "Deny"
}

// tierColor colours the dialog's border by risk tier.
func tierColor(tier string) color.Color {
	switch tier {
	case "high":
		return colErr
	case "medium":
		return colTool
	case "low":
		return colOK
	}
	return colAccent
}

// openApproval shows the dialog for a request. A second request that arrives while one is open
// waits its turn.
func (m *tuiModel) openApproval(msg teabridge.ApprovalRequestMsg) {
	ti := textinput.New()
	ti.Prompt = "❯ "
	ti.Placeholder = "optional note to the model"
	d := &approvalDialog{req: msg.Request, reply: msg.Reply, offers: msg.Request.Offers(), note: ti}
	m.dialogs = append(m.dialogs, d)
	if len(m.dialogs) == 1 {
		m.status = "waiting for your approval: " + msg.Request.ToolName
		m.layout()
	}
}

// dropApproval removes the dialog for a call that the engine is no longer waiting on (an abort,
// the approval timeout, or an approval_resolved event for it) and says why in the status bar.
func (m *tuiModel) dropApproval(toolCallID, why string) {
	i := slices.IndexFunc(m.dialogs, func(d *approvalDialog) bool { return d.req.ToolCallID == toolCallID })
	if i < 0 {
		return
	}
	m.dialogs = slices.Delete(m.dialogs, i, i+1)
	if why != "" {
		m.status = why
	}
	m.layout()
}

// answerApproval sends the user's answer, closes the dialog and leaves a dim line in the
// transcript saying what was decided.
func (m *tuiModel) answerApproval(resp contract.ApprovalResponse) {
	d := m.dialogs[0]
	m.dialogs = m.dialogs[1:]
	d.reply(resp)
	verb := map[contract.ApprovalChoice]string{
		contract.AllowOnce: "allowed once", contract.AllowAlways: "always allowed", contract.Deny: "denied",
	}[resp.Choice]
	line := fmt.Sprintf("%s: %s", verb, d.req.ToolName)
	if resp.Choice == contract.Deny && resp.Message != "" {
		line += " (" + oneLine(resp.Message) + ")"
	}
	m.startAssistantBlock()
	m.add(kindPlain, func(w int) string { return tuiFaintStyle.Render("  " + truncate(line, max(w-4, 10))) })
	m.status = line
	m.layout()
	m.refresh()
}

// approvalKey handles a key press while a dialog is open. Every key is consumed except ctrl+c,
// which quits and aborts the run as usual (the abort cancels the question).
func (m *tuiModel) approvalKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	d := m.dialogs[0]
	key := msg.String()
	if key == "ctrl+c" {
		return nil, false
	}
	if d.noting {
		switch key {
		case "enter":
			m.answerApproval(contract.ApprovalResponse{Choice: contract.Deny, Message: strings.TrimSpace(d.note.Value())})
		case "esc":
			m.answerApproval(contract.ApprovalResponse{Choice: contract.Deny})
		default:
			var cmd tea.Cmd
			d.note, cmd = d.note.Update(msg)
			return cmd, true
		}
		return nil, true
	}
	if d.choosing {
		m.scopeKey(d, key)
		return nil, true
	}
	offered := func(c contract.ApprovalChoice) bool { return slices.Contains(d.offers, c) }
	always := func() {
		if len(alwaysScopes(d.req, m.cwd())) > 1 {
			m.chooseScope(d) // how wide: this command, its first words, the whole tool
			return
		}
		m.answerApproval(contract.ApprovalResponse{Choice: contract.AllowAlways, Rule: d.req.Rule})
	}
	switch key {
	case "y", "Y":
		m.answerApproval(contract.ApprovalResponse{Choice: contract.AllowOnce})
	case "a", "A":
		if offered(contract.AllowAlways) {
			always()
		}
	case "n", "N", "esc":
		m.answerApproval(contract.ApprovalResponse{Choice: contract.Deny})
	case "tab", "right", "down", "l", "j":
		d.sel = (d.sel + 1) % len(d.offers)
	case "shift+tab", "left", "up", "h", "k":
		d.sel = (d.sel + len(d.offers) - 1) % len(d.offers)
	case "enter":
		switch c := d.offers[d.sel]; c {
		case contract.Deny:
			d.noting = true
			d.note.Focus()
			m.layout()
		case contract.AllowAlways:
			always()
		default:
			m.answerApproval(contract.ApprovalResponse{Choice: c})
		}
	}
	return nil, true
}

// approvalView renders the open dialog in the input's place.
func (m *tuiModel) approvalView() string {
	d := m.dialogs[0]
	inner := max(m.width-4, 20)
	title := tuiToolName.Render(d.req.Title)
	if d.req.Title == "" {
		title = tuiToolName.Render("Allow " + d.req.ToolName + "?")
	}
	if d.req.Tier != "" {
		title += " " + lipgloss.NewStyle().Foreground(tierColor(d.req.Tier)).Bold(true).Render("["+d.req.Tier+" risk]")
	}
	out := []string{title}
	if d.req.Message != "" {
		out = append(out, strings.Split(lipgloss.NewStyle().Width(inner).Render(d.req.Message), "\n")...)
	}
	// The preview adds what the message does not say: an edit's lines, a file's content, a
	// command the message does not quote (the permission layer's message starts with it).
	pv := previewCall(d.req.ToolName, d.req.Args)
	if d.req.ToolName != "bash" || !strings.Contains(d.req.Message, strings.Join(pv.Lines, "\n")) {
		// The summary ("write a.txt (3 lines)") goes unless the message starts with what it says.
		said := firstLine(d.req.Message)
		out = append(out, previewView(pv, inner, said == "" || !strings.HasPrefix(pv.Summary, said))...)
	}
	switch {
	case d.choosing:
		out = append(out, scopeView(d)...)
	case d.noting:
		out = append(out, "Tell the model why (optional):", d.note.View(),
			keyHints("enter", "deny", "esc", "deny without a note"))
	default:
		var opts []string
		for i, c := range d.offers {
			label := choiceLabel(c)
			if i == d.sel {
				label = lipgloss.NewStyle().Reverse(true).Bold(true).Render(" " + label + " ")
			} else {
				label = " " + label + " "
			}
			opts = append(opts, label)
		}
		hints := []string{"y", "allow once"}
		if slices.Contains(d.offers, contract.AllowAlways) {
			hints = append(hints, "a", "always")
		}
		hints = append(hints, "n/esc", "deny", "enter", "choose")
		out = append(out, strings.Join(opts, " "), keyHints(hints...))
	}
	if d.req.TimeoutMs > 0 {
		out = append(out, tuiFaintStyle.Render(fmt.Sprintf("denied automatically after %s without an answer", humanDuration(d.req.TimeoutMs))))
	}
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(tierColor(d.req.Tier)).
		Padding(0, 1).Width(max(m.width, 12)).Render(strings.Join(out, "\n"))
}

// humanDuration formats milliseconds as "30s" or "5m".
func humanDuration(ms int64) string {
	s := ms / 1000
	switch {
	case s >= 60 && s%60 == 0:
		return fmt.Sprintf("%dm", s/60)
	case s >= 60:
		return fmt.Sprintf("%dm%ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", s)
}

// approvalHints are the status bar's keys while a dialog is open.
func (m *tuiModel) approvalHints() string {
	return keyHints("y", "allow", "n", "deny", "^c", "quit")
}

// previewView renders a call's preview for the dialog: the summary (when withSummary), then at
// most approvalPreviewLines of its content, an edit's removed lines red and added lines green.
func previewView(p callPreview, width int, withSummary bool) []string {
	var out []string
	if withSummary {
		out = append(out, tuiStatusStyle.Render(truncate(p.Summary, width)))
	}
	pv, more := p.Lines, 0
	if len(pv) > approvalPreviewLines {
		pv, more = pv[:approvalPreviewLines], len(pv)-approvalPreviewLines
	}
	for _, l := range pv {
		l = truncate(strings.ReplaceAll(l, "\t", "    "), width)
		switch {
		case strings.HasPrefix(l, "+ "):
			out = append(out, tuiOkStyle.Render(l))
		case strings.HasPrefix(l, "- "):
			out = append(out, tuiErrorStyle.Render(l))
		default:
			out = append(out, tuiFaintStyle.Render(l))
		}
	}
	if more > 0 {
		out = append(out, tuiFaintStyle.Render(fmt.Sprintf("… %d more lines", more)))
	}
	return out
}
