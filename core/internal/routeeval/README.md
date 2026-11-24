# Routing eval (CORE-108)

Runs a set of small repository tasks through `larp-rpc`, over the RPC protocol, under several model setups, and reports
pass rate, cost, tokens and turns for each. The default setups are CORE-108's four:

| Setup | Session model | Hooks |
|---|---|---|
| frontier only | `tier:frontier` | none |
| mid only | `tier:mid` | none |
| mid + escalation | `tier:mid` | `escalate` on |
| full router | `tier:mid` | `escalate` and `route` on |

## Tasks

`testdata/tasks/<name>/` holds a Go module with a bug or a stub, its tests, and `task.json`:

```json
{"prompt": "…", "check": ["go", "test", "./..."], "protect": ["sum_test.go"], "difficulty": "easy"}
```

The harness copies the task to a fresh workspace (without `task.json`), sends the prompt, restores the `protect`ed files
(so an agent that edits the tests cannot pass), and runs `check`: exit status 0 passes. `testdata/solutions/<name>/`
holds a reference fix outside the task, so the agent never sees it. `TestTaskSet` checks that every task fails as given
and passes with its fix.

## Running it

The eval is the `eval`-tagged `TestRoutingEval` in `cmd/larp-rpc` (it runs `larp-rpc`'s command in process). It needs a
`settings.json` with `models.tiers` and a decision backend named `decider` for the hooks:

```json
{
  "models": {"tiers": {
    "small": "ollama/prism-ml/Bonsai-27B-gguf:Q1_0",
    "mid": "openrouter/nvidia/nemotron-3.5-lightning",
    "frontier": "openrouter/z-ai/glm-5.3"
  }},
  "decide": {"backends": {"decider": {"type": "gemini", "apiKeyEnv": "GEMINI_API_KEY"}}}
}
```

```bash
cd core
OLLAMA_HOST=http://127.0.0.1:9931 \
LARP_ROUTE_EVAL_SETTINGS=settings.json LARP_ROUTE_EVAL_REPORT=/tmp/route-eval \
  go test -tags eval -count=1 -run TestRoutingEval -timeout 8h -v ./cmd/larp-rpc
```

| Variable | Meaning |
|---|---|
| `LARP_ROUTE_EVAL_REPORT` | where `report.md`, `results.jsonl` and each run's workspace go (required) |
| `LARP_ROUTE_EVAL_SETTINGS` | the `settings.json` above |
| `LARP_ROUTE_EVAL_CONFIGS` | a JSON array of setups (`name`, `model`, `hooks`, `args`) instead of the four above |
| `LARP_ROUTE_EVAL_TASKS` | comma-separated task names (default: all) |
| `LARP_ROUTE_EVAL_SPEND_CAP` | USD after which no further run starts (default 0.75) |
| `LARP_ROUTE_EVAL_LIMITS` | `{"<name>": {"provider": "<real>", "rpm": n, "tpm": n}}`: registers `<name>` as the real provider behind a rate limiter, for free tiers; for example `{"eval-google":{"provider":"google","rpm":30,"tpm":16000}}`, with a tier `eval-google/gemma-4-31b-it` |
| `LARP_ROUTE_EVAL_MAX_TURNS` | turns per run (default 20) |

Runs use `--permission-mode off` in throwaway workspaces (hard deny rules still apply). Free tiers fail now and then:
a rate-limited provider retries a response that failed before any content (4 times, from 15 s), and a run that still
ends in an overload, rate limit or network error is run again from the start (3 times, 2 minutes apart). The report
counts the attempts; their cost counts too.

With only local models (Ollama or llama-server tiers, a local decision backend), no key is needed.

# Context eval (CORE-112)

The same harness measures what context management (PLAN D2) buys on long sessions: relevance eviction (`evict`,
CORE-110) and decision-model compaction (`compact`, CORE-111). It is the `eval`-tagged `TestContextEval` in
`cmd/larp-rpc`.

## Long tasks

`testdata/longtasks/<name>/` holds five Go modules, each a session of five prompts sent one after another to the same
`larp-rpc`, each prompt once the run of the one before has ended: fix a failing test, add two features, make a change
across files, add one more. `task.json` has `prompts` instead of `prompt`, and `hidden` files: acceptance tests for the
later prompts, kept out of the workspace (the agent must not see a stage before it is asked) and copied in, like the
`protect`ed ones, before the check runs after the last prompt. `testdata/longsolutions/<name>/` holds a reference
solution, and `TestLongTaskSet` checks that each task fails as given, passes with it, and hides its hidden files.

| Task | Stages |
|---|---|
| `calc` | right-associative subtraction; `%`; unary minus; variables (`EvalWith`); functions with arity errors |
| `inventory` | items left at zero; `Transfer`; `LowStock`; rename `Qty` to `Quantity`; CSV export |
| `kvstore` | log replay breaks on values with spaces; expiry with a clock; `Keys(prefix)`; `Compact`; transactions |
| `router` | trailing slash; catch-all segments; 405 with `Allow`; middleware; `Routes` and duplicate registration |
| `textwrap` | lines one too long; rune widths; splitting long words; `Justify`; `Bullets` |

## Setups

| Setup | Hooks |
|---|---|
| baseline | none |
| evict | `evict` on |
| compact | `compact` on |
| both | `evict` and `compact` on |
| evict eager | `evict` on, with lower counts: `keepRecentTurns` 4, `everyTurns` 3, `minItemTokens` 100, `minSavedTokens` 600 |

Every setup has the same compaction limit (`LARP_CONTEXT_EVAL_LIMIT`, 12,000 tokens by default, set as `reserveTokens`
below the model's window): the sessions peak near 17K tokens, so a model with a million-token window would otherwise never
compact. The first four setups use the shipped eviction counts (`keepRecentTurns` 6, `everyTurns` 5, `minItemTokens`
300, `minSavedTokens` 2000). On repositories this small most tool results are under 300 tokens (54 of 60 in one
session), so the defaults find enough old output once a session at most; "evict eager" measures eviction when it fires.
The hooks ask the decision backend `decider`.

## Running it

```bash
cd core
set -a; . ../.env; set +a   # OPENROUTER_API_KEY, GEMINI_API_KEY
LARP_CONTEXT_EVAL_REPORT=/tmp/context-eval \
LARP_CONTEXT_EVAL_MODEL=openrouter/deepseek/deepseek-v4.1-flash \
LARP_CONTEXT_EVAL_SETTINGS=settings.json \
  go test -tags eval -count=1 -run TestContextEval -timeout 8h -v ./cmd/larp-rpc
```

with a `settings.json` that names the decision backend:

```json
{"decide": {"backends": {"decider": {"type": "gemini", "apiKeyEnv": "GEMINI_API_KEY"}}}}
```

| Variable | Meaning |
|---|---|
| `LARP_CONTEXT_EVAL_REPORT` | where `report.md`, `results.jsonl` and each session's workspace go (required) |
| `LARP_CONTEXT_EVAL_MODEL` | the session's model, `provider/id`, in the catalog (required) |
| `LARP_CONTEXT_EVAL_SETTINGS` | the `settings.json` above |
| `LARP_CONTEXT_EVAL_SETUPS` | comma-separated setups (default: all five) |
| `LARP_CONTEXT_EVAL_TASKS` | comma-separated task names (default: all) |
| `LARP_CONTEXT_EVAL_LIMIT` | the context limit in tokens (default 12000) |
| `LARP_CONTEXT_EVAL_SESSIONS` | set to keep each session file under its run's home |
| `LARP_CONTEXT_EVAL_SPEND_CAP` | USD after which no session starts (default 1.00) |
| `LARP_CONTEXT_EVAL_MAX_TURNS` | turns per prompt (default 20) |

### Stopping and resuming

Both evals append each result to `results.jsonl` as soon as its run is checked, and start by reading the
`results.jsonl` already in the report directory: a setup and task with a finished result there is not run again
("done earlier"), so an eval stopped part way (by hand, a crash, a spent account) is resumed by running the same
command. A result is finished unless it was skipped or ended in a provider error. To run a task again, delete its line,
or point the eval at a new directory. A run limited to some setups or tasks (`…_SETUPS`, `…_TASKS`) keeps the other
results in `results.jsonl` and in the report.

Once the provider says the account is out of credits (OpenRouter's HTTP 402), the run is not retried and every run
after it is skipped, instead of each waiting out its reruns.

## What it reports

Per setup: pass rate, cost, the number of conversation calls, the mean and largest context per call (the prompt each call
sent: input, cache read and cache write tokens), the mean context the sessions ended with, prompt and output tokens, the
cache hit ratio (cache reads over prompt tokens), cache writes, the cache misses the engine detected (CORE-114),
compactions (and failed ones) and evictions. Per task, the context at the first call of each prompt and at the last
call: the session growing, and what eviction and compaction take off. The results of the runs so far are in
[CONTEXT_REPORT.md](CONTEXT_REPORT.md). `results.jsonl` has every call's context size
(`contextTokens`, with `runStarts` marking each prompt's first call). Compaction summary calls are not counted as
context; their cost is.
