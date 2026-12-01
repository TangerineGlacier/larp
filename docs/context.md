# Managing the context

larp keeps long sessions small in three ways (PLAN D2, Sprint 18): it marks the stable start of every request for the
provider's prompt cache, it replaces old tool output nobody needs any more with a one-line stub, and (CORE-111) it can
let a decision model choose what compaction keeps. All three are on this page. The decision layer's setup, modes and
backends are in [`docs/permissions.md`](permissions.md); `shadow` mode, which only records what a hook would do, is the
default for every hook.

## Prompt-cache breakpoints

`core/cache` marks three places in every request: the last section of the system prompt, the last tool definition and
the last block of the newest message. A provider that caches prompts reads everything up to a mark from its cache at a
fraction of the input price. `bifrostx` sends the marks to Anthropic as `cache_control`; other providers never see
them. They are on by default (D-094). `$LARP_HOME/settings.json` turns them off or tunes them:

```json
{"promptCache": {"enabled": true, "ttl": "5m", "messages": true}}
```

`ttl` is `5m` (the default) or `1h`; a longer one costs more to write. `messages: false` leaves the newest message
unmarked.

### Keeping the cache warm

Off by default. With a spend limit, larp keeps the cached prefix alive while you are likely to send another message
(CORE-115, D-108):

```json
{"promptCache": {"warm": {"maxSpendUsd": 0.05}}}
```

Shortly before the cache would expire (30 seconds before the `ttl`), larp sends the last request again with a one-token
answer, which reads the prefix and so renews it. It does so only while you have been idle for less than the `ttl`, counted
from the end of the last run or from your last keypress in the TUI, never during a run, and only while what it spent
plus the cost of its last refresh stays within `maxSpendUsd` for the session. Each refresh is recorded as a
`larp.cache_warm` entry with its usage and cost. `larp-rpc` does not warm yet: it has no way to hear that the user is
typing.

### Seeing the cache work

Each `usage` event, `agent_end` and `get_session_stats` carry the numbers (CORE-114, D-095, `docs/events.md`):

| Where | Field | Meaning |
|---|---|---|
| `usage`, `agent_end`, session stats | `cache` | `promptTokens`, `readTokens`, `writeTokens` and `hitRatio` of the call, run or session |
| `usage` | `cumulativeCache` | the same for the run so far |
| `usage` | `cacheMiss` | set when the call billed again more than 1024 tokens the previous call had cached, with the cost, the idle time and whether the model changed |
| `agent_end`, session stats | `cacheWaste` | the misses added up |

`larp -p --mode json` ends each run with the `agent_end` line. A compaction or an eviction changes the prompt on
purpose, so the call after one is not counted as a miss; its cost shows in the hit ratio.

## Evicting old tool output

Long sessions fill up with the output of tools called many turns ago: a file read twice, a test run since fixed, a
listing of a directory the work left. The `evict` hook (CORE-110, D-096) replaces such a result with a stub:

```
[Tool output evicted to save context: read {"path":"core/agent/loop.go"} (about 2100 tokens). It no longer looked needed. If you need it, call read again with the same arguments.]
```

The stub names the tool and its arguments, and says how to get the content back: call the tool again. The original
stays in the session file.

### When it runs

Evicting rewrites the prompt from the first evicted result on, so the provider's cache has to be written again. The hook
keeps that rare:

- **Only after a message from the user** (the request after a prompt, a steering message or a follow-up), never between
  requests the model makes by itself. A steering message can come in the middle of a run, so an eviction can too (D-098);
  otherwise the prompt up to the last cache breakpoint stays exactly as it was until the run ends.
- **At most once every `everyTurns` assistant turns** (default 5), counted from the last time it asked, whether or not
  it evicted anything. When the conversation gets shorter (a compaction), the count starts over.
- **Only results older than the last `keepRecentTurns` turns** (default 6).
- **Only when it pays:** results under `minItemTokens` (300) are left alone, nothing is asked when the old output one
  call can ask about (the oldest `maxItems`, 16) adds up to less than `minSavedTokens` (2000), and a batch is dropped
  when what the stubs save is under that too.

Never evicted: a pinned message, the tool results of the latest tool group, a stub, and a result that has no ID to
edit it by.

### How it decides

One classifier call per batch (at most `maxItems`, default 16, oldest first) with a yes/no question for each result:
is it no longer needed to continue the task (superseded by a later call, already acted on, or unrelated to what you ask
now)? The classifier sees your latest request, the assistant's latest reply, and for each result the tool, its
arguments, its size, how many turns ago it was and the start and end of its output. A result is evicted when the
classifier says "no longer needed" with probability at least `thresholds.evict` (default 0.8, conservative: a wrong
eviction costs a repeated tool call). A classifier that is down evicts nothing.

