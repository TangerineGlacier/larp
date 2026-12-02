package compaction

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
)

// The digest's sections, in the order they are written. A digest is read back by the next
// compaction (digestFrom) and merged with what happened since, so that one digest always holds the
// whole history in a bounded size: the oldest items of each list are dropped, never the newest, and
// nothing is nested (ISSUES.md #19).
const (
	secRequests = "User requests"
	secRead     = "Files read"
	secChanged  = "Files created or edited"
	secCommands = "Commands run"
	secSearches = "Searches"
	secNotes    = "Assistant notes"
	secLast     = "Last assistant reply before this point"

	// foreignOpen and foreignEnd wrap an earlier summary that another compactor wrote, which the
	// digest cannot take apart.
	foreignOpen = "Earlier summary (written by another compactor):"
	foreignEnd  = "(end of the earlier summary)"

	digestHeader = "[Earlier conversation compacted: "
	// legacyNested is what the digest used to write in front of an earlier summary, one more each
	// compaction. A summary from such a session is still read.
	legacyNested = "Summary of the conversation before that:"
)

// digestLimits is how many items of each list a digest keeps.
var digestLimits = map[string]int{
	secRequests: 15, secRead: 40, secChanged: 40, secCommands: 20, secSearches: 15, secNotes: 8,
}

var digestSections = []string{secRequests, secRead, secChanged, secCommands, secSearches, secNotes}

// digestData is what a digest says, before it is written.
type digestData struct {
	messages int                 // how many messages the digest stands for
	foreign  string              // an earlier summary by another compactor
	lists    map[string][]string // the sections' items, oldest first
	omitted  map[string]int      // how many older items each list has dropped
	last     string              // the last assistant reply
}

func newDigestData() *digestData {
	return &digestData{lists: map[string][]string{}, omitted: map[string]int{}}
}

// add appends an item to a list. A command that ran again moves to the end with its new result
// (only the last result of a command is of use), and a repeated item of any other list is kept once.
func (d *digestData) add(section, item string) {
	if item == "" {
		return
	}
	list := d.lists[section]
	key := item
	if section == secCommands {
		key = commandOf(item)
	}
	for i, it := range list {
		if section == secCommands && commandOf(it) == key || section != secNotes && it == item {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	d.lists[section] = append(list, item)
}

// commandOf is the command part of a "command → exit 1" line.
func commandOf(item string) string {
	if i := strings.LastIndex(item, " → "); i >= 0 {
		return item[:i]
	}
	return item
}

// trim drops the oldest items of the lists that are over their limit, counting them as omitted.
func (d *digestData) trim() {
	for sec, limit := range digestLimits {
		if over := len(d.lists[sec]) - limit; over > 0 {
			d.lists[sec] = d.lists[sec][over:]
			d.omitted[sec] += over
		}
	}
}

var (
	digestMessagesRe = regexp.MustCompile(`^\[Earlier conversation compacted: (\d+) messages`)
	omittedRe        = regexp.MustCompile(`^- \((\d+) earlier omitted\)$`)
)

// digestFrom reads a summary this package wrote back into its lists. A summary that is not a
// digest is kept whole as foreign text. The old nested format reads too: its sections come oldest
// first, so appending them in order is the merge.
func digestFrom(summary string) *digestData {
	d := newDigestData()
	if !strings.HasPrefix(summary, digestHeader) {
		d.foreign = strings.TrimSpace(summary)
		return d
	}
	if isModelSummary(summary) {
		// The summary compactor writes the same header over the model's text (## Goal, ## Files, ...). Reading
		// it as a digest would drop all of it, the goal included: keep it whole as another compactor's.
		head, body, _ := strings.Cut(summary, "\n")
		if m := digestMessagesRe.FindStringSubmatch(head); m != nil {
			d.messages, _ = strconv.Atoi(m[1])
		}
		d.foreign = strings.TrimSpace(body)
		return d
	}
	var section string
	var last, foreign []string
	inForeign, inLast, quoted := false, false, false
	for i, line := range strings.Split(summary, "\n") {
		switch {
		case i == 0:
			if m := digestMessagesRe.FindStringSubmatch(line); m != nil {
				d.messages, _ = strconv.Atoi(m[1])
			}
			continue
		case inForeign:
			if line == foreignEnd {
				inForeign = false
			} else {
				foreign = append(foreign, line)
			}
			continue
		case line == foreignOpen:
			section, inForeign, inLast = "", true, false
			continue
		case line == legacyNested || strings.HasPrefix(line, digestHeader):
			section, inLast = "", false
			continue
		case line == secLast+":":
			section, inLast, quoted, last = "", true, false, nil // a later one is the newer
			continue
		case inLast && (quoted || line == ">" || strings.HasPrefix(line, "> ")):
			// A quoted reply runs to the end of the digest, whatever its lines look like.
			quoted = true
			last = append(last, strings.TrimPrefix(strings.TrimPrefix(line, ">"), " "))
			continue
		case strings.HasSuffix(line, ":") && isSection(strings.TrimSuffix(line, ":")):
			section, inLast = strings.TrimSuffix(line, ":"), false
			continue
		case inLast:
			last = append(last, line)
			continue
		}
		if section == "" || !strings.HasPrefix(line, "- ") {
			continue
		}
		if m := omittedRe.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[1])
			d.omitted[section] += n
			continue
		}
		d.add(section, strings.TrimPrefix(line, "- "))
	}
	if f := strings.TrimSpace(strings.Join(foreign, "\n")); f != "" {
		d.foreign = f
	}
	d.last = strings.TrimSpace(strings.Join(last, "\n"))
	return d
}

