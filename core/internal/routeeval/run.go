package routeeval

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/TangerineGlacier/larp/core/contract"
)

// ServeFunc runs the RPC server with command-line args until stdin closes or ctx is done, as
// larp-rpc's command does.
type ServeFunc func(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error

// Config is one model setup the tasks run under.
type Config struct {
	// Name labels the setup in the report ("frontier only", "full router").
	Name string `json:"name"`
	// Model is the session's model, as --model takes it ("tier:mid" works); empty leaves it out.
	Model string `json:"model,omitempty"`
	// Args are further server flags (tests use --mock).
	Args []string `json:"args,omitempty"`
	// Hooks is the setup's hooks.json; empty for none (every hook in its default shadow mode with
	// no backend, so nothing runs).
	Hooks json.RawMessage `json:"hooks,omitempty"`
	// Settings is merged into Setup.Settings for this setup's runs: objects key by key, anything
	// else replaced. The context eval uses it for the compaction limit and the eviction counts.
	Settings json.RawMessage `json:"settings,omitempty"`
}

// Setup is an eval run.
type Setup struct {
	// Settings is settings.json for every run: the tiers (models.tiers) and the decision
	// backends (decide.backends).
	Settings json.RawMessage
	Configs  []Config
	Tasks    []Task
	Serve    ServeFunc
	// WorkDir holds a workspace and a home per run.
	WorkDir string
	// MaxTurns bounds each run (larp-rpc --max-turns); 0 is the engine's default.
	MaxTurns int
	// MaxOutputTokens caps each response (larp-rpc --max-output-tokens); 0 is the model's limit.
	// OpenRouter reserves credit for the whole cap, so a small balance needs one.
	MaxOutputTokens int
	// Timeout bounds each run, check excluded; 0 means 15 minutes.
	Timeout time.Duration
	// SpendCap stops starting runs once the runs so far cost this much (USD); 0 means no cap.
	SpendCap float64
	// CheckEnv is added to the check command's environment.
	CheckEnv []string
	// Progress receives a line per run; nil discards them.
	Progress io.Writer
	// Reruns is how often a run that ended in a transient provider error (overloaded, rate
	// limit, network) is run again from the start, after RerunWait (default one minute). A
	// provider's capacity is not the model's failure.
	Reruns    int
	RerunWait time.Duration
	// KeepSessions writes each run's session file under its home (larp-rpc without --memory),
	// to read what happened afterwards.
	KeepSessions bool
	// Results receives each result as a JSON line as soon as its run is checked (or skipped), so a
	// run stopped part way keeps what it finished; nil writes nothing.
	Results io.Writer
	// Done are results of an earlier, unfinished eval (read with ReadJSONL) to resume: a setup and
	// task with a finished result there are not run again, and the result is returned in its
	// place (and not written to Results again). A result is finished unless it was skipped or
	// ended in a provider error. Their cost does not count towards SpendCap.
	Done []Result
}

// Result is one task under one setup.
type Result struct {
	Config string `json:"config"`
	Task   string `json:"task"`
	// Passed is the check's verdict; Skipped is a run not started because of the spend cap.
	Passed  bool `json:"passed"`
	Skipped bool `json:"skipped,omitempty"`
	// Reason is the run's end reason, and Error the first fatal error it reported or the
	// harness's own failure, with ErrorCode the error's code.
	Reason    string `json:"reason,omitempty"`
	Error     string `json:"error,omitempty"`
	ErrorCode string `json:"errorCode,omitempty"`
	// Attempts is how many times the run was started (more than 1 after transient errors).
	Attempts int `json:"attempts"`
	// Runs is how many agent runs ended: one per prompt sent (a task with Prompts has several).
	// Turns, Usage and CostUSD are totals over them.
	Runs  int `json:"runs"`
	Turns int `json:"turns"`
	// Usage is the run's usage; CostUSD its cost by the catalog's prices.
	Usage   contract.Usage `json:"usage"`
	CostUSD float64        `json:"costUsd"`
	// Escalations and Routes count the escalate and route decisions acted on (a route decision
	// may choose the session's own tier); ModelTurns counts
	// the assistant messages by "provider/model".
	Escalations int `json:"escalations"`
	Routes      int `json:"routes"`
	// Decisions counts every decision by "hook:action", acted on or not ("escalate:stay").
	Decisions  map[string]int `json:"decisions,omitempty"`
	ModelTurns map[string]int `json:"modelTurns,omitempty"`
	// ToolErrors counts tool calls that returned an error, and Retries provider requests retried
	// after a transient failure (rate limit, overload).
	ToolErrors int   `json:"toolErrors"`
	Retries    int   `json:"retries"`
	DurationMs int64 `json:"durationMs"`
	// FinalText is the start of the run's last assistant text, and StopReason why it stopped.
	FinalText  string `json:"finalText,omitempty"`
	StopReason string `json:"stopReason,omitempty"`
	// CheckOutput is the end of the check's output, for a failed check.
	CheckOutput string `json:"checkOutput,omitempty"`

	// The context eval's measures (CORE-112), from the usage events of conversation calls
	// (compaction summary calls excluded).
	//
	// ContextTokens is the prompt of each call in order (input + cache read + cache write
	// tokens): the context size per turn. RunStarts holds the index in ContextTokens of each
	// run's first call.
	ContextTokens []int64 `json:"contextTokens,omitempty"`
	RunStarts     []int   `json:"runStarts,omitempty"`
	// CacheReadTokens and CacheWriteTokens total the calls'; the hit ratio is read over the sum
	// of ContextTokens.
	CacheReadTokens  int64 `json:"cacheReadTokens"`
	CacheWriteTokens int64 `json:"cacheWriteTokens"`
	// CacheWaste totals the cache misses the engine detected (agent_end's cacheWaste).
	CacheWaste contract.CacheWaste `json:"cacheWaste"`
	// Compactions counts compactions that changed the context, by reason ("threshold",
	// "overflow"); CompactionsFailed those that ended without changing it.
	Compactions       map[string]int `json:"compactions,omitempty"`
	CompactionsFailed int            `json:"compactionsFailed,omitempty"`
	// Evictions counts evict decisions acted on (each replaces one or more tool results).
	Evictions int `json:"evictions"`
	// ContextDecisions are the evict and compact decisions in order, as "hook:action acted|not
	// acted p=… run=… reason (error)", for reading what the hooks did.
	ContextDecisions []string `json:"contextDecisions,omitempty"`

	// The compaction in progress, while reading events.
	compacting  string
	compactFrom int
}

// PromptTokens is the sum of ContextTokens: every token the conversation calls sent.
func (r Result) PromptTokens() int64 {
	var n int64
	for _, t := range r.ContextTokens {
		n += t
	}
	return n
}

// HitRatio is the share of PromptTokens read from the provider's cache; 0 with no calls.
func (r Result) HitRatio() float64 {
	if n := r.PromptTokens(); n > 0 {
		return float64(r.CacheReadTokens) / float64(n)
	}
	return 0
}

// Run runs every task under every setup, in that order, one run at a time, and returns the
// results. It stops early only when ctx is done; a run that fails is a failed result. Once the
// provider says the account is out of credits, the runs left are skipped.
func Run(ctx context.Context, s Setup) ([]Result, error) {
	if s.Serve == nil {
		return nil, errors.New("routeeval: no Serve function")
	}
	if s.Timeout <= 0 {
		s.Timeout = 15 * time.Minute
	}
	done := map[[2]string]Result{}
	for _, r := range s.Done {
		if r.finished() {
			done[[2]string{r.Config, r.Task}] = r
		}
	}
	var enc *json.Encoder
	if s.Results != nil {
		enc = json.NewEncoder(s.Results)
	}
	var results []Result
	add := func(r Result) error {
		results = append(results, r)
		if enc == nil {
			return nil
		}
		if err := enc.Encode(r); err != nil {
			return fmt.Errorf("routeeval: write a result: %w", err)
		}
		return nil
	}
	spent, broke := 0.0, ""
	for _, c := range s.Configs {
		for _, t := range s.Tasks {
			if err := ctx.Err(); err != nil {
				return results, err
			}
			if r, ok := done[[2]string{c.Name, t.Name}]; ok {
				results = append(results, r)
				progress(s.Progress, "%-24s %-22s done earlier", c.Name, t.Name)
				continue
			}
			skip := broke
			if skip == "" && s.SpendCap > 0 && spent >= s.SpendCap {
				skip = fmt.Sprintf("spend cap $%.2f reached", s.SpendCap)
			}
			if skip != "" {
				progress(s.Progress, "%-24s %-22s skipped: %s", c.Name, t.Name, skip)
				if err := add(Result{Config: c.Name, Task: t.Name, Skipped: true, Error: skip}); err != nil {
					return results, err
				}
				continue
			}
			r := runWithReruns(ctx, s, c, t)
			spent += r.CostUSD
			if outOfCredits(r.Error) {
				broke = "the provider account is out of credits"
			}
			if err := add(r); err != nil {
				return results, err
			}
			verdict := "FAIL"
			if r.Passed {
				verdict = "pass"
			}
			progress(s.Progress, "%-24s %-22s %s  turns %2d  $%.4f  esc %d  routes %d  retries %d  %s %s", c.Name, t.Name, verdict, r.Turns, r.CostUSD,
				r.Escalations, r.Routes, r.Retries, (time.Duration(r.DurationMs) * time.Millisecond).Round(time.Second), oneLine(r.Error))
		}
	}
	return results, nil
}

func progress(w io.Writer, format string, args ...any) {
	if w != nil {
		fmt.Fprintf(w, format+"\n", args...)
	}
}

func oneLine(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// transient are the error codes of provider failures that say nothing about the model.
var transient = []string{string(contract.ErrOverloaded), string(contract.ErrRateLimit), string(contract.ErrNetwork)}

// finished reports whether a result from an earlier eval stands: it ran, and did not end in a
// provider error (which says nothing about the setup).
func (r Result) finished() bool {
	return !r.Skipped && r.ErrorCode == "" && !outOfCredits(r.Error)
}

// outOfCredits reports whether an error says the provider account has no credit left. No error
// code says so (OpenRouter answers HTTP 402, classified unknown), so it reads the message.
func outOfCredits(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "http 402") || strings.Contains(m, "insufficient credits") ||
		strings.Contains(m, "available credits") || strings.Contains(m, "insufficient_quota")
}

// runWithReruns runs a task, and runs it again from the start after a transient provider error.
// The cost of the failed attempts counts.
func runWithReruns(ctx context.Context, s Setup, c Config, t Task) Result {
	wait := s.RerunWait
	if wait <= 0 {
		wait = time.Minute
	}
	spent := 0.0
	for attempt := 1; ; attempt++ {
		r := runOne(ctx, s, c, t)
		spent += r.CostUSD
		r.Attempts, r.CostUSD = attempt, spent
		if r.Passed || !slices.Contains(transient, r.ErrorCode) || outOfCredits(r.Error) || attempt > s.Reruns || ctx.Err() != nil {
			return r
		}
		progress(s.Progress, "%-24s %-22s transient %s; running it again in %s", c.Name, t.Name, r.ErrorCode, wait)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return r
		case <-timer.C:
		}
	}
}

