# Context eval: results

## Run 1 (2026-11-24, Sprint 18, after CORE-110, CORE-111, CORE-113 and CORE-114)

Setup (README, "Context eval"):

| Role | Model | Price per million tokens (input / output / cached input) |
|---|---|---|
| session | `openrouter/deepseek/deepseek-v4.1-flash` (1M window) | $0.006 / $0.50 / $0.005 |
| session, small subset | `openrouter/anthropic/claude-haiku-5.5` | $0.10 / $0.50 / $0.01 |
| decision backend (evict, compact) | Gemini Decisions API (`type: gemini`), free tier | not counted below |

Five long tasks of five prompts each, one session per task and setup, a context limit of 12,000 tokens, at most 20 turns
per prompt and 16,384 output tokens per response, `--permission-mode off`. Costs are larp's estimates from the catalog's
prices: $0.26 for the DeepSeek matrix, $0.07 for the Haiku subset. Per-session results are in
`testdata/context-run1-deepseek.jsonl` and `testdata/context-run1-haiku.jsonl`.

### DeepSeek V4.1 Flash: 5 tasks × 5 setups

| Setup | Pass rate | Cost (USD) | Calls | Mean context | Max context | Mean last context | Prompt tokens | Output tokens | Cache hit ratio | Compactions | Evictions |
|---|---|---|---|---|---|---|---|---|---|---|---|
| baseline | 5/5 | 0.0456 | 168 | 8.7k | 13.3k | 10.5k | 1,466,645 | 75,732 | 74.1% | 24 | 0 |
| evict | 5/5 | 0.0473 | 228 | 8.9k | 12.3k | 10.6k | 2,038,953 | 73,199 | 75.8% | 33 | 0 |
| compact | 4/5 | 0.0458 | 225 | 9.2k | 13.3k | 11.0k | 2,066,364 | 70,174 | 79.4% | 27 | 0 |
| both | 5/5 | 0.0548 | 188 | 8.8k | 13.5k | 10.1k | 1,650,393 | 92,316 | 74.9% | 25 | 0 |
| evict eager | 5/5 | 0.0683 | 258 | 8.8k | 13.2k | 10.6k | 2,278,706 | 112,466 | 69.5% | 28 | 3 |

Context per call, as each prompt's first call → the session's last call (thousands of tokens):

| Task | baseline | evict | compact | both | evict eager |
|---|---|---|---|---|---|
| calc | 2.5, 7.1, 9.2, 12.6, 11.9 → 11.7 | 2.5, 5.1, 8.1, 9.8, 11.1 → 12.2 | 2.5, 6.9, 8.9, 12.9, 11.4 → 13.3 | 2.5, 7.2, 10.7, 10.6, 11.1 → 11.9 | 2.5, 10.7, 12.0, 9.8, 11.8 → 11.6 |
| inventory | 2.5, 7.3, 8.9, 10.0, 12.2 → 11.0 | 2.5, 5.5, 7.2, 9.2, 11.4 → 10.8 | 2.5, 7.3, 9.0, 9.7, 11.6 → 9.9 (fail) | 2.5, 7.3, 9.2, 10.2, 12.0 → 9.6 | 2.5, 7.6, 10.3, 11.8, 10.7 → 11.9 |
| kvstore | 2.5, 5.9, 9.7, 11.8, 9.1 → 9.7 | 2.5, 10.1, 11.4, 11.1, 11.0 → 9.7 | 2.5, 9.2, 10.4, 10.4, 11.4 → 10.4 | 2.5, 7.8, 11.2, 11.4, 11.0 → 7.3 | 2.5, 9.6, 11.5, 11.2, 11.4 → 10.6 |
| router | 2.5, 5.7, 10.6, 11.6, 11.6 → 10.8 | 2.5, 5.3, 10.1, 11.3, 11.3 → 10.9 | 2.5, 5.3, 8.4, 11.4, 10.4 → 10.6 | 2.6, 5.4, 9.8, 9.9, 10.7 → 11.9 | 2.5, 7.2, 10.9, 10.7, 7.7 → 10.8 |
| textwrap | 2.5, 5.1, 7.2, 11.9, 11.4 → 9.4 | 2.5, 5.6, 7.5, 9.0, 11.5 → 9.6 | 2.5, 5.2, 7.9, 10.6, 9.2 → 10.9 | 2.6, 6.0, 8.0, 11.0, 11.9 → 9.7 | 2.5, 4.7, 7.8, 9.1, 6.2 → 8.1 |

The one failure: `compact/inventory` left a duplicate `encoding/csv` import in `report.go`, so the package did not build.
The session never compacted; it is the model's slip, not the hook's.

### Claude Haiku 5.5: 2 tasks × 2 setups

| Setup | Pass rate | Cost (USD) | Calls | Mean context | Max context | Cache hit ratio | Cache writes | Compactions |
|---|---|---|---|---|---|---|---|---|
| baseline | 2/2 | 0.0299 | 40 | 11.1k | 17.0k | 74.9% | 110,924 | 7 (+5 failed) |
| both | 2/2 | 0.0433 | 45 | 11.2k | 17.7k | 57.7% | 212,668 | 16 (+3 failed) |