// isModelSummary reports whether a summary that starts with the digest's header is the summary compactor's:
// it has markdown headings (a line starting "## "), which a digest never writes outside a quoted reply or
// the block of a summary it kept.
func isModelSummary(summary string) bool {
	inForeign := false
	for _, line := range strings.Split(summary, "\n") {
		switch {
		case line == foreignOpen:
			inForeign = true
		case line == foreignEnd:
			inForeign = false
		case !inForeign && strings.HasPrefix(line, "## "):
			return true
		}
	}
	return false
}

func isSection(s string) bool {
	for _, sec := range digestSections {
		if s == sec {
			return true
		}
	}
	return false
}

// DigestText summarizes messages within about budgetTokens: what was asked, which files were
// read and changed, the commands run and how they ended, what the assistant said along the way,
// and its last reply. An earlier summary among the messages (from a compaction before) is merged
// in, not nested: the result holds the newest items of every list, however many compactions
// came before.
func DigestText(msgs contract.Messages, budgetTokens int) string {
	d := newDigestData()
	exitCodes := map[string]string{}
	var replies []string
	read, changed := map[string]bool{}, map[string]bool{}
	replaced := 0
	for _, m := range msgs {
		replaced++
		switch m := m.(type) {
		case *contract.CompactionSummaryMessage:
			prev := digestFrom(m.Summary)
			if prev.messages > 1 {
				replaced += prev.messages - 1 // it counted as one message here, and stood for more
			}
			d.merge(prev)
			if prev.last != "" {
				replies = append(replies, prev.last)
			}
		case *contract.UserMessage:
			d.add(secRequests, firstLine(m.Content.Text(), 200))
		case *contract.CustomMessage:
			d.add(secRequests, firstLine(m.Content.Text(), 200))
		case *contract.BranchSummaryMessage:
			if t := firstLine(m.Summary, 200); t != "" {
				d.add(secRequests, "(branch) "+t)
			}
		case *contract.BashExecutionMessage: // a command the user ran
			if !m.ExcludeFromContext {
				cmd := firstLine(m.Command, 160)
				if m.ExitCode != nil {
					cmd += fmt.Sprintf(" → exit %d", *m.ExitCode)
				}
				d.add(secCommands, cmd)
			}
		case *contract.AssistantMessage:
			if t := strings.TrimSpace(m.Content.Text()); t != "" {
				replies = append(replies, t)
			}
		case *contract.ToolResultMessage:
			var det struct {
				ExitCode         *int `json:"exitCode"`
				PipeMasksFailure bool `json:"pipeMasksFailure"`
			}
			if json.Unmarshal(m.Details, &det) == nil && det.ExitCode != nil {
				exitCodes[m.ToolCallID] = fmt.Sprintf("exit %d", *det.ExitCode)
				if det.PipeMasksFailure {
					exitCodes[m.ToolCallID] += " (a pipe hid a failure in the output)"
				}
			} else if m.IsError {
				exitCodes[m.ToolCallID] = "failed"
			}
		}
	}
	for _, m := range msgs { // walk again to list commands and searches in call order
		am, ok := m.(*contract.AssistantMessage)
		if !ok {
			continue
		}
		for _, c := range am.ToolCalls() {
			var args map[string]any
			_ = json.Unmarshal(c.Args, &args)
			str := func(k string) string { s, _ := args[k].(string); return s }
			switch c.Name {
			case "read":
				read[str("path")] = true
			case "write", "edit":
				changed[str("path")] = true
			case "bash":
				cmd := firstLine(str("command"), 160)
				if code := exitCodes[c.ID]; code != "" {
					cmd += " → " + code
				}
				d.add(secCommands, cmd)
			case "grep", "find":
				d.add(secSearches, c.Name+" "+firstLine(str("pattern"), 80))
			}
		}
	}
	for _, p := range sortedKeys(read) {
		d.add(secRead, p)
	}
	for _, p := range sortedKeys(changed) {
		d.add(secChanged, p)
	}
	// What the assistant said: the last reply stays whole, the ones before it are notes.
	if len(replies) > 0 {
		d.last = replies[len(replies)-1]
		for _, r := range replies[:len(replies)-1] {
			d.add(secNotes, firstLine(r, 400))
		}
	}
	d.messages = replaced
	d.trim()
	return d.render(budgetTokens * bytesPerToken)
}

