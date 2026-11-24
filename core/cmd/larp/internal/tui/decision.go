package tui

import (
	"fmt"

	"github.com/TangerineGlacier/larp/core/contract"
)

// decisionText is a one-line account of a decision: "route:frontier: test failure ignored, p=0.82".
func decisionText(d *contract.DecisionMade) string {
	s := d.Hook + " " + d.Action
	if d.Reason != "" {
		s += ": " + oneLine(d.Reason)
	}
	if d.Probability > 0 {
		s += fmt.Sprintf(", p=%.2f", d.Probability)
	}
	return s
}

// showDecision reports a decision the decision layer made. One it acted on goes in the transcript
// as a dim line, so the user can see why the run changed course. A shadow decision (it decided, and
// did nothing) goes only in the status bar, and so does one that failed because its backend is down.
func (m *tuiModel) showDecision(d *contract.DecisionMade) {
	switch {
	case d.Error != "":
		m.status = fmt.Sprintf("%s: no decision (%s)", d.Hook, truncate(oneLine(d.Error), 60))
	case d.Acted:
		m.startAssistantBlock()
		text := decisionText(d)
		m.add(kindPlain, func(w int) string { return tuiFaintStyle.Render("  ◇ " + truncate(text, max(w-6, 10))) })
		m.status = decisionText(d)
	default:
		m.status = "shadow · " + decisionText(d)
	}
}
