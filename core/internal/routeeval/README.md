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