// merge adds an earlier digest's items in front of d's (they are older).
func (d *digestData) merge(prev *digestData) {
	if prev.foreign != "" {
		d.foreign = prev.foreign
	}
	for sec, n := range prev.omitted {
		d.omitted[sec] += n
	}
	for _, sec := range digestSections {
		old := prev.lists[sec]
		mine := d.lists[sec]
		d.lists[sec] = nil
		for _, it := range old {
			d.add(sec, it)
		}
		for _, it := range mine {
			d.add(sec, it)
		}
	}
}

// render writes the digest in at most about limit runes. When it is too long, the oldest items of
// the longest list go first, and only then is the text itself cut.
func (d *digestData) render(limit int) string {
	cutForeign, cutLast := false, false
	for {
		text := d.text()
		if len([]rune(text)) <= limit {
			return text
		}
		longest := ""
		for _, sec := range digestSections {
			if len(d.lists[sec]) > len(d.lists[longest]) {
				longest = sec
			}
		}
		switch {
		case longest != "" && len(d.lists[longest]) > 1:
			d.lists[longest] = d.lists[longest][1:]
			d.omitted[longest]++
		case d.foreign != "" && !cutForeign:
			cutForeign, d.foreign = true, truncateText(d.foreign, limit/3)
		case d.last != "" && !cutLast:
			cutLast, d.last = true, truncateText(d.last, 500)
		default:
			return truncateTail(text, limit)
		}
	}
}

func (d *digestData) text() string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s%d messages were replaced by this summary to save context. The full history is still in the session file.]\n", digestHeader, d.messages)
	if d.foreign != "" {
		sb.WriteString("\n" + foreignOpen + "\n" + d.foreign + "\n" + foreignEnd + "\n")
	}
	for _, sec := range digestSections {
		items := d.lists[sec]
		if len(items) == 0 {
			continue
		}
		sb.WriteString("\n" + sec + ":\n")
		if n := d.omitted[sec]; n > 0 {
			fmt.Fprintf(&sb, "- (%d earlier omitted)\n", n)
		}
		for _, it := range items {
			sb.WriteString("- " + it + "\n")
		}
	}
	if d.last != "" {
		// Every line is quoted, so a reply that has a line like "Files read:" is not taken for a section
		// when the digest is read back.
		sb.WriteString("\n" + secLast + ":\n")
		for _, line := range strings.Split(truncateText(d.last, 2000), "\n") {
			sb.WriteString(">" + strings.TrimRight(" "+line, " ") + "\n")
		}
	}
	return sb.String()
}

// truncateTail cuts s to its last n runes, marking the cut at the front: what is newest stays.
func truncateTail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return "…" + string(r[len(r)-n:])
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}