// runOne prepares a workspace and a home, runs the task over RPC and checks it.
func runOne(ctx context.Context, s Setup, c Config, t Task) (r Result) {
	r = Result{Config: c.Name, Task: t.Name, ModelTurns: map[string]int{}, Decisions: map[string]int{}}
	start := time.Now()
	defer func() { r.DurationMs = time.Since(start).Milliseconds() }()

	base := filepath.Join(s.WorkDir, slug(c.Name), t.Name)
	ws, home := filepath.Join(base, "workspace"), filepath.Join(base, "home")
	if err := os.RemoveAll(base); err != nil {
		r.Error = err.Error()
		return r
	}
	settings, err := MergeSettings(s.Settings, c.Settings)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	if err := prepare(t, ws, home, settings, c.Hooks); err != nil {
		r.Error = err.Error()
		return r
	}
	args := []string{"--home", home, "--cwd", ws, "--permission-mode", "off"}
	if !s.KeepSessions {
		args = append(args, "--memory")
	}
	if c.Model != "" {
		args = append(args, "--model", c.Model)
	}
	args = append(args, c.Args...)
	if s.MaxTurns > 0 {
		args = append(args, "--max-turns", strconv.Itoa(s.MaxTurns))
	}
	if s.MaxOutputTokens > 0 {
		args = append(args, "--max-output-tokens", strconv.Itoa(s.MaxOutputTokens))
	}
	runCtx, cancel := context.WithTimeout(ctx, s.Timeout)
	defer cancel()
	if err := converse(runCtx, s.Serve, args, t.AllPrompts(), &r); err != nil && r.Error == "" {
		r.Error = err.Error()
	}
	passed, out, err := t.RunCheck(ctx, ws, s.CheckEnv)
	r.Passed = passed
	if err != nil && r.Error == "" {
		r.Error = err.Error()
	}
	if !passed {
		r.CheckOutput = tail(out, 2000)
	}
	return r
}

