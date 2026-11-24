//go:build eval

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/contract"
	"github.com/TangerineGlacier/larp/core/internal/routeeval"
)

// TestRoutingEval is the live routing eval (CORE-108). It runs the task set under each setup
// through larp-rpc and writes report.md and results.jsonl. Configure it with:
//
//	LARP_ROUTE_EVAL_REPORT    directory for the report (required)
//	LARP_ROUTE_EVAL_SETTINGS  settings.json for every run: models.tiers and decide.backends
//	                          (the default setups' hooks ask the backend named "decider")
//	LARP_ROUTE_EVAL_CONFIGS   JSON array of routeeval.Config; default: frontier only, mid only,
//	                          mid with escalation, the full router
//	LARP_ROUTE_EVAL_TASKS     comma-separated task names; default: all
//	LARP_ROUTE_EVAL_SPEND_CAP USD after which no run starts; default 0.75
//	LARP_ROUTE_EVAL_LIMITS    JSON {"<name>": {"provider": "<real>", "rpm": n, "tpm": n}}: registers
//	                          <name> as <real> behind a rate limiter (free tiers)
//	LARP_ROUTE_EVAL_MAX_TURNS per run; default 20
//
// Example (see core/internal/routeeval/README.md):
//
//	LARP_ROUTE_EVAL_REPORT=/tmp/route LARP_ROUTE_EVAL_SETTINGS=settings.json \
//	  go test -tags eval -run RoutingEval -timeout 6h -v ./cmd/larp-rpc
func TestRoutingEval(t *testing.T) {
	reportDir := os.Getenv("LARP_ROUTE_EVAL_REPORT")
	if reportDir == "" {
		t.Skip("LARP_ROUTE_EVAL_REPORT is not set")
	}
	var settings json.RawMessage
	if path := os.Getenv("LARP_ROUTE_EVAL_SETTINGS"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		settings = data
	}
	registerLimited(t, os.Getenv("LARP_ROUTE_EVAL_LIMITS"))
	// Free tiers answer "overloaded" now and then: retry longer than the default before failing.
	bifrostx.SetDefault(bifrostx.New(bifrostx.Config{MaxRetries: 6, RetryBaseDelay: 5 * time.Second, Models: catalog.Lookup}))

	configs := defaultConfigs()
	if raw := os.Getenv("LARP_ROUTE_EVAL_CONFIGS"); raw != "" {
		configs = nil
		if err := json.Unmarshal([]byte(raw), &configs); err != nil {
			t.Fatalf("LARP_ROUTE_EVAL_CONFIGS: %v", err)
		}
	}
	tasks, err := routeeval.LoadTasks("../../internal/routeeval/testdata/tasks")
	if err != nil {
		t.Fatal(err)
	}
	if names := os.Getenv("LARP_ROUTE_EVAL_TASKS"); names != "" {
		want := strings.Split(names, ",")
		tasks = slices.DeleteFunc(tasks, func(t routeeval.Task) bool { return !slices.Contains(want, t.Name) })
	}
	spendCap := 0.75
	if v := os.Getenv("LARP_ROUTE_EVAL_SPEND_CAP"); v != "" {
		if spendCap, err = strconv.ParseFloat(v, 64); err != nil {
			t.Fatalf("LARP_ROUTE_EVAL_SPEND_CAP: %v", err)
		}
	}
	maxTurns := 20
	if v := os.Getenv("LARP_ROUTE_EVAL_MAX_TURNS"); v != "" {
		if maxTurns, err = strconv.Atoi(v); err != nil {
			t.Fatalf("LARP_ROUTE_EVAL_MAX_TURNS: %v", err)
		}
	}
	done, out := resumeResults(t, reportDir)
	results, err := routeeval.Run(context.Background(), routeeval.Setup{
		Settings: settings, Configs: configs, Tasks: tasks, Serve: rpcServe,
		WorkDir: filepath.Join(reportDir, "runs"), MaxTurns: maxTurns, Timeout: 30 * time.Minute, SpendCap: spendCap,
		Reruns: 3, RerunWait: 2 * time.Minute, MaxOutputTokens: 16384, Results: out, Done: done,
		CheckEnv: []string{"GOWORK=off", "GOFLAGS=", "GOTOOLCHAIN=local", "GOPROXY=off"}, Progress: testWriter{t},
	})
	_ = out.Close()
	if err != nil {
		t.Error(err)
	}
	// The report covers the earlier results too: a run of some setups or tasks keeps the others.
	results = routeeval.Merge(done, results)
	write := func(name string, fn func(f *os.File) error) {
		f, err := os.Create(filepath.Join(reportDir, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := fn(f); err != nil {
			t.Fatal(err)
		}
	}
	write("results.jsonl", func(f *os.File) error { return routeeval.WriteJSONL(f, results) })
	write("report.md", func(f *os.File) error { return routeeval.WriteReport(f, results) })
	data, _ := os.ReadFile(filepath.Join(reportDir, "report.md"))
	t.Logf("\n%s", data)
}

// defaultConfigs are CORE-108's four setups. The hooks ask the backend named "decider".
func defaultConfigs() []routeeval.Config {
	escalate := `"escalate":{"mode":"on","tiers":["decider"]}`
	route := `"route":{"mode":"on","tiers":["decider"]}`
	return []routeeval.Config{
		{Name: "frontier only", Model: "tier:frontier"},
		{Name: "mid only", Model: "tier:mid"},
		{Name: "mid + escalation", Model: "tier:mid", Hooks: json.RawMessage(`{"hooks":{` + escalate + `}}`)},
		{Name: "full router", Model: "tier:mid", Hooks: json.RawMessage(`{"hooks":{` + escalate + `,` + route + `}}`)},
	}
}

// registerLimited registers each rate-limited provider name of LARP_ROUTE_EVAL_LIMITS.
func registerLimited(t *testing.T, raw string) {
	if raw == "" {
		return
	}
	var limits map[string]struct {
		Provider string `json:"provider"`
		RPM      int    `json:"rpm"`
		TPM      int    `json:"tpm"`
	}
	if err := json.Unmarshal([]byte(raw), &limits); err != nil {
		t.Fatalf("LARP_ROUTE_EVAL_LIMITS: %v", err)
	}
	for name, l := range limits {
		limiter := routeeval.NewLimiter(routeeval.Limit{RPM: l.RPM, TPM: l.TPM})
		real := l.Provider
		contract.RegisterProvider(name, func(model string) (contract.Provider, error) {
			p, err := contract.OpenProvider(real, model)
			if err != nil {
				return nil, err
			}
			return routeeval.NewLimited(p, name, limiter), nil
		})
	}
}

// resumeResults makes reportDir and reads the results.jsonl an earlier, stopped eval left there, to
// resume it (routeeval.Setup.Done), and opens the file to append each new result to as it comes.
// The eval rewrites the file with every result at the end.
func resumeResults(t *testing.T, reportDir string) ([]routeeval.Result, *os.File) {
	t.Helper()
	if err := os.MkdirAll(reportDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(reportDir, "results.jsonl")
	var done []routeeval.Result
	if f, err := os.Open(path); err == nil {
		done, err = routeeval.ReadJSONL(f)
		_ = f.Close()
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("resuming: %d results in %s", len(done), path)
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	return done, out
}

type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimRight(string(p), "\n"))
	return len(p), nil
}