Tasks `inventory` and `textwrap`. The breakpoints (CORE-113) reach Anthropic through OpenRouter: cache writes and reads
are reported, and the hit ratio is in line with DeepSeek's automatic caching.

### What the hooks decided

| | DeepSeek compact | DeepSeek both | Haiku both |
|---|---|---|---|
| decision plans used | 20 (about 12.4K → 10.3K each) | 20 (12.5K → 10.2K) | 0 |
| fell back: "the plan frees too little" | 10 (plan left 12.8K on average) | 6 (14.2K) | 16 (15.7K) |
| eviction looks | – | 4, all kept | 1, kept |

Eviction with the shipped counts (`everyTurns` 5, `minItemTokens` 300, `minSavedTokens` 2000) looked 7 times in 10
DeepSeek sessions and evicted nothing: on repositories this small there are rarely 2,000 tokens of old tool output in
results of 300 tokens or more. With the eager counts it looked 17 times and evicted 3 times, 680 to 1,458 tokens each
(reads of files edited since, and an edit), at p 0.85 to 0.91. In all three sessions the model later read the evicted
files again. They were files it was still changing, which it rereads in the other setups too, so this is not clearly
caused by the eviction, but it does mean the evictions saved less than they counted.

## What it shows

- **Neither hook changes the pass rate.** 24 of 25 DeepSeek sessions and all 4 Haiku sessions passed; the one failure
  had nothing to do with context. Eviction and decision compaction did not lose anything the model needed, which is
  the risk D-096 and D-097 guarded against.
- **Neither hook makes the context smaller here.** Mean context per call is 8.7K to 9.2K in every setup, because at a
  12K limit compaction runs every few turns under all of them, the baseline's own digest compactor included (24
  compactions in 5 sessions). The limit, not the hooks, sets the size.
- **Decision compaction keeps too much to be worth its fallbacks.** A third of its DeepSeek plans, and every Haiku plan,
  would have left the context above the limit, so the digest compactor did the work after a classifier call. The plans
  it did use freed about 2K tokens, so the next compaction came soon after. On Haiku that meant twice the compactions
  of the baseline, twice the cache writes, a hit ratio of 58% against 75%, and 45% more cost. The plan needs to aim
  below the limit (at the recent tail's size, as the digest does), not just under it.
- **Eviction pays only with large tool output.** The shipped counts are tuned not to break the cache for small gains,
  and on these tasks there was never enough to gain. The eager counts evicted once in three of five sessions, about a
  tenth of one call's context each time, and the setup cost the most, in more turns rather than cache: its sessions
  ran 258 calls against 168. That is one session per task, within the noise: turns per session ranged from 32 to 57 on the
  same task across setups.
- **The cache holds up under both hooks.** Hit ratios are 70% to 79% on DeepSeek in every setup. The cache misses the
  engine detected (CORE-114) are not compared here: the sessions rebuilt after the stop (below) have none recorded,
  and DeepSeek's automatic caching misses on its own (14 misses in a session with no eviction).
- **The differences between setups are one session's worth of turns.** Like the routing eval's first run, this is a
  test of the pipeline and a first look, not a measurement: what D2 buys needs sessions long enough to outgrow the
  limit many times over, with larger tool output (whole files, long test logs), and several runs per setup.

Recommendation (D-099): keep `evict` and `compact` in shadow mode by default, and make decision compaction aim at the
recent tail's size before it is turned on anywhere.

## How the run went

- **The account ran out of credit twice.** The first time, the eval took OpenRouter's HTTP 402 for a network failure
  and retried one session for an hour; it was stopped with 20 sessions done, and lost them all, because the results
  were written only at the end. The harness now appends each result as it comes, resumes from the `results.jsonl` in
  its directory, and stops starting sessions once the provider says the account is out of credits (README, "Stopping
  and resuming").
- **15 sessions are rebuilt** from their kept session files: baseline, evict, compact and both on `calc`, `inventory`,
  `router` and `textwrap`, except `both/router`. Their turns and cost match the log exactly. A session file does not
  record failed compactions, the cache-miss detector's waste, tool errors or the check's output, so those are zero in
  those rows.
- **`kvstore` was broken, and was run again for every setup.** Its hidden `TestBatch` called `s.Get` inside the
  transaction, which the prompt never asked to work, so a Batch that holds the store's lock deadlocked (three setups);
  and its hidden tests were named like the ones the agent writes (`TestBatch`, `TestKeys`), so the package did not
  build (one setup). Prompt 5 now says fn may call the store's methods, the hidden tests of every task are named
  `TestAccept…`, and `TestLongTaskSet` checks the names. All five setups pass the fixed task.
- **The Haiku subset predates two harness changes**: its decision lines say "shadow" where the current harness says
  "not acted", and it was not run again on the fixed tasks (`inventory` and `textwrap` did not change in substance;
  their hidden tests were renamed).