func prepare(t Task, ws, home string, settings, hooks json.RawMessage) error {
	if err := t.Workspace(ws); err != nil {
		return fmt.Errorf("routeeval: workspace: %w", err)
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if len(settings) > 0 {
		if err := os.WriteFile(filepath.Join(home, "settings.json"), settings, 0o600); err != nil {
			return err
		}
	}
	if len(hooks) > 0 {
		if err := os.WriteFile(filepath.Join(home, "hooks.json"), hooks, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// MergeSettings merges overlay into base: objects key by key, recursively; any other value in
// overlay replaces base's. Either may be empty.
func MergeSettings(base, overlay json.RawMessage) (json.RawMessage, error) {
	if len(overlay) == 0 {
		return base, nil
	}
	if len(base) == 0 {
		return overlay, nil
	}
	var b, o any
	if err := json.Unmarshal(base, &b); err != nil {
		return nil, fmt.Errorf("routeeval: settings: %w", err)
	}
	if err := json.Unmarshal(overlay, &o); err != nil {
		return nil, fmt.Errorf("routeeval: a setup's settings: %w", err)
	}
	return json.Marshal(mergeValue(b, o))
}

func mergeValue(base, overlay any) any {
	bm, ok1 := base.(map[string]any)
	om, ok2 := overlay.(map[string]any)
	if !ok1 || !ok2 {
		return overlay
	}
	for k, v := range om {
		bm[k] = mergeValue(bm[k], v)
	}
	return bm
}

// converse sends each prompt once the run of the one before has ended, and reads events until
// the last run ends, then closes stdin so the server exits. A run that ends in an error or is
// aborted ends the session: the prompts after it are not sent.
func converse(ctx context.Context, serve ServeFunc, args []string, prompts []string, r *Result) error {
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	var stderr strings.Builder
	done := make(chan error, 1)
	go func() {
		err := serve(ctx, args, inR, outW, &lockedWriter{w: &stderr})
		_ = outW.CloseWithError(io.EOF)
		_ = inR.Close()
		done <- err
	}()
	send := func(i int) error {
		line, err := json.Marshal(map[string]string{"id": strconv.Itoa(i + 1), "type": "prompt", "message": prompts[i]})
		if err != nil {
			return err
		}
		go func() { _, _ = inW.Write(append(line, '\n')) }()
		return nil
	}
	if err := send(0); err != nil {
		return err
	}

	ended, next := false, 1
	sc := bufio.NewScanner(outR)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<24)
	for sc.Scan() {
		ol, err := contract.UnmarshalRPCOutLine(sc.Bytes())
		if err != nil {
			continue // a line the harness does not need
		}
		if ol.Response != nil && !ol.Response.Success && r.Error == "" {
			r.Error = "prompt refused: " + ol.Response.Error
		}
		if ol.Event == nil {
			continue
		}
		if !observe(ol.Event.Event, r) {
			continue
		}
		if next == len(prompts) || r.Reason == string(contract.EndError) || r.Reason == string(contract.EndAborted) {
			ended = true
			break
		}
		if err := send(next); err != nil {
			return err
		}
		next++
	}
	_ = inW.Close()
	go func() {
		for sc.Scan() { // drain until the server exits
		}
	}()
	serr := <-done
	_ = outR.Close()
	if !ended {
		if serr == nil {
			serr = ctx.Err()
		}
		if serr == nil {
			serr = errors.New("the server stopped before the run ended")
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			serr = fmt.Errorf("%w: %s", serr, tail(msg, 500))
		}
		return serr
	}
	return nil
}

// observe records what an event says about the run; it reports whether the run ended.
func observe(e contract.Event, r *Result) bool {
	switch e := e.(type) {
	case *contract.MessageEnd:
		if a, ok := e.Message.(*contract.AssistantMessage); ok {
			r.ModelTurns[a.Provider+"/"+a.Model]++
		}
	case *contract.ProviderRetry:
		r.Retries++
	case *contract.ToolExecutionEnd:
		if e.Result.IsError {
			r.ToolErrors++
		}
	case *contract.UsageReport:
		if e.Purpose == "" {
			if len(r.RunStarts) == r.Runs { // the first call of this run
				r.RunStarts = append(r.RunStarts, len(r.ContextTokens))
			}
			u := e.Usage
			r.ContextTokens = append(r.ContextTokens, u.InputTokens+u.CacheReadTokens+u.CacheWriteTokens)
			r.CacheReadTokens += u.CacheReadTokens
			r.CacheWriteTokens += u.CacheWriteTokens
		}
	case *contract.CompactionStart:
		r.compacting, r.compactFrom = e.Reason, e.TokensBefore
	case *contract.CompactionEnd:
		switch {
		case e.Aborted || e.TokensAfter >= r.compactFrom: // a skipped or failed one reports the size it started from
			r.CompactionsFailed++
		default:
			if r.Compactions == nil {
				r.Compactions = map[string]int{}
			}
			r.Compactions[r.compacting]++
		}
	case *contract.DecisionMade:
		r.Decisions[e.Hook+":"+e.Action]++
		if e.Acted && e.Hook == "evict" && e.Action == "evict" {
			r.Evictions++
		}
		if e.Hook == "evict" || e.Hook == "compact" {
			mode := "not acted" // shadow mode, or a decision that keeps things as they are
			if e.Acted {
				mode = "acted"
			}
			d := fmt.Sprintf("%s:%s %s p=%.2f run=%d %s", e.Hook, e.Action, mode, e.Probability, r.Runs+1, e.Reason)
			if e.Error != "" {
				d += " (" + e.Error + ")"
			}
			r.ContextDecisions = append(r.ContextDecisions, d)
		}
		if e.Acted && e.Hook == "escalate" && e.Action == "escalate" {
			r.Escalations++
		}
		if e.Acted && e.Hook == "route" && strings.HasPrefix(e.Action, "route:") {
			r.Routes++
		}
	case *contract.ErrorEvent:
		if e.Fatal && r.Error == "" {
			r.Error, r.ErrorCode = e.Message, e.Code
		}
	case *contract.AgentEnd:
		r.Runs++
		r.Reason, r.Turns, r.Usage = string(e.Reason), r.Turns+e.Turns, r.Usage.Add(e.Usage)
		if w := e.CacheWaste; w != nil {
			r.CacheWaste.MissedTokens += w.MissedTokens
			r.CacheWaste.MissedCost += w.MissedCost
			r.CacheWaste.MissCount += w.MissCount
		}
		if m := e.FinalMessage; m != nil {
			r.StopReason = string(m.StopReason)
			if r.FinalText = m.Content.Text(); len(r.FinalText) > 500 {
				r.FinalText = r.FinalText[:500] + "…"
			}
		}
		if e.Usage.Cost != nil {
			r.CostUSD += e.Usage.Cost.Total
		}
		return true
	}
	return false
}

// lockedWriter serializes writes: the server's logger may write from several goroutines.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

func slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}
