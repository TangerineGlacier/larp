package tui

import (
	"encoding/json"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Collapsible tool output (TUI-019): a finished call shows one summary line (and an edit's diff,
// capped); its expanded form shows the whole output, capped at expandedLines. ctrl+o toggles the
// latest collapsible block, /expand and /collapse all of them. A running bash call shows its last
// few lines.

// expandedLines caps an expanded block; bash's full output is in a temp file past 256 KB.
const expandedLines = 300

// progressLines is how many of a running call's latest output lines show.
const progressLines = 5

// progressKeep caps the output kept per running call for its progress lines.
const progressKeep = 16 << 10

// toolResult is a finished call, as the transcript shows it.
type toolResult struct {
	name, output string
	isErr        bool
	ms           int64
	diff         *toolDiff
	bash         *bashDetails
}

type bashDetails struct {
	ExitCode       *int   `json:"exitCode"`
	TimedOut       bool   `json:"timedOut"`
	Aborted        bool   `json:"aborted"`
	FullOutputPath string `json:"fullOutputPath"`
}

// newToolResult reads a finished call's result.
func newToolResult(name string, args json.RawMessage, r contract.ToolResult, ms int64) *toolResult {
	tr := &toolResult{name: name, output: r.Content.Text(), isErr: r.IsError, ms: ms, diff: diffFor(name, args, r.Details)}
	if name == "bash" {
		var d bashDetails
		if json.Unmarshal(r.Details, &d) == nil {
			tr.bash = &d
		}
		tr.output = withoutStatus(tr.output)
	}
	return tr
}

// withoutStatus drops the status line bash appends for the model ("[exit code: 0]", or a timeout
// or abort note, after a blank line): the summary says it.
func withoutStatus(out string) string {
	trimmed := strings.TrimRight(out, "\n")
	i := strings.LastIndex(trimmed, "\n")
	last := strings.TrimSpace(trimmed[i+1:])
	if !strings.HasPrefix(last, "[") || !strings.HasSuffix(last, "]") {
		return out
	}
	if i < 0 {
		return ""
	}
	return strings.TrimRight(trimmed[:i], "\n")
}

// summary is the one line a collapsed result shows after its mark.
func (tr *toolResult) summary() string {
	if tr.bash == nil {
		return firstLine(tr.output)
	}
	lines := len(outputLines(tr.output))
	var state string
	switch {
	case tr.bash.TimedOut:
		state = "timed out"
	case tr.bash.Aborted:
		state = "aborted"
	case tr.bash.ExitCode == nil:
		state = "killed"
	default:
		state = fmt.Sprintf("exit %d", *tr.bash.ExitCode)
	}
	s := plural(lines, "line") + " · " + state
	if lines == 1 {
		s = strings.TrimSpace(tr.output) + " · " + state
	}
	return s
}

// collapsible reports whether expanding shows more than the collapsed form.
func (tr *toolResult) collapsible() bool {
	if tr.diff != nil && !tr.isErr {
		return len(tr.diff.lines) > diffPreviewLines || tr.diff.truncated
	}
	return len(outputLines(tr.output)) > 1 || (tr.bash != nil && len(outputLines(tr.output)) > 0)
}

// render is the collapsed form: the result line, and an edit's diff capped.
func (tr *toolResult) render(width int) string {
	return renderToolResult(tr.isErr, tr.summary(), tr.ms, tr.diff, width)
}

// full is the expanded form: the result line, then the whole diff or output, capped.
func (tr *toolResult) full(width int) string {
	head := renderToolEnd(tr.isErr, tr.summary(), tr.ms, width)
	if tr.diff != nil && !tr.isErr {
		return head + "\n" + tr.diff.render(width, expandedLines)
	}
	lines := outputLines(tr.output)
	var out []string
	shown := lines
	if len(shown) > expandedLines {
		shown = shown[:expandedLines]
	}
	for _, l := range shown {
		out = append(out, "    "+tuiStatusStyle.Render(ansi.Truncate(expandTabs(l), max(width-5, 8), "…")))
	}
	var notes []string
	if hidden := len(lines) - len(shown); hidden > 0 {
		notes = append(notes, "… "+plural(hidden, "more line"))
	}
	if tr.bash != nil && tr.bash.FullOutputPath != "" {
		notes = append(notes, "full output: "+tr.bash.FullOutputPath)
	}
	if len(notes) > 0 {
		out = append(out, "    "+tuiDiffMeta.Render(ansi.Truncate(strings.Join(notes, " · "), max(width-5, 8), "…")))
	}
	return strings.Join(append([]string{head}, out...), "\n")
}

// outputLines splits output into lines, without a trailing empty one.
func outputLines(s string) []string {
	s = strings.TrimRight(s, "\n")
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// addToolResult appends a finished call to the transcript (or replaces its progress line).
func (m *tuiModel) addToolResult(tr *toolResult, into *block) {
	if into == nil {
		into = m.add(kindPlain, tr.render)
	} else {
		into.set(tr.render)
	}
	if tr.collapsible() {
		into.full = tr.full
	} else {
		into.full = nil
	}
	into.open = m.expandOutput && into.full != nil
}

// renderToolProgressLines draws a running call's latest output lines.
func renderToolProgressLines(lines []string, width int) string {
	if len(lines) == 0 {
		return renderToolProgress("", width)
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		lead := "    "
		if i == 0 {
			lead = tuiFaintStyle.Render("  ⎿ ")
		}
		out[i] = lead + tuiStatusStyle.Render(ansi.Truncate(expandTabs(l), max(width-5, 8), "…"))
	}
	return strings.Join(out, "\n")
}

// lastLines returns the last n non-empty lines of s.
func lastLines(s string, n int) []string {
	var out []string
	lines := strings.Split(s, "\n")
	for i := len(lines) - 1; i >= 0 && len(out) < n; i-- {
		if l := strings.TrimRight(lines[i], " \r"); strings.TrimSpace(l) != "" {
			out = append([]string{l}, out...)
		}
	}
	return out
}

// hasCollapsible reports whether some block can be expanded or collapsed.
func (m *tuiModel) hasCollapsible() bool {
	for i := len(m.blocks) - 1; i >= 0; i-- {
		if m.blocks[i].collapsible() {
			return true
		}
	}
	return false
}

// toggleLatest opens or closes the latest collapsible block (ctrl+o).
func (m *tuiModel) toggleLatest() {
	for i := len(m.blocks) - 1; i >= 0; i-- {
		if b := m.blocks[i]; b.collapsible() {
			m.setOpen([]*block{b}, !b.open)
			if b.open {
				m.status = "expanded · ctrl+o collapses"
			} else {
				m.status = "collapsed · ctrl+o expands"
			}
			return
		}
	}
	m.status = "nothing to expand yet"
}

// setOpen opens or closes blocks, keeping the reader's place: when they are scrolled up, the
// lines of blocks above the top of the window that change height are made up for.
func (m *tuiModel) setOpen(blocks []*block, open bool) {
	follow := m.view.AtBottom()
	top := m.view.YOffset()
	shift, line := 0, 0
	changing := make(map[*block]bool, len(blocks))
	for _, b := range blocks {
		changing[b] = b.collapsible() && b.open != open
	}
	for _, b := range m.blocks {
		before := lipgloss.Height(b.view(m.width))
		if changing[b] {
			b.open = open
		}
		after := lipgloss.Height(b.view(m.width))
		if line+before <= top {
			shift += after - before
		}
		line += before
	}
	m.refresh()
	if !follow && shift != 0 {
		m.view.SetYOffset(top + shift)
	}
}

// openAll opens or closes every collapsible block (/expand, /collapse).
func (m *tuiModel) openAll(open bool) int {
	var bs []*block
	for _, b := range m.blocks {
		if b.collapsible() && b.open != open {
			bs = append(bs, b)
		}
	}
	m.setOpen(bs, open)
	return len(bs)
}

func (m *tuiModel) cmdExpand(string) tea.Cmd {
	if n := m.openAll(true); n > 0 {
		m.status = "expanded " + plural(n, "block")
	} else {
		m.status = "nothing to expand"
	}
	return nil
}

func (m *tuiModel) cmdCollapse(string) tea.Cmd {
	if n := m.openAll(false); n > 0 {
		m.status = "collapsed " + plural(n, "block")
	} else {
		m.status = "nothing to collapse"
	}
	return nil
}
