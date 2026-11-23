package routeeval

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
)

// Summary is one setup's results.
type Summary struct {
	Config string `json:"config"`
	// Tasks were run (not skipped); Passed of them passed.
	Tasks, Passed, Skipped int
	// CostUSD, Tokens and Turns are totals over the tasks run; Escalations and Routes count the
	// decisions acted on.
	CostUSD     float64
	Tokens      int64
	Turns       int
	Escalations int
	Routes      int
	// ModelTurns counts the assistant messages by model, and Decisions the decisions by
	// "hook:action", over all tasks.
	ModelTurns map[string]int
	Decisions  map[string]int
	// Errors counts runs that ended in an error (provider failures, timeouts), and ToolErrors
	// tool calls that failed.
	Errors     int
	ToolErrors int
}

// PassRate is the share of the tasks run that passed.
func (s Summary) PassRate() float64 {
	if s.Tasks == 0 {
		return 0
	}
	return float64(s.Passed) / float64(s.Tasks)
}

// Summarize totals the results by setup, in the order the setups first appear.
func Summarize(results []Result) []Summary {
	var out []Summary
	index := map[string]int{}
	for _, r := range results {
		i, ok := index[r.Config]
		if !ok {
			i = len(out)
			index[r.Config] = i
			out = append(out, Summary{Config: r.Config, ModelTurns: map[string]int{}, Decisions: map[string]int{}})
		}
		s := &out[i]
		if r.Skipped {
			s.Skipped++
			continue
		}
		s.Tasks++
		if r.Passed {
			s.Passed++
		}
		if r.Reason == "error" || (r.Reason == "" && r.Error != "") {
			s.Errors++
		}
		s.CostUSD += r.CostUSD
		s.Tokens += r.Usage.InputTokens + r.Usage.OutputTokens + r.Usage.CacheReadTokens + r.Usage.CacheWriteTokens
		s.Turns += r.Turns
		s.ToolErrors += r.ToolErrors
		s.Escalations += r.Escalations
		s.Routes += r.Routes
		for m, n := range r.ModelTurns {
			s.ModelTurns[m] += n
		}
		for d, n := range r.Decisions {
			s.Decisions[d] += n
		}
	}
	return out
}

// WriteReport writes a Markdown report: a table per setup, then each task's result.
func WriteReport(w io.Writer, results []Result) error {
	var b strings.Builder
	b.WriteString("| Setup | Pass rate | Cost (USD) | Tokens | Turns | Escalations | Route decisions | Run errors | Tool errors | Turns by model | Decisions |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range Summarize(results) {
		rate := fmt.Sprintf("%d/%d (%.0f%%)", s.Passed, s.Tasks, 100*s.PassRate())
		if s.Skipped > 0 {
			rate += fmt.Sprintf(", %d skipped", s.Skipped)
		}
		var models []string
		for _, m := range slices.Sorted(maps.Keys(s.ModelTurns)) {
			models = append(models, fmt.Sprintf("%s %d", m, s.ModelTurns[m]))
		}
		var decisions []string
		for _, d := range slices.Sorted(maps.Keys(s.Decisions)) {
			decisions = append(decisions, fmt.Sprintf("%s %d", d, s.Decisions[d]))
		}
		fmt.Fprintf(&b, "| %s | %s | %.4f | %d | %d | %d | %d | %d | %d | %s | %s |\n",
			s.Config, rate, s.CostUSD, s.Tokens, s.Turns, s.Escalations, s.Routes, s.Errors, s.ToolErrors, strings.Join(models, ", "), strings.Join(decisions, ", "))
	}
	b.WriteString("\n| Setup | Task | Result | Turns | Cost (USD) | Escalations | Routes | Note |\n|---|---|---|---|---|---|---|---|\n")
	for _, r := range results {
		verdict := "fail"
		switch {
		case r.Skipped:
			verdict = "skipped"
		case r.Passed:
			verdict = "pass"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %.4f | %d | %d | %s |\n",
			r.Config, r.Task, verdict, r.Turns, r.CostUSD, r.Escalations, r.Routes, strings.ReplaceAll(oneLine(r.Error), "|", "\\|"))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// WriteJSONL writes one result per line.
func WriteJSONL(w io.Writer, results []Result) error {
	enc := json.NewEncoder(w)
	for _, r := range results {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return nil
}
