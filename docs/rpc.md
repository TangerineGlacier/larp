# L.A.R.P. JSON-lines RPC

`larp-rpc` (or `rpc.Serve` in-process) lets another process drive the engine over stdin/stdout. The web UI uses it,
and any language can be the client. Go types are in `core/contract/rpc.go`.

Status: **pi's command and response shape** (CORE-066, D-055; contract 2.0.0). The command names, parameters and
response envelope follow `modes/rpc/rpc-types.ts` in pi at commit `ab74d4624`. The events stay larp's own flat
stream (D-003), so pi's own RPC clients do not work against larp unchanged. The commands in pi's list that are
not implemented yet arrive in CORE-067 and CORE-068 and are marked below.

## Framing

- **One JSON object per line, UTF-8, in both directions.** Lines end with `\n`. A trailing `\r` on input is
  tolerated.
- **stdout carries protocol lines only.** Logs go to stderr.
- **The server writes three kinds of line:** `ready` (once, first; a larp extra), `response` (one per command),
  and engine events, **written bare** as pi does: the line is the event object, and its `type` is the event type
  (`agent_start`, `text_delta`, …).
- **Commands are processed in arrival order.** Commands that start work (`prompt`, `steer`, `follow_up`, `compact`)
  respond as soon as the work is accepted. The work itself is reported through events. A command's `response` is
  always written before the events it causes.
- **`id` is optional.** When a command has one, the response echoes it.
- **Unknown fields are ignored** in both directions.

```
← {"type":"ready","contractVersion":"2.0.0","capabilities":["prompt","steer","follow_up","abort",…]}
→ {"id":"1","type":"prompt","message":"fix the failing test"}
← {"type":"response","id":"1","command":"prompt","success":true,"data":{"disposition":"started","runId":"run_01"}}
← {"type":"agent_start","seq":1,"ts":1792000000001,"runId":"run_01",…}
← {"type":"turn_start","seq":2,"ts":1792000000002,"runId":"run_01","turn":1}
…
← {"type":"agent_end","seq":57,…,"reason":"completed",…}
```

## Commands

Every command has `type` and an optional `id`. Parameters are pi's.

