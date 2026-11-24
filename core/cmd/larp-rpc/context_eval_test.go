//go:build eval

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/TangerineGlacier/larp/core/bifrostx"
	"github.com/TangerineGlacier/larp/core/catalog"
	"github.com/TangerineGlacier/larp/core/internal/routeeval"
)

// TestContextEval is the live context eval (CORE-112): the long-session tasks under four setups
// (baseline, eviction on, decision compaction on, both on), each session in one larp-rpc with
// its prompts sent one after another. It writes report.md (the context report) and
// results.jsonl (with every call's context size); results.jsonl gets each result as its session
// ends, and a run started again on the same directory resumes: it runs only what has no finished
// result there. Configure it with:
//
//	LARP_CONTEXT_EVAL_REPORT    directory for the report (required)
//	LARP_CONTEXT_EVAL_MODEL     the session's model, provider/id (required), e.g.
//	                            openrouter/deepseek/deepseek-v4.1-flash
//	LARP_CONTEXT_EVAL_SETTINGS  settings.json for every run, with a decision backend named
//	                            "decider" for the evict and compact hooks
//	LARP_CONTEXT_EVAL_SETUPS    comma-separated setups to run; default baseline,evict,compact,both,
//	                            evict eager
//	LARP_CONTEXT_EVAL_TASKS     comma-separated task names; default all
//	LARP_CONTEXT_EVAL_LIMIT     the context limit compaction keeps to, in tokens; default 12000
//	                            (the sessions peak near 17K, so a larger limit never compacts)
//	LARP_CONTEXT_EVAL_SPEND_CAP USD after which no session starts; default 1.00
//	LARP_CONTEXT_EVAL_MAX_TURNS per prompt; default 20
//	LARP_CONTEXT_EVAL_SESSIONS  set to keep each session file under its run's home
//
// See core/internal/routeeval/README.md.
func TestContextEval(t *testing.T) {
	reportDir, model := os.Getenv("LARP_CONTEXT_EVAL_REPORT"), os.Getenv("LARP_CONTEXT_EVAL_MODEL")
	if reportDir == "" || model == "" {
		t.Skip("LARP_CONTEXT_EVAL_REPORT or LARP_CONTEXT_EVAL_MODEL is not set")
	}
	info, ok := catalog.Find(model)
	if !ok || info.ContextWindow <= 0 {
		t.Fatalf("%s is not in the catalog, or has no context window", model)
	}
	var settings json.RawMessage
	if path := os.Getenv("LARP_CONTEXT_EVAL_SETTINGS"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		settings = data
	}
	num := func(name string, def float64) float64 {
		v := os.Getenv(name)
		if v == "" {
			return def
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		return f
	}
	limit := int(num("LARP_CONTEXT_EVAL_LIMIT", 12000))
	if limit <= 0 || limit >= info.ContextWindow {
		t.Fatalf("LARP_CONTEXT_EVAL_LIMIT %d is outside the model's window (%d)", limit, info.ContextWindow)
	}
	bifrostx.SetDefault(bifrostx.New(bifrostx.Config{MaxRetries: 6, RetryBaseDelay: 5 * time.Second, Models: catalog.Lookup}))

	configs := ContextConfigs(model, info.ContextWindow-limit)
	if names := os.Getenv("LARP_CONTEXT_EVAL_SETUPS"); names != "" {
		want := strings.Split(names, ",")
		configs = slices.DeleteFunc(configs, func(c routeeval.Config) bool { return !slices.Contains(want, c.Name) })
	}
	tasks, err := routeeval.LoadTasks("../../internal/routeeval/testdata/longtasks")
	if err != nil {
		t.Fatal(err)
	}
	if names := os.Getenv("LARP_CONTEXT_EVAL_TASKS"); names != "" {
		want := strings.Split(names, ",")
		tasks = slices.DeleteFunc(tasks, func(t routeeval.Task) bool { return !slices.Contains(want, t.Name) })
	}
	done, out := resumeResults(t, reportDir)
	results, err := routeeval.Run(context.Background(), routeeval.Setup{
		Settings: settings, Configs: configs, Tasks: tasks, Serve: rpcServe,
		WorkDir: filepath.Join(reportDir, "runs"), MaxTurns: int(num("LARP_CONTEXT_EVAL_MAX_TURNS", 20)),
		Timeout: 60 * time.Minute, SpendCap: num("LARP_CONTEXT_EVAL_SPEND_CAP", 1.0),
		Reruns: 3, RerunWait: 2 * time.Minute, MaxOutputTokens: 16384, KeepSessions: os.Getenv("LARP_CONTEXT_EVAL_SESSIONS") != "",
		Results: out, Done: done,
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
	write("report.md", func(f *os.File) error {
		fmt.Fprintf(f, "Model `%s`, context limit %d tokens.\n\n", model, limit)
		return routeeval.WriteContextReport(f, results)
	})
	data, _ := os.ReadFile(filepath.Join(reportDir, "report.md"))
	t.Logf("\n%s", data)
}
