# Routing eval: results

## Run 1 (2026-11-24, commit after CORE-107)

Setup (D-093):

| Tier | Model | Price per million tokens (input / output / cached input) |
|---|---|---|
| small | `prism-ml/Bonsai-27B-gguf:Q1_0`, llama.cpp on Apple silicon (provider `ollama`) | local |
| mid | `openrouter/nvidia/nemotron-3.5-lightning` | $0.07 / $0.20 / catalog |
| frontier | `openrouter/z-ai/glm-5.3` | $0.07 / $1.40 / $0.069 |
| decision backend (escalate, route) | Gemini Decisions API (`type: gemini`), free tier | not counted below |

12 tasks (4 easy, 5 medium, 3 hard), one run each per setup, at most 20 turns and 16,384 output tokens per response,
`--permission-mode off`. Costs are larp's estimates from the catalog's prices. OpenRouter billed $0.254 for the whole
session (smoke tests, the first attempt stopped for the output-token problem below, and this run). Per-run results are
in `testdata/run1-results.jsonl`.

| Setup | Pass rate | Cost (USD) | Tokens | Turns | Escalations | Route decisions | Run errors | Tool errors | Turns by model | Decisions |
|---|---|---|---|---|---|---|---|---|---|---|
| frontier only | 11/12 (92%) | 0.0214 | 195,288 | 64 | 0 | 0 | 0 | 7 | glm-5.3 64 | |
| mid only | 10/12 (83%) | 0.0424 | 803,666 | 151 | 0 | 0 | 0 | 28 | nemotron 151 | |
| mid + escalation | 10/12 (83%) | 0.0408 | 723,205 | 134 | 0 | 0 | 0 | 25 | nemotron 134 | escalate:stay 77 |
| full router | 11/12 (92%) | 0.0367 | 634,261 | 132 | 1 | 12 | 0 | 22 | Bonsai 13, nemotron 103, glm-5.3 16 | escalate:escalate 1, escalate:stay 64, route:mid 10, route:small 2 |

Failures:

| Setup | Failed | How |
|---|---|---|
| frontier only | bank | GLM answered with 5 output tokens after one turn and stopped, without a tool call; looks like a provider glitch, one sample |
| mid only | lru, search | both used all 20 turns |
| mid + escalation | csvtotal, semver | both used all 20 turns; the checker never flagged them |
| full router | semver | used all 20 turns; escalated to GLM once, and still ran out of turns |

What it shows:

- **The machinery works end to end over RPC**: tiers, the route hook (12 decisions, 2 requests to the small tier, which
  answered 13 turns locally), the escalate hook (142 checks, 1 escalation, which moved the run to GLM for 16 turns), cost
  and turn accounting, and the checks.
- **On these tasks the frontier model is the cheapest setup.** GLM-5.3 and Nemotron Lightning cost the same per input
  token, and GLM solved the tasks in 64 turns and 195K tokens where Nemotron took 151 turns and 804K. A mid tier saves
  money only if it is cheaper per *task*, not per token; with this pair it is about twice as expensive.
- **Escalation rarely fires on the failures that happen here.** The mid model's failures were runs that kept trying until
  the turn limit, not ignored test failures or false claims of success, which is what the three questions ask. The
  checker answered "no problem" on 141 of 142 checks. A signal for "stuck" (many turns, the same check failing again)
  would catch these; it is not one of CORE-106's questions.
- **The differences between setups are one task here or there**, within the noise of one run of 12 small tasks. The run
  is a smoke test of the pipeline, not a measurement of routing quality; that needs more tasks, several runs and
  CORE-097's recorded sessions.

Problems found and fixed on the way:

- larp asked for the model's whole output limit (about 940K tokens for GLM-5.3) on every request, as pi does. OpenRouter
  reserves credit for it, so an account with less than about $1.32 could not use the model at all. `--max-output-tokens`
  (both binaries, `rpc.Options`, `app.Config`) now caps it, and bifrostx clamps a cap above a model's limit.
- Gemma 4 31B on Google's free tier, the first mid tier, answered most requests with HTTP 503 and was dropped (D-093).
  The eval keeps what was built for it: a rate limiter for free tiers, longer retries before any content, and reruns
  after transient provider errors.
