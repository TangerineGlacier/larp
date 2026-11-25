# larp-bench

Measures how well the agent solves small coding tasks, through `headless.RunTask` with LARP's defaults: every built-in
tool (`read`, `write`, `edit`, `ls`, `bash`, `find`, `grep`), LARP's system prompt and `headless.DefaultMaxTurns`. The
benchmark scores LARP as it really runs, not a cut-down version of it.

Two scripted fake models prove that marking works. Real models run through any registered provider, always inside a
Docker sandbox.

## Run it

From `core/`:

```bash
go run ./cmd/larp-bench -model fake-good -runs 5   # must solve 15/15
go run ./cmd/larp-bench -model fake-bad -runs 5    # must solve 0/15
go test ./cmd/larp-bench                           # checks the benchmark itself
LARP_BENCH_DOCKER=1 go test ./cmd/larp-bench       # also checks the Docker sandbox
```

A real model, as `provider/model`, with a record of every attempt:

```bash
docker pull golang:1.27.4
go run ./cmd/larp-bench -model ollama/qwen3-8b-8k -runs 5 -log ../bench-results/qwen3-8b
go run ./cmd/larp-bench -model google/gemini-3.5-flash -runs 1 -pause 10s
```

The provider's key comes from the usual environment variable (for example `GEMINI_API_KEY`). Ollama needs no key.

### Flags

| Flag | Default | Meaning |
|---|---|---|
| `-model` | `fake-good` | `fake-good`, `fake-bad` or `provider/model` |
| `-runs` | 1 | attempts per task |
| `-tasks` | all | comma-separated tasks to run, such as `reverse` or `add,max` |
| `-sandbox` | `docker` for real models, `none` otherwise | `none` or `docker`; real models refuse `none` |
| `-image` | `golang:1.27.4` | Docker image for the sandbox; matches `core/go.mod` |
| `-timeout` | 5m | time limit for the agent on one task |
| `-pause` | 0 | wait between attempts, for providers with request limits |
| `-log` | none | folder for `report.txt` and one JSON record per attempt (`<task>-<run>.json`) |

`-tasks` is useful for re-running only the attempts a run lost, for example after a provider failure.

## How an attempt works

Before scoring anything, the benchmark marks every task's correct answer. If one fails, marking does not work on this
machine and the benchmark stops with an error.

1. The task's broken file is copied into an empty folder as `solution.go`.
2. The agent gets the prompt and works on it through `headless.RunTask`, inside the sandbox (below).
3. Only `solution.go` is copied into a second folder, next to a test the agent never saw.
4. The hidden test is compiled, its source files are deleted, and the test binary runs.
5. The task is solved if `TestHidden` passes and every test finishes. The proof is a code word, new for each marking,
   that only the test binary prints. What the agent claims is ignored.

A compile error that names a source file means a wrong answer. Any other build failure is an error, because then Go
itself is not working.

## The sandbox

Real models run their attempts, and their marking, in Docker containers. Each container:

- shares only one folder: the task folder for the agent, the marking folder for marking;
- has no network, a read-only system (with a 1 GB `/tmp`), 2 GB of memory, 2 CPUs and at most 512 processes;
- drops all Linux capabilities and cannot gain privileges;
- runs Go with `GOPROXY=off`, `GOWORK=off` and `GOTOOLCHAIN=local`.

So the agent may use `bash` (for example `go test`) without reaching the answer key, the hidden test or this machine.
Containers are removed after each attempt, also when it fails.

With `-sandbox none` (fake models only), the agent works in a task folder whose tools refuse any path outside it after
symlinks are resolved, and which refuses commands, so `bash` fails there.

The code word stops answers that print a fake pass. Code written specifically against this marker could still find the
code word inside the test binary; the sandbox is what keeps that harmless.

## What is reported

| Column | Meaning |
|---|---|
| SOLVED | the hidden test passed |
| ENDED | why the run stopped: `completed`, `max_turns`, `timeout`, `aborted`, `error` |
| AGENT MS | agent time in milliseconds, without marking |
| TOKENS IN, TOKENS OUT | tokens used (input includes cached tokens) |
| COST USD | cost of the run (0 for local models) |
| TOOL CALLS | tool calls the agent made |

"Finished without solving" counts runs that completed normally but failed the hidden test. Setup problems that the
benchmark detects, such as an agent that cannot start, a sandbox that cannot start, or a Go installation that cannot
build, stop it with an error instead of being scored as wrong answers.

With fake models the tokens and cost are invented by the script.

## What the tests check

`go test ./cmd/larp-bench` has 15 tests; the two named `TestDocker…` run only with `LARP_BENCH_DOCKER=1` (or a Go image
name). Among them:

- every task's broken code fails and its fixed code passes, in each sandbox;
- bad and cheating answers are marked wrong: code that does not compile, an empty file, the wrong package, exiting
  early, exiting inside the test, printing a fake pass;
