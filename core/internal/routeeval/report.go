package routeeval

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/TangerineGlacier/larp/core/contract"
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

// ReadJSONL reads results written by WriteJSONL or Setup.Results. Where a setup and task appear
// more than once, the last line wins.
func ReadJSONL(r io.Reader) ([]Result, error) {
	var out []Result
	dec := json.NewDecoder(r)
	for {
		var res Result
		if err := dec.Decode(&res); err == io.EOF {
			return Merge(nil, out), nil
		} else if err != nil {
			return Merge(nil, out), fmt.Errorf("routeeval: read results: %w", err)
		}
		out = append(out, res)
	}
}

// Merge returns earlier with later's results in place of those for the same setup and task, and
// later's others after them: an eval that resumed or ran again only some tasks, over the one
// before.
func Merge(earlier, later []Result) []Result {
	var out []Result
	index := map[[2]string]int{}
	for _, r := range slices.Concat(earlier, later) {
		key := [2]string{r.Config, r.Task}
		if i, ok := index[key]; ok {
			out[i] = r
			continue
		}
		index[key] = len(out)
		out = append(out, r)
	}
	return out
}

// ContextSummary is one setup's context measures (CORE-112), over the tasks run.
type ContextSummary struct {
	Config                 string
	Tasks, Passed, Skipped int
	Runs, Turns            int
	CostUSD                float64
	// Calls is the number of conversation calls; PromptTokens their prompts' sum and MaxContext
	// the largest one.
	Calls        int
	PromptTokens int64
	MaxContext   int64
	// LastContext sums each task's last call, the context the session ended with.
	LastContext       int64
	OutputTokens      int64
	CacheReadTokens   int64
	CacheWriteTokens  int64
	Waste             contract.CacheWaste
	Compactions       int
	CompactionsFailed int
	Evictions         int
}

// MeanContext is the mean prompt per call.
func (s ContextSummary) MeanContext() float64 {
	if s.Calls == 0 {
		return 0
	}
	return float64(s.PromptTokens) / float64(s.Calls)
}

// HitRatio is the share of the prompt tokens read from the cache.
func (s ContextSummary) HitRatio() float64 {
	if s.PromptTokens == 0 {
		return 0
	}
	return float64(s.CacheReadTokens) / float64(s.PromptTokens)
}

// SummarizeContext totals the context measures by setup, in the order the setups first appear.
func SummarizeContext(results []Result) []ContextSummary {
	var out []ContextSummary
	index := map[string]int{}
	for _, r := range results {
		i, ok := index[r.Config]
		if !ok {
			i = len(out)
			index[r.Config] = i
			out = append(out, ContextSummary{Config: r.Config})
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
		s.Runs += r.Runs
		s.Turns += r.Turns
		s.CostUSD += r.CostUSD
		s.Calls += len(r.ContextTokens)
		s.PromptTokens += r.PromptTokens()
		for _, n := range r.ContextTokens {
			s.MaxContext = max(s.MaxContext, n)
		}
		if n := len(r.ContextTokens); n > 0 {
			s.LastContext += r.ContextTokens[n-1]
		}
		s.OutputTokens += r.Usage.OutputTokens
		s.CacheReadTokens += r.CacheReadTokens
		s.CacheWriteTokens += r.CacheWriteTokens
		s.Waste.MissedTokens += r.CacheWaste.MissedTokens
		s.Waste.MissedCost += r.CacheWaste.MissedCost
		s.Waste.MissCount += r.CacheWaste.MissCount
		for _, n := range r.Compactions {
			s.Compactions += n
		}
		s.CompactionsFailed += r.CompactionsFailed
		s.Evictions += r.Evictions
	}
	return out
}

// WriteContextReport writes the context eval's Markdown report (CORE-112): per setup the pass
// rate, cost, context size per call, cache hit ratio and misses, compactions and evictions; then
// per task, with the context at the first call of each prompt, which shows the session growing
// and what eviction and compaction take off.
func WriteContextReport(w io.Writer, results []Result) error {
	var b strings.Builder
	b.WriteString("| Setup | Pass rate | Cost (USD) | Calls | Mean context | Max context | Mean last context | Prompt tokens | Output tokens | Cache hit ratio | Cache writes | Cache misses (tokens) | Compactions | Evictions |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, s := range SummarizeContext(results) {
		rate := fmt.Sprintf("%d/%d", s.Passed, s.Tasks)
		if s.Skipped > 0 {
			rate += fmt.Sprintf(", %d skipped", s.Skipped)
		}
		last := 0.0
		if s.Tasks > 0 {
			last = float64(s.LastContext) / float64(s.Tasks)
		}
		comp := strconv.Itoa(s.Compactions)
		if s.CompactionsFailed > 0 {
			comp += fmt.Sprintf(" (+%d failed)", s.CompactionsFailed)
		}
		fmt.Fprintf(&b, "| %s | %s | %.4f | %d | %s | %s | %s | %d | %d | %.1f%% | %d | %d (%d) | %s | %d |\n",
			s.Config, rate, s.CostUSD, s.Calls, kTokens(s.MeanContext()), kTokens(float64(s.MaxContext)), kTokens(last),
			s.PromptTokens, s.OutputTokens, 100*s.HitRatio(), s.CacheWriteTokens, s.Waste.MissedTokens, s.Waste.MissCount, comp, s.Evictions)
	}
	b.WriteString("\n| Setup | Task | Result | Runs | Turns | Cost (USD) | Hit ratio | Compactions | Evictions | Context at each prompt's first call → last call | Note |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range results {
		verdict := "fail"
		switch {
		case r.Skipped:
			verdict = "skipped"
		case r.Passed:
			verdict = "pass"
		}
		var starts []string
		for _, i := range r.RunStarts {
			if i < len(r.ContextTokens) {
				starts = append(starts, kTokens(float64(r.ContextTokens[i])))
			}
		}
		growth := strings.Join(starts, ", ")
		if n := len(r.ContextTokens); n > 0 {
			growth += " → " + kTokens(float64(r.ContextTokens[n-1]))
		}
		comp := 0
		for _, n := range r.Compactions {
			comp += n
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %d | %.4f | %.1f%% | %d | %d | %s | %s |\n",
			r.Config, r.Task, verdict, r.Runs, r.Turns, r.CostUSD, 100*r.HitRatio(), comp, r.Evictions, growth,
			strings.ReplaceAll(oneLine(r.Error), "|", "\\|"))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// kTokens writes a token count in thousands ("12.3k").
func kTokens(n float64) string {
	return fmt.Sprintf("%.1fk", n/1000)
}