| `type` | Params | When running | `data` on success |
|---|---|---|---|
| `prompt` | `message`, `images?`, `streamingBehavior?` (`"steer"` or `"followUp"`) | with `streamingBehavior` it is queued, otherwise error `busy` | `{"disposition":"started"\|"queued","runId"}` |
| `steer` | `message`, `images?` | queued for the next turn boundary | `{"disposition":"queued","runId"}` or, when idle, `{"disposition":"started","runId"}` |
| `follow_up` | `message`, `images?` | queued until the agent would stop | same as `steer` |
| `abort` | none | aborts the run | `{"aborted": true}` (`false` when idle) |
| `get_state` | none | allowed | `AgentState` (below) |
| `get_messages` | none | allowed (snapshot) | `{"messages":[…]}` |
| `new_session` | `parentSession?` | error `busy` | `{"cancelled":false,"sessionId"}` |
| `switch_session` | `sessionPath`: a session file path (or, for stores without files, the session ID) | error `busy` | `{"cancelled":false,"sessionId","messageCount"}` |
| `fork` | `entryId`: a user message | error `busy` | `{"text","cancelled":false,"sessionId"}`; the agent switches to the fork |
| `compact` | `customInstructions?` | error `busy` | `{"runId"}`; the run has no turns, only `compaction_start`/`compaction_end` (tokens before and after, and the summary message ID) |
| `set_model` | `provider`, `modelId` | error `busy` | the model, as pi's `Model` JSON |
| `get_available_models` | none | allowed | `{"models":[ModelInfo…]}`: `Options.Models`, or only the current model |
| `cycle_model` | none | error `busy` | `ModelCycleResult` `{"model","thinkingLevel","isScoped":false}`, or `null` with fewer than two models |
| `set_thinking_level` | `level`: `off`, `minimal`, `low`, `medium`, `high`, `xhigh` or `max` | error `busy` | none; the level is clamped to what the model supports and recorded as a `thinking_level_change` entry |
| `cycle_thinking_level` | none | error `busy` | `{"level"}`, or `null` when the model does not reason |
| `get_available_thinking_levels` | none | allowed | `{"levels":[…]}`: `["off"]` for a model that does not reason, else `off` to `high` |
| `get_session_stats` | none | allowed | `SessionStats` (below) |
| `clone` | none | error `busy` | `{"cancelled":false,"sessionId"}`; the whole current branch is copied to a new session and the agent switches to it |
| `get_fork_messages` | none | allowed | `{"messages":[{"entryId","text"}…]}`: the user messages of the session, the points `fork` can start from |
| `get_entries` | `since?`: an entry ID | allowed | `{"entries":[…],"leafId"}`: every entry (after `since`, when given) in file order; `leafId` is `null` for an empty session; error `not_found` for an unknown `since` |
| `get_tree` | none | allowed | `{"tree":[SessionTreeNode…],"leafId"}`: entries by parent, children oldest first, with each entry's label |
| `get_last_assistant_text` | none | allowed | `{"text"}`: the text of the latest assistant message, or `null` |
| `set_session_name` | `name` | allowed | none; an empty name is `invalid_params` |
| `clear_queue` | none | allowed | `{"steering":[…],"followUp":[…]}`: the texts that were queued |
| `set_steering_mode`, `set_follow_up_mode` | `mode`: `"all"` or `"one-at-a-time"` | allowed | none; the default is `one-at-a-time`, as in pi |
| `set_auto_compaction` | `enabled` | allowed | none; turns threshold compaction on or off (overflow and manual compaction always work) |
| `set_permission_mode` | `permissionMode`: `"ask"`, `"auto"` or `"off"` | allowed | `{"mode"}`: the mode now in effect, for every session of the server (a larp extra). `ask` asks the client (`extension_ui_request`) before any call that is not a read, `auto` lets the classifier decide (until it exists, asks), `off` asks nothing; hard deny rules apply in every mode. `unsupported` when the server has no permission layer, `invalid_params` for another value. `larp-rpc --permission-mode` sets the first value (default `ask`). |
| `set_auto_retry`, `abort_retry` | `enabled` (for `set_auto_retry`) | allowed | none; passed to a provider that retries on its own (`RetryController`) and remembered otherwise |
| `bash` | `command`, `excludeFromContext?` | allowed | `BashResult` `{"output","exitCode?","cancelled","truncated","fullOutputPath?"}`, sent when the command ends |
| `abort_bash` | none | allowed | none; cancels the running user commands |
| `get_commands` | none | allowed | `{"commands":[RPCSlashCommand…]}`: one `skill:<name>` per skill (source `skill`); a `prompt`, `steer` or `follow_up` starting with `/skill:<name>` sends the skill's instructions followed by the rest of the text (CORE-086) |
| `list_sessions` | `limit?` | allowed | `{"sessions":[SessionSummary…]}` |
| `branch` | `entryId` | error `busy` | `{"leafId"}` |
| `shutdown` | none | aborts the run first | `{}`; then the server exits |

`list_sessions`, `branch` and `shutdown` are larp's own. `resume_session` is gone: use pi's `switch_session`.

**Differences from pi that matter to a client:**

- `prompt`, `steer` and `follow_up` data carries `runId` as well as `disposition`, and `steer`/`follow_up` can answer
  `started` when the agent was idle (pi starts a run there too, but reports it differently).
- `compact` answers when the work is accepted, not when it is done. Pi's `CompactionResult` arrives as the
  `compaction_end` event.
- `fork` returns the text of the user message it forked before, as pi does: the new session holds the conversation
  up to that message, and the client edits and resends the text. Forking at the first message gives an empty session
  whose header names its parent. `fork` at a message that is not a user message fails with `invalid_params`.
- `new_session` and `switch_session` always answer `cancelled: false` for now (nothing can cancel them yet).
- `abort` carries `{"aborted"}`, which pi does not.
- `get_state` answers with pi's `RpcSessionState` (`steeringMode`, `followUpMode` and `autoCompactionEnabled` included).
- The queue modes, auto-compaction and auto-retry settings belong to the connection: they survive `new_session`,
  `switch_session`, `fork` and `clone`.
- `bash` runs on its own, so the server keeps reading commands meanwhile (`abort_bash` can reach it) and the response
  comes when the command ends. Its output is cut to the bash tool's limits (the full text is saved to `fullOutputPath`).
  The command is recorded as a `bashExecution` message and the model sees it on its next request unless
  `excludeFromContext` is set. While a run is active the message is held back until the run ends. Pi's
  `bash_execution_update` streaming has no larp event, so the output arrives only in the response.