- `fake-good` solves 15/15 and `fake-bad` 0/15, also inside Docker;
- the agent cannot reach the answer key through `read`, `ls`, `find`, `grep` or `..`;
- the agent gets every built-in tool, and `find` and `grep` work inside the sandbox;
- the container has no network and cannot see outside its folder;
- `-tasks` runs only the named tasks, and unknown names, bad flags and a sandbox that cannot start are errors;
- `-log` saves the report and every attempt, and no sandbox is left running.

Each new check was also run against a deliberately broken benchmark, to confirm it fails when it should.

## Add a task

Create `tasks/<name>/` with these four files. `go test ./cmd/larp-bench` then checks that the broken code fails and
the fixed code passes; update the expected `3/3` and `0/3` scores in `main_test.go`.

| File | Contents |
|---|---|
| `prompt.txt` | what the agent is told |
| `broken.go.txt` | the code it starts with (`package task`) |
| `fixed.go.txt` | a correct answer, used by `fake-good` |
| `hidden_test.go.txt` | the marking test, named `TestHidden` |

## Results

The tasks: `add`, `max` and `reverse`, each a small Go function with one bug.

### Round 1 (2026-11-23): fake models and first trials

| Model | Runs | Solved | Notes |
|---|---|---|---|
| `fake-good` | 5 per task | 15/15 | marking accepts a correct answer |
| `fake-bad` | 5 per task | 0/15 | marking ignores a false "fixed it" |
| `google/gemini-3.5-flash` | 1 (`add`) | 1/1 | solved, but used the full 5-minute limit; stopped there |
| `ollama/qwen3-8b-8k` | 1 per task | 1/3 | trial on a laptop GPU |

### Round 2 (2026-11-24): local Qwen3 models, all tools

Docker sandbox, 5 attempts per task, LARP's defaults (7 tools, 50 turns). The models are Ollama's `qwen3:8b` and
`qwen3:14b` with `PARAMETER num_ctx 8192`, on an RTX 4060 laptop GPU (8 GB); the 14B model runs partly on the CPU.

| Model | add | max | reverse | Total |
|---|---|---|---|---|
| `ollama/qwen3-8b-8k` | 4/5 | 0/5 | 0/5 | **4/15** |
| `ollama/qwen3-14b-8k` | 1/5 | 4/5 | 2/5 | **7/15** |

The 14B run lost `reverse` attempts 4 and 5 to a provider stream timeout (finding D); they were re-run with
`-tasks reverse -runs 2`. An earlier 8B run that, by mistake, gave the agent only 5 of the 7 tools scored 5/15; it is
not counted.

Why attempts failed:

| Cause | 8B | 14B |
|---|---|---|
| The model stopped with an empty reply before fixing the bug | 6 | 7 |
| `edit` refused because the old text differed only in whitespace | 4 | 0 |
| The fix was incomplete | 1 | 0 |
| Timed out while retrying whitespace-mismatched edits | 0 | 1 |

In 3 failed 8B attempts the model said it had fixed the bug when it had not; marking ignored the claim, as intended.

The empty replies come from the model, not from LARP. A recording proxy between Bifrost and Ollama showed Ollama
itself ending those turns with no text and no tool call. Replaying the recorded requests straight to Ollama in five
ways (exactly as LARP sends them; with plain-string text; Ollama's native API with thinking on, and off; with the
model's earlier thinking sent back) changed how often it happened but never stopped it.

### Findings for LARP

| | Finding | Why |
|---|---|---|
| A | After an empty reply mid-task, send the model one short nudge to continue | The most common failure for both models; untested |
| B | Let `edit` match old text that differs only in whitespace | 4 of the 8B failures |
| C | Give models that are not in `catalog/models.json` a default output limit | Ollama models get none; one replay ran on for about 42k tokens |
| D | Make Bifrost's 2-minute stream idle timeout configurable | Slow local models (the 14B on CPU) can pause longer than that |

## Engine speed baseline: Windows laptop

The seven checks from [docs/perf.md](../../../docs/perf.md), measured on 2026-11-23 at `2e252ab`: Intel i7-13700H,
Windows 11, Go 1.27.4, plugged in, Balanced power plan, other apps open. Seven samples, each in a fresh process.

| Check | Budget | Median | Range | Result |
|---|---|--:|--:|---|
| Read the end of a 100 MB file | < 1 s, < 50 MB heap | 253 ms, 3 MB | 217–293 ms | pass |
| Event bus, 3 subscribers | ≥ 50k events/s | 3.67M/s | 1.94–3.98M/s | pass |
| `bash` printing 1M lines | < 5 s, < 200 MB heap | 650 ms, 15 MB | 595–948 ms | pass |
| 10,000 session appends | < 1 s | 1.26 s | 1.00–1.63 s | **over budget in 7 of 7** |
| Open a ~50 MB session | < 2 s | 0.38 s | 0.37–0.59 s | pass |
| 10,000 events over RPC, including build | completes, in order | 5.06 s | 4.92–5.93 s | pass |
| Edit hint on a 10,000-line file | < 200 ms (test limit) | 19.5 ms | 19.1–20.9 ms | pass |

To compare against this table, start a new process for each sample (`-count=1`, repeated). On this laptop a test
process that ran for more than a few seconds (for example `-count=5`) became 3–4 times slower, probably because of
Windows power management.
