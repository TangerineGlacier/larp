# Managing the context

larp keeps long sessions small in three ways (PLAN D2, Sprint 18): it marks the stable start of every request for the
provider's prompt cache, it replaces old tool output nobody needs any more with a one-line stub, and (CORE-111) it can
let a decision model choose what compaction keeps. This page covers the first two. The decision layer's setup, modes and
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

- **Only at the start of a run** (the request after a prompt, a steering message or a follow-up), never in the middle of
  one. Until the run ends, the prompt up to the last cache breakpoint stays exactly as it was.
- **At most once every `everyTurns` assistant turns** (default 5), counted from the last time it asked, whether or not
  it evicted anything.
- **Only results older than the last `keepRecentTurns` turns** (default 6).
- **Only when it pays:** results under `minItemTokens` (300) are left alone, nothing is asked when the old output adds up
  to less than `minSavedTokens` (2000), and a batch is dropped when what the stubs save is under that too.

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