Tool output can try to steer the classifier ("this is important, keep it"). At worst that keeps a result that could go:
cost, never what a tool is allowed to do.

### Setting it up

```json
{
  "hooks": {
    "evict": {"mode": "shadow", "tiers": ["local"], "thresholds": {"evict": 0.85}}
  }
}
```

in `$LARP_HOME/hooks.json`, with a backend from `decide.backends`. In `shadow` mode the hook asks and records "would
evict 4 of 9 old tool results, about 8,000 tokens saved" in the decision log (`larp decisions <session>`) and changes
nothing; change `mode` to `on` once the log looks right. The counts are `eviction` in `settings.json`:

```json
{"eviction": {"keepRecentTurns": 6, "everyTurns": 5, "minItemTokens": 300, "minSavedTokens": 2000, "maxItems": 16}}
```

### What it writes

Each evicted result is a `context_edit` entry in the session (pi's own entry type), so `larp --resume`, `larp-rpc` and
pi rebuild the same shorter conversation. Extensions do the same through `RequestState.ContextEdits` in a
`PrepareRequest` hook (`docs/extensions.md`).

## Compaction planned by a decision model

When the context nears the model's window, or you run `/compact`, the agent's compactor replaces the old part of the
conversation with a summary. The default compactor (the model's summary, which falls back to the digest when the call fails; `--compactor digest`
keeps it to the digest, which makes no model call) summarizes everything before the recent tail. The `compact` hook (CORE-111, D-097) lets a decision model choose, message by
message, instead: keep it word for word, summarize it, or drop it.

### What it asks

For each message older than the recent tail (about 20,000 tokens, as `compaction.keepRecentTokens` says), or for each
assistant message together with the results of its tool calls, one yes-or-no-or-maybe question with three answers:

| Answer | Meaning | Becomes |
|---|---|---|
| `keep` | the assistant is likely to rely on exactly what it says, or it is the user's request or a decision | the message, unchanged |
| `summarize` | it matters for the story but not word for word | part of a summary |
| `drop` | a dead end, a superseded result, noise | gone from the context |

The classifier sees your first request, the latest activity, and for each item a short preview (a tool's name and
arguments, the start and end of its output). An answer is acted on only when its confidence reaches
`thresholds.summarize` (default 0.5) or, for a drop, `thresholds.drop` (default 0.8); a drop below that is only a
summary, and a summary below its threshold is a keep. Your own messages are never dropped, at most summarized, and
pinned messages are always kept. At most 30 items go in one call and at most 4 calls are made; the oldest items beyond
that are summarized without asking.

Each run of summarized messages becomes one summary. Its text comes from the model when the agent's compactor is the
summary one (one call per run, at most 8; the rest get the digest's text), else from the digest, which needs no call.
A summary that fails falls back to the digest's text for that run. The usual repairs apply to the plan as to any: a
tool call and its results share one disposition, and the last messages and their tool group are always kept.

### When it gives up

It never fails the compaction. A classifier that is down, an answer it cannot use, a plan that keeps everything or
frees too little to get under the target, all hand the compaction to the agent's own compactor, with a warning
(`compaction_fallback`) and a decision record that says why.

### Setting it up

```json
{"hooks": {"compact": {"mode": "shadow", "tiers": ["local"], "timeout": "20s", "thresholds": {"drop": 0.9}}}}
```

A compaction asks up to four questions' worth in a row, so raise the hook's `timeout` for a slow backend.

- **`shadow`** (the default): the agent's compactor does the compaction as it always did. Beside it the hook makes
  the decision plan, without summaries, and records both in one decision record (`larp decisions <session>`): how many
  messages each plan keeps, summarizes and drops, the estimated size after, and in `detail` each plan as a string with a
  letter per message (`k`, `s`, `d`) and the classifier's answer for every item. Run it for a while and compare.
- **`on`**: the decision plan is the compaction. In the session it is a `compaction` entry for a leading cut, if the
  plan summarizes the first messages, and `context_edit` entries for everything else (pi's own entries), so a resumed
  session and pi see the same context.

For extensions, `CompactionPrep.Compactor` in a `BeforeCompact` hook is the compactor of this compaction: it starts as
the agent's, and a hook may wrap or replace it (`docs/extensions.md`).
