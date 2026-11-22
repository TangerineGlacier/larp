package approval

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
)

// Risk is how much a tool call can change.
type Risk int

// Risk levels, in increasing order.
const (
	// RiskNone is a read-only call (read, grep, find, ls).
	RiskNone Risk = iota
	// RiskChange is a call that changes files or runs a command.
	RiskChange
	// RiskLarge is a change of at least Options.LargeLines lines.
	RiskLarge
	// RiskDestructive is a call that deletes or overwrites data: rm, git reset --hard, writing
	// over an existing file, and similar.
	RiskDestructive
)

func (r Risk) String() string {
	switch r {
	case RiskNone:
		return "read-only"
	case RiskChange:
		return "change"
	case RiskLarge:
		return "large change"
	case RiskDestructive:
		return "destructive"
	}
	return fmt.Sprintf("Risk(%d)", int(r))
}

// Assessment describes one tool call for the person approving it.
type Assessment struct {
	Risk Risk
	// Summary says what the call does in one line, e.g. "edit core/main.go (2 replacements)".
	Summary string
	// Reason explains a Large or Destructive risk, e.g. "overwrites an existing file".
	Reason string
	// Preview is the call's content: a command, the replaced and new text of an edit, the start
	// of a written file. Plain text, possibly several lines.
	Preview string
}

// DefaultLargeLines is Options.LargeLines when it is zero.
const DefaultLargeLines = 200

// previewLines caps Assessment.Preview.
const previewLines = 40

// readOnly are the built-in tools that never change anything.
var readOnly = map[string]bool{
	"read": true, "grep": true, "find": true, "ls": true,
	// background-job tools: they only read or stop the agent's own jobs
	"bg_output": true, "bg_list": true, "bg_kill": true,
}

// destructive matches shell commands that delete or overwrite data. It errs on the side of asking.
var destructive = []struct {
	re     *regexp.Regexp
	reason string
}{
	{regexp.MustCompile(`(^|[\s;&|(])(sudo\s+)?(rm|rmdir|unlink|shred)(\s|$)`), "deletes files"},
	{regexp.MustCompile(`\bfind\b.*\s-delete\b`), "deletes files"},
	{regexp.MustCompile(`\bgit\s+(reset\s+.*--hard|clean\s+-\S*f|checkout\s+(--\s|\.\s*$|-f)|restore\s|stash\s+(drop|clear)|branch\s+-D|push\s+.*(--force|-f\b))`), "discards git changes or history"},
	{regexp.MustCompile(`(^|[\s;&|(])(dd\s+.*of=|mkfs|truncate\s)`), "overwrites data"},
	{regexp.MustCompile(`(^|[\s;&|(])(mv|cp)\s+(-\S*f\S*\s+)?`), "may overwrite files"},
	{regexp.MustCompile(`(^|[\s;&|(])(chmod|chown)\s+-\S*R`), "changes permissions recursively"},
	{regexp.MustCompile(`(^|[^>&0-9])>\s*[^\s>&|]`), "overwrites a file with a redirect"},
	{regexp.MustCompile(`(?i)\b(drop\s+(table|database)|truncate\s+table)\b`), "deletes database data"},
	{regexp.MustCompile(`(^|[\s;&|(])sudo\s`), "runs as root"},
}

// devNull is a redirect that destroys nothing.
var devNull = regexp.MustCompile(`[0-9&]?>\s*/dev/null`)

// Classify assesses a call to one of the built-in tools; any other tool is a RiskChange. env, when
// not nil, is used to tell whether a write replaces an existing file. largeLines of 0 means
// DefaultLargeLines.
func Classify(ctx context.Context, env contract.ExecEnv, call contract.ToolCallInfo, largeLines int) Assessment {
	if largeLines <= 0 {
		largeLines = DefaultLargeLines
	}
	if readOnly[call.ToolName] {
		return Assessment{Risk: RiskNone, Summary: call.ToolName}
	}
	switch call.ToolName {
	case "bash", "bg_start":
		var a struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(call.Args, &a) == nil {
			out := classifyBash(a.Command)
			out.Summary = call.ToolName
			return out
		}
	case "write":
		var a struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if json.Unmarshal(call.Args, &a) == nil {
			return classifyWrite(ctx, env, a.Path, a.Content, largeLines)
		}
	case "edit":
		var a struct {
			Path  string `json:"path"`
			Edits []struct {
				OldText string `json:"oldText"`
				NewText string `json:"newText"`
			} `json:"edits"`
		}
		if json.Unmarshal(call.Args, &a) == nil {
			out := Assessment{Risk: RiskChange, Summary: fmt.Sprintf("edit %s (%s)", a.Path, plural(len(a.Edits), "replacement"))}
			var preview []string
			changed := 0
			for i, e := range a.Edits {
				if i > 0 {
					preview = append(preview, "")
				}
				old, nw := lines(e.OldText), lines(e.NewText)
				changed += max(len(old), len(nw))
				for _, l := range old {
					preview = append(preview, "- "+l)
				}
				for _, l := range nw {
					preview = append(preview, "+ "+l)
				}
			}
			if changed >= largeLines {
				out.Risk, out.Reason = RiskLarge, fmt.Sprintf("changes %d lines", changed)
			}
			out.Preview = capLines(preview)
			return out
		}
	}
	return Assessment{Risk: RiskChange, Summary: call.ToolName, Preview: capLines(lines(string(call.Args)))}
}

func classifyBash(cmd string) Assessment {
	out := Assessment{Risk: RiskChange, Summary: "bash", Preview: capLines(lines(cmd))}
	scan := devNull.ReplaceAllString(cmd, "")
	for _, d := range destructive {
		if d.re.MatchString(scan) {
			out.Risk, out.Reason = RiskDestructive, d.reason
			break
		}
	}
	return out
}

func classifyWrite(ctx context.Context, env contract.ExecEnv, path, content string, largeLines int) Assessment {
	ls := lines(content)
	out := Assessment{Risk: RiskChange, Summary: fmt.Sprintf("write %s (%s)", path, plural(len(ls), "line"))}
	preview := ls
	if len(preview) > previewLines {
		preview = append(preview[:previewLines:previewLines], fmt.Sprintf("… %d more lines", len(ls)-previewLines))
	}
	out.Preview = strings.Join(preview, "\n")
	if env != nil {
		if p, err := env.ResolvePath(path); err == nil {
			if st, err := env.Stat(ctx, p); err == nil && st != nil {
				out.Risk, out.Reason = RiskDestructive, "overwrites an existing file"
				return out
			}
		}
	}
	if len(ls) >= largeLines {
		out.Risk, out.Reason = RiskLarge, fmt.Sprintf("writes %d lines", len(ls))
	}
	return out
}

// lines splits text into lines without a trailing empty one.
func lines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(strings.ReplaceAll(s, "\r\n", "\n"), "\n"), "\n")
}

func capLines(ls []string) string {
	if len(ls) > previewLines {
		ls = append(ls[:previewLines:previewLines], fmt.Sprintf("… %d more lines", len(ls)-previewLines))
	}
	return strings.Join(ls, "\n")
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
