# L.A.R.P. JSON-lines RPC

`larp-rpc` (or `rpc.Serve` in-process) lets another process drive the engine over stdin/stdout. The web UI uses it,
and any language can be the client. Go types are in `core/contract/rpc.go`.

Status: **implemented** (CORE-039; `compact` since CORE-042).

## Framing

- **One JSON object per line, UTF-8, in both directions.** Lines end with `\n`. A trailing `\r` on input is
  tolerated.
- **stdout carries protocol lines only.** Logs go to stderr.
- **The server writes three kinds of line:** `ready` (once, first), `response` (exactly one per command, matched by
  `id`), and `event` (engine events, in order).
- **Commands are processed in arrival order.** Commands that start work (`prompt`, `steer`, `follow_up`, `compact`) respond as
  soon as the work is accepted. The work itself is reported through events.
- **Unknown fields are ignored** in both directions.

```
← {"type":"ready","contractVersion":"1.0.0","capabilities":["prompt","steer","follow_up","abort",…]}
→ {"id":"1","type":"prompt","content":"fix the failing test"}
← {"type":"response","id":"1","command":"prompt","ok":true,"data":{"runId":"run_01"}}
← {"type":"event","event":{"type":"agent_start","seq":1,"ts":1792000000001,"runId":"run_01",…}}
← {"type":"event","event":{"type":"turn_start","seq":2,"ts":1792000000002,"runId":"run_01","turn":1}}
…
← {"type":"event","event":{"type":"agent_end","seq":57,…,"reason":"completed",…}}
```

## Commands

Every command has `id` (string, required, echoed in the response) and `type`.

| `type` | Params | When running | `data` on success |
|---|---|---|---|
| `prompt` | `content`: string or array of text/image blocks | error `busy` | `{"runId"}` |
| `steer` | `content` | queued for the next turn boundary | `{"disposition":"queued"}` or, when idle, `{"disposition":"started","runId"}` |
| `follow_up` | `content` | queued until the agent would stop | same as `steer` |
| `abort` | none | aborts the run | `{"aborted": true}` (`false` when idle) |
| `get_state` | none | allowed | `AgentState` (below) |
| `get_messages` | none | allowed (snapshot) | `{"messages":[…]}` |
| `new_session` | none | error `busy` | `{"sessionId"}` |
| `resume_session` | `sessionId` | error `busy` | `{"sessionId","messageCount"}` |
| `list_sessions` | `limit` (optional) | allowed | `{"sessions":[SessionSummary…]}` |
| `branch` | `entryId` | error `busy` | `{"leafId"}` |
| `fork` | `entryId` | error `busy` | `{"sessionId"}` (the agent switches to the fork) |
| `compact` | none | error `busy` | `{"runId"}`; the run has no turns, only `compaction_start`/`compaction_end` (tokens before and after, and the summary message ID) |
| `set_model` | `model`: `"provider/model"` | error `busy` | `{"model": ModelInfo}` |
| `shutdown` | none | aborts the run first | `{}`; then the server exits |

`AgentState`:

```json
{"running":true,"model":{"id":"mock-1","provider":"mock","contextWindow":200000,"maxOutputTokens":8192,
 "supportsImages":true,"supportsThinking":true},"sessionId":"ses_01","runId":"run_01","messageCount":6,
 "pendingToolCalls":["call_1"],"usage":{"inputTokens":410,"outputTokens":52,"cacheReadTokens":0,
 "cacheWriteTokens":0},"queuedSteering":0,"queuedFollowUp":0}
```

## Errors

A failed command gets `ok: false` and an `error`:

```json
{"type":"response","id":"9","command":"fork","ok":false,"error":{"code":"not_found","message":"no entry e9"}}
```

| `code` | Meaning |
|---|---|
| `parse_error` | The line is not valid JSON. The response `id` is `""`. |
| `unknown_command` | Unrecognized `type` |
| `invalid_params` | Missing or malformed parameters (e.g. empty `content`) |
| `busy` | The command needs an idle agent |
| `not_found` | Unknown session or entry |
| `unsupported` | Not available in this server (e.g. `set_model` with no providers registered) |
| `internal` | Unexpected failure. The server keeps running. |

The server never exits because of a bad line. It exits after `shutdown`, at stdin EOF, or on SIGTERM/interrupt. In
each case it aborts any active run first, so the session stays consistent.

## Events

Event lines wrap engine events unchanged: `{"type":"event","event":{…}}`. See [events.md](events.md) for every type
and the ordering guarantees.

## Running it

```bash
larp-rpc --mock script.json --cwd ./repo          # replay a MockProvider script (no API key needed)
larp-rpc --provider anthropic --model claude-x     # a provider registered in this binary
larp-rpc --memory ...                              # keep sessions in memory instead of $LARP_HOME
larp-rpc --compactor summary ...                   # LLM summaries for compaction (default: digest)
larp-rpc --provider p --model m --record rec.json  # record the model's replies; replay with --mock rec.json
```

Sessions are written as JSONL under `$LARP_HOME/sessions` (or `--home`), unless `--memory` is given. The system
prompt includes `$LARP_HOME/AGENTS.md` and the `AGENTS.md` files from the repository root down to `--cwd` (`CLAUDE.md`
in directories without one). A command's
`response` is always written before the events it causes.

A real provider needs a binary that registers it. Go cannot load providers at runtime, so a `main` package
blank-imports the provider and calls `rpc.Serve` (see contracts.md, "Registering providers").