- `ClearedQueue`, `QueueMode` and `RetryController` are the Go types behind these commands.
- Not implemented: `export_html` (not a goal) and, of pi's `extension_ui_request` methods, everything but `select` and
  `confirm` (see [Approvals](#approvals-extension-ui-messages)). `cycle_model` has no scoped models, and `xhigh`/`max` are accepted
  but clamped to `high`, because `ModelInfo` has no per-model level map yet.

## Approvals (extension UI messages)

A hook can ask the user to approve a tool call (`BeforeDecision.Ask`, [contracts.md](contracts.md#approvals)). Over RPC
the client is the user: the server writes pi's `extension_ui_request`, and the client answers with
`extension_ui_response`. A client written for pi's RPC mode already knows both. The server lists
`extension_ui_response` in the `ready` capabilities.

- **`select`** is used when "allow always" is offered (the request carries a rule); **`confirm`** when it is not.

```
← {"type":"extension_ui_request","id":"ui_1","method":"select","title":"Run a shell command?\nThe command deletes a directory.\nbash {\"command\":\"rm -rf build\"}","options":["Allow once","Allow always","Deny"],"timeout":300000,"toolCallId":"call_1","toolName":"bash","args":{"command":"rm -rf build"},"tier":"high","rule":"Bash(rm -rf build)"}
→ {"type":"extension_ui_response","id":"ui_1","value":"Allow always"}

← {"type":"extension_ui_request","id":"ui_2","method":"confirm","title":"Run echo?","message":"it prints text\necho {\"text\":\"hi\"}","timeout":300000,"toolCallId":"call_2","toolName":"echo","args":{"text":"hi"}}
→ {"type":"extension_ui_response","id":"ui_2","confirmed":true}
```

- **Answers.** For `select`, `value` is one of the listed `options` (the machine names `allow_once`, `allow_always` and
  `deny` work too). For `confirm`, `confirmed: true` allows the call once and `false` denies it. `cancelled: true` denies,
  for either. A `value` that is not listed, or an answer with none of the three fields, denies the call and is
  reported as `by: "error"` in `approval_resolved`.
- **Extras** (larp's; pi clients ignore them). In the request: `toolCallId`, `toolName`, `args`, `tier` (`low`, `medium`,
  `high`) and `rule`, for a richer dialog than `title` alone. In the response: `message`, a note to the model that goes with
  a denial, and `rule`, which replaces the rule that "allow always" adds.
- **Timeout.** `timeout` is the milliseconds the user has (`--approval-timeout`, default five minutes, a negative value for
  none). A client that never answers hits it: the call is denied, the model is told the user did not answer
  (`approval_resolved` has `by: "timeout"`), and a late answer is ignored. An answer to a question that is not pending is ignored,
  as in pi, and an `extension_ui_response` never gets a `response` line.
- **Abort.** `abort` while a question is open cancels it: the call is answered as aborted (`by: "abort"`). The client
  should close its dialog when it sees `approval_resolved` for the call (or `agent_end`).
- **Order.** Questions come one at a time, in tool-call order. The `approval_request` and `approval_resolved` events
  ([events.md](events.md)) report the same asks, for clients that want to show what happened.
- **Go types:** `RPCExtensionUIRequest` and `RPCExtensionUIResponse`; `RPCOutLine.UIRequest` is a decoded request.
- **Subagents.** `larp-rpc` builds its extensions with the TUI's (`app.BuildExtensions`, TUI-012), so its agents have the
  `subagent` tool and the background-job tools (`bg_start`, `bg_output`, `bg_list`, `bg_kill`) too. A child's questions come
  as ordinary `extension_ui_request` lines whose `title` starts with `Subagent <name>: ` (`Subagent scout #2: ` when one
  call runs several); answer them as any other. While a child runs, the parent's `tool_execution_update` events carry its
  progress lines and, as `kind: "details"`, its status (`{"child": {"index", "tag", "task", "state", "turns", "tokens",
  "lastTool"}}`). Children run on the session's model unless their agent names one; with a JSONL store (the default) they are
  saved as sessions of their own, named `Subagent <name>: <task>`, which `list_sessions` lists like any other (the TUI hides
  them from `/resume`); with `--memory` they run unsaved.
  The conformance scenario `approval.jsonl` answers two questions over a real process boundary.

`AgentState`:

```json
{"model":{"id":"mock-1","name":"Mock Model","api":"mock","provider":"mock","input":["text","image"],
 "cost":{"input":3,"output":15,"cacheRead":0.3,"cacheWrite":3.75},"reasoning":true,"contextWindow":200000,"maxTokens":8192},
 "thinkingLevel":"off","isStreaming":true,"isCompacting":false,"sessionFile":"/home/u/.larp/sessions/--repo--/2026-11-12T10-00-00-000Z_ses_01.jsonl",
 "sessionId":"ses_01","sessionName":"fix the build","messageCount":6,"pendingMessageCount":0,
 "runId":"run_01","pendingToolCalls":["call_1"],"usage":{"input":410,"output":52,"cacheRead":0,
 "cacheWrite":0,"totalTokens":462,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":0}},"queuedSteering":0,"queuedFollowUp":0}
```

Fields after `pendingMessageCount` are larp extras.

`SessionStats` counts every entry of the session, including history that compaction took out of the context, so the
totals are what was billed. `cache` (a larp extra, a `CacheStats`) is the cache hit ratio over the whole session: `promptTokens`
(input + cacheRead + cacheWrite), `readTokens`, `writeTokens` and `hitRatio`; it is absent when no prompt tokens were billed. `cacheWaste` (a `CacheWaste`: `missedTokens`, `missedCost`, `missCount`) totals the session's cache misses as pi's `computeCacheWaste` does: prompt tokens that the previous call had cached and the next call was billed for again (above a 1024-token noise floor), and what they cost over a full hit. A compaction, a context edit, a branch summary or a branch starts the comparison over. It is present whenever `cache` is. System messages count as messages, as in pi. `contextUsage` (a `ContextUsage`) is an estimate of the next request:

```json
{"sessionFile":"/home/u/.larp/sessions/--repo--/2026-11-12T10-00-00-000Z_ses_01.jsonl","sessionId":"ses_01","userMessages":2,
 "assistantMessages":2,"toolCalls":0,"toolResults":0,"totalMessages":5,"tokens":{"input":1900,"output":90,"cacheRead":0,
 "cacheWrite":0,"total":1990},"cost":0.00705,"contextUsage":{"tokens":1200,"contextWindow":200000,"percent":0.6}}
```

A `SessionTreeNode` is `{"entry":{…},"children":[…],"label"?,"labelTimestamp"?}`; `get_tree` returns the roots. A
`ForkMessage` is `{"entryId","text"}`; `ModelCycleResult` and `RPCSlashCommand` are the data of `cycle_model` and
`get_commands`.

## Responses and errors

A response is `{"type":"response","id?","command","success":true,"data?"}`. A failed command gets
`success: false` and an `error` string, as in pi, and a larp extra, `code`:

```json
{"type":"response","id":"9","command":"fork","success":false,"error":"entry e9 not found","code":"not_found"}
```

| `code` | Meaning |
|---|---|
| `parse_error` | The line is not valid JSON, or a field has the wrong type. The response has `command: "parse"` and no `id`. |
| `unknown_command` | Unrecognized `type` |
| `invalid_params` | Missing or malformed parameters (e.g. an empty `message`) |
| `busy` | The command needs an idle agent |
| `not_found` | Unknown session or entry |
| `unsupported` | Not available in this server (e.g. `set_model` with no providers registered) |
| `internal` | Unexpected failure. The server keeps running. |

The server never exits because of a bad line. It exits after `shutdown`, at stdin EOF, or on SIGTERM/interrupt. In
each case it aborts any active run first, so the session stays consistent.

## Events

Event lines are the engine events themselves, unchanged: `{"type":"agent_start",…}`. See [events.md](events.md) for
every type and the ordering guarantees. No event type is named `ready` or `response`.

## Running it

```bash
larp-rpc --mock script.json --cwd ./repo          # replay a MockProvider script (no API key needed)
larp-rpc --model anthropic/claude-sonnet-5-5:high # a real model; key from ANTHROPIC_API_KEY
larp-rpc --model sonnet                            # part of an id: the newest matching alias
larp-rpc                                           # the model in $LARP_HOME/settings.json, else pi's default
larp-rpc --provider anthropic --model claude-x     # an exact id on a provider, not resolved
larp-rpc --memory ...                              # keep sessions in memory instead of $LARP_HOME
larp-rpc --compactor summary ...                   # LLM summaries for compaction (default: digest)
larp-rpc --provider p --model m --record rec.json  # record the model's replies; replay with --mock rec.json
```

Sessions are written as JSONL under `$LARP_HOME/sessions` (or `--home`), unless `--memory` is given. The system
prompt includes `$LARP_HOME/AGENTS.md` and the `AGENTS.md` files from the repository root down to `--cwd` (`CLAUDE.md`
in directories without one).

`larp-rpc` registers the real providers by importing `bifrostx` (`anthropic`, `openai`, `google`, `openrouter`,
`groq`, `mistral`, `xai`, `deepseek`, `cerebras`), each with its key from the usual environment variable. Model
references are resolved against pi's model catalog by the `settings` package, the same way `larp` does; a typo gets
"did you mean" suggestions. `$LARP_HOME/settings.json` sets `defaultProvider`, `defaultModel`,
`defaultThinkingLevel` and `compaction` (`enabled`, `reserveTokens`, `keepRecentTokens`), with pi's field names.

A binary with other providers blank-imports them and calls `rpc.Serve` (see contracts.md, "Registering providers").
