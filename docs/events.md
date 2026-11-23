# L.A.R.P. event stream

Every run of the engine emits a stream of events (`contract.Event` in Go). The TUI, the web UI (over RPC), and
benchmarks all consume this one stream. This page documents every event type, when it fires, and the ordering
guarantees consumers can rely on.

- **JSON-safe.** Every event is a flat JSON object with a `"type"` field. It survives `json.Marshal` →
  `contract.UnmarshalEvent` unchanged. The RPC server writes events one per line.
- **Read-only.** In Go, every consumer receives the same event values. Never modify an event; copy it if you need
  a changed version.
- **Forward compatible.** Ignore unknown `type` values and unknown fields. New ones are additive (minor version).
- **Verified.** Every example below comes from the fixture streams in `core/larptest/testdata/streams/`. Those
  streams pass `larptest.CheckEventOrder`, and a test parses every JSON block on this page.

## Common fields

Every event carries:

| Field | Meaning |
|---|---|
| `type` | Event type (below) |
| `seq` | Increases by one for every event an agent emits, across runs. Use it to order and de-duplicate. |
| `ts` | Emission time, Unix milliseconds |
| `runId` | The `Prompt`/`Continue` call that produced the event |

## Consuming events

```go
unsub := agent.Subscribe(func(e contract.Event) { … })     // callback; returns unsubscribe
for e := range agent.Events(ctx) { … }                      // range-over-func iterator
ch := agent.Chan(ctx)                                        // <-chan contract.Event
sub := teabridge.Subscribe(agent)                            // Bubble Tea: sub.Next() returns a tea.Cmd
```

Use a type switch to handle events. The set of types is closed:

```go
switch e := ev.(type) {
case *contract.TextDelta:        view.AppendText(e.MessageID, e.Index, e.Delta)
case *contract.ToolExecutionUpdate:
    if e.Update.Kind == contract.UpdateOutput { view.AppendOutput(e.ToolCallID, e.Update.Chunk) }
case *contract.AgentEnd:         view.Done(e.Reason)
}
```

To try a UI without a model, replay `larptest.FixtureStream("parallel_tools")`. The available fixtures are
`text_reply`, `parallel_tools`, `bash_streaming`, `abort_mid_tool` and `provider_error`.

## Ordering guarantees

These rules are checked by `larptest.CheckEventOrder`, which runs on every stream in the engine's tests:

1. **`seq` strictly increases.** Runs never interleave.
2. **Runs are bracketed.** Each run starts with `agent_start` and ends with `agent_end`, exactly once, including
   aborted and failed runs.
3. **Turns are bracketed and numbered.** `turn_start` (1, 2, …) is always matched by `turn_end`, even on abort.
4. **Inside a turn the order is fixed:**
   1. user messages (prompt, steering, follow-up), each as `message_start` → `message_end`
   2. at most one assistant message: `message_start` → deltas (`text_delta`, `thinking_delta`,
      `tool_call_start`/`_args_delta`/`_end`, `provider_retry`) → `message_end`
   3. `usage`
   4. tool execution events, then tool-result messages
   5. `turn_end`
5. **Deltas belong to the streaming message.** Every delta carries the `messageId` of the assistant message currently
   streaming. `tool_call_end.args` is always a JSON object.
6. **Every tool call is answered.** Each tool call in the assistant's `message_end` gets exactly one
   `tool_execution_start`, any number of `tool_execution_update`s, exactly one `tool_execution_end`, and exactly one
   tool-result message. This holds for invalid, blocked and aborted calls too.
7. **Parallel tools.** Execution events of different calls interleave, and `tool_execution_end` arrives in
   **completion** order. Tool-result messages are always emitted in the assistant's **call** order, each after its
   own `tool_execution_end`.
8. **`turn_end` summarizes the turn.** It carries the turn's assistant message (absent if none was produced) and the
   tool-result messages in call order.
9. **Approvals.** When a hook asks the user about a tool call (see [contracts.md](contracts.md#approvals)), the call's
   `approval_request` comes after the assistant's `message_end` and before that call's `tool_execution_start`, and is
   always followed by an `approval_resolved` for the same call before `turn_end`. A call that cannot be put to anyone (no
   approver) gets an `approval_resolved` with `by: "no_ui"` and no request. A call that is waiting does not hold up
   the others unless they conflict with it; asks are presented one at a time, in call order.
10. **Anywhere inside a run:** `error`, `queue_update`, `decision` (from a hook, so inside the turn or compaction it was working on), `compaction_start`/`compaction_end` (always paired; a run never ends between them). A run started by `Agent.Compact` has no turns, only the compaction pair.

### Example: a turn with two parallel tool calls

```
turn_start(1)
message_start(user) message_end(user)
message_start(assistant)
  thinking_delta  text_delta
  tool_call_start(call_a)  tool_call_start(call_b)
  tool_call_args_delta(call_a)  tool_call_args_delta(call_b)  tool_call_args_delta(call_a)
  tool_call_end(call_a)  tool_call_end(call_b)
message_end(assistant, stopReason=toolUse)
usage
tool_execution_start(call_a)  tool_execution_start(call_b)
tool_execution_end(call_b)    tool_execution_end(call_a)       ← completion order
message_start/end(toolResult call_a)
message_start/end(toolResult call_b)                          ← call order
turn_end(1)
```

### Example: abort during a tool

`abort_mid_tool`: the running `bash` call ends with `isError: true` and `details.aborted: true`, then its tool result
is emitted, then `turn_end`, then `agent_end` with `reason: "aborted"`. No tool call is ever left without a result.

### Example: provider failure

`provider_error`: `provider_retry` events arrive while the assistant message is open. The assistant `message_end`
has `stopReason: "error"` and an `errorMessage`. A fatal `error` event (`source: "provider"`) follows, then
`turn_end`, then `agent_end` with `reason: "error"`.

## Event reference

### `agent_start`

Go type: `contract.AgentStart`

**When:** First event of every run (every `Prompt`/`Continue` call).

| Field | Meaning |
|---|---|
| `contractVersion` | `contract.ContractVersion` of the engine. Check it on connect. |
| `model` | `ModelInfo` of the provider used for this run |
| `sessionId` | Set when the agent persists to a session |

```json
{
  "type": "agent_start",
  "seq": 1,
  "ts": 1792000000007,
  "runId": "run_text",
  "contractVersion": "2.0.0",
  "model": {
    "id": "mock-1",
    "name": "Mock Model",
    "api": "mock",
    "provider": "mock",
    "input": [
      "text",
      "image"
    ],
    "cost": {
      "input": 3,
      "output": 15,
      "cacheRead": 0,
      "cacheWrite": 0
    },
    "reasoning": true,
    "contextWindow": 200000,
    "maxTokens": 8192
  }
}
```

### `turn_start`

Go type: `contract.TurnStart`

**When:** Start of each turn. A turn is one provider call plus the tool calls it requests.

| Field | Meaning |
|---|---|
| `turn` | 1, 2, … within the run |

```json
{
  "type": "turn_start",
  "seq": 2,
  "ts": 1792000000014,
  "runId": "run_text",
  "turn": 1
}
```

### `message_start`

Go type: `contract.MessageStart`

**When:** A message enters the conversation. **User** messages (the prompt, steering, follow-ups) are complete and come right after `turn_start`. The **assistant** message starts empty (`content: []`, `stopReason: ""`) and is filled by delta events. **Tool-result** messages are complete and come after their `tool_execution_end`, in call order.

| Field | Meaning |
|---|---|
| `message` | A user, assistant, or tool-result message (see contracts.md) |

User:

```json
{
  "type": "message_start",
  "seq": 3,
  "ts": 1792000000021,
  "runId": "run_text",
  "message": {
    "role": "user",
    "id": "msg_u1",
    "timestamp": 1792000000001,
    "content": [
      {
        "type": "text",
        "text": "Say hi in three words."
      }
    ],
    "origin": "prompt"
  }
}
```

Assistant (empty while streaming):

```json
{
  "type": "message_start",
  "seq": 5,
  "ts": 1792000000035,
  "runId": "run_text",
  "message": {
    "role": "assistant",
    "id": "msg_a1",
    "timestamp": 1792000000002,
    "content": [],
    "api": "mock",
    "provider": "mock",
    "model": "mock-1",
    "usage": {
      "input": 0,
      "output": 0,
      "cacheRead": 0,
      "cacheWrite": 0,
      "totalTokens": 0,
      "cost": {
        "input": 0,
        "output": 0,
        "cacheRead": 0,
        "cacheWrite": 0,
        "total": 0
      }
    },
    "stopReason": ""
  }
}
```

### `text_delta`

Go type: `contract.TextDelta`

**When:** The model streamed text. Append `delta` to the text block at `index` of message `messageId`.

| Field | Meaning |
|---|---|
| `messageId` | The streaming assistant message |
| `index` | Content-block index within that message |
| `delta` | Text to append |

```json
{
  "type": "text_delta",
  "seq": 6,
  "ts": 1792000000042,
  "runId": "run_text",
  "messageId": "msg_a1",
  "index": 0,
  "delta": "Hi "
}
```

### `thinking_delta`

Go type: `contract.ThinkingDelta`

**When:** The model streamed reasoning. Same shape as `text_delta`, for a thinking block.

Fields as `text_delta`.

```json
{
  "type": "thinking_delta",
  "seq": 6,
  "ts": 1792000000042,
  "runId": "run_par",
  "messageId": "msg_a1",
  "index": 0,
  "delta": "Read both files at once."
}
```

### `tool_call_start`

Go type: `contract.ToolCallStart`

**When:** The model started a tool call at `index`. Its arguments follow as `tool_call_args_delta` events. Parallel calls may interleave.

| Field | Meaning |
|---|---|
| `messageId`, `index` | Position in the assistant message |
| `toolCallId` | ID used by every later event for this call |
| `toolName` | Tool being called |

```json
{
  "type": "tool_call_start",
  "seq": 8,
  "ts": 1792000000056,
  "runId": "run_par",
  "messageId": "msg_a1",
  "index": 2,
  "toolCallId": "call_a",
  "toolName": "read"
}
```

### `tool_call_args_delta`

Go type: `contract.ToolCallArgsDelta`

**When:** A raw fragment of the tool call's JSON arguments. Concatenating them gives the full arguments. Show them live or wait for `tool_call_end`.

| Field | Meaning |
|---|---|
| `toolCallId` | Call the fragment belongs to |
| `delta` | Raw JSON text (not valid JSON on its own) |

```json
{
  "type": "tool_call_args_delta",
  "seq": 10,
  "ts": 1792000000070,
  "runId": "run_par",
  "messageId": "msg_a1",
  "toolCallId": "call_a",
  "delta": "{\"path\":"
}
```

### `tool_call_end`

Go type: `contract.ToolCallEnd`

**When:** The tool call finished streaming. `args` is always a JSON object. If the model sent invalid JSON, `args` is `{}` and `argsError` explains why. That call will then fail validation instead of executing.

| Field | Meaning |
|---|---|
| `args` | Parsed arguments (object) |
| `argsError` | Present only for invalid arguments |

```json
{
  "type": "tool_call_end",
  "seq": 13,
  "ts": 1792000000091,
  "runId": "run_par",
  "messageId": "msg_a1",
  "toolCallId": "call_a",
  "args": {
    "path": "a.go"
  }
}
```

### `message_end`

Go type: `contract.MessageEnd`

**When:** A message is complete. For the assistant this is the final message with `stopReason`, `usage`, and every block. **Replace** your streamed copy with it. Delta reconstruction is for display only.

| Field | Meaning |
|---|---|
| `message` | The complete message |

Assistant with two parallel tool calls:

```json
{
  "type": "message_end",
  "seq": 9,
  "ts": 1792000000063,
  "runId": "run_text",
  "message": {
    "role": "assistant",
    "id": "msg_a1",
    "timestamp": 1792000000002,
    "content": [
      {
        "type": "text",
        "text": "Hi there, friend!"
      }
    ],
    "api": "mock",
    "provider": "mock",
    "model": "mock-1",
    "usage": {
      "input": 12,
      "output": 4,
      "cacheRead": 0,
      "cacheWrite": 0,
      "totalTokens": 16,
      "cost": {
        "input": 0,
        "output": 0,
        "cacheRead": 0,
        "cacheWrite": 0,
        "total": 0
      }
    },
    "stopReason": "stop"
  }
}
```

Tool result:

```json
{
  "type": "message_end",
  "seq": 22,
  "ts": 1792000000154,
  "runId": "run_par",
  "message": {
    "role": "toolResult",
    "id": "msg_t1",
    "timestamp": 1792000000003,
    "toolCallId": "call_a",
    "toolName": "read",
    "content": [
      {
        "type": "text",
        "text": "     1\tpackage a\n     2\t\n     3\tfunc A() {}\n"
      }
    ],
    "isError": false,
    "details": {
      "endLine": 3,
      "path": "a.go",
      "startLine": 1,
      "totalLines": 3,
      "truncated": false
    }
  }
}
```

### `usage`

Go type: `contract.UsageReport`

**When:** After each assistant `message_end` that reported usage, and after a compaction summary call (`purpose: "compaction"`).

| Field | Meaning |
|---|---|
| `turn` | Turn the usage belongs to |
| `usage` | This provider call |
| `cumulative` | Run total so far |
| `cache` | A larp extra (CORE-114): how much of this call's prompt came from the provider's prompt cache, a `CacheStats`: `promptTokens` (input + cacheRead + cacheWrite), `readTokens`, `writeTokens` and `hitRatio` (readTokens / promptTokens). Absent when the call had no prompt tokens |
| `cumulativeCache` | The same for `cumulative`; its ratio is over the run's total tokens, not a mean of ratios |
| `cacheMiss` | A larp extra, a `CacheMiss` (pi's `cache-stats.ts`): set when this call billed again more than 1024 tokens of the previous call's prompt that should have been read from the cache. `missedTokens`; `missedCost`, the extra dollars against a full hit (0 when prices are unknown); `idleMs` since the previous call (past the cache's TTL, five minutes by default, that is the likely cause); `modelChanged`. Not set on the first call, after a compaction or eviction, for a provider that has never reported cache activity, or for a miss at or below 1024 tokens (breakpoint noise) |
| `purpose` | Empty for turns, `"compaction"` for summary calls |

```json
{
  "type": "usage",
  "seq": 10,
  "ts": 1792000000070,
  "runId": "run_text",
  "turn": 1,
  "usage": {
    "input": 12,
    "output": 4,
    "cacheRead": 0,
    "cacheWrite": 0,
    "totalTokens": 16,
    "cost": {
      "input": 0,
      "output": 0,
      "cacheRead": 0,
      "cacheWrite": 0,
      "total": 0
    }
  },
  "cumulative": {
    "input": 12,
    "output": 4,
    "cacheRead": 0,
    "cacheWrite": 0,
    "totalTokens": 16,
    "cost": {
      "input": 0,
      "output": 0,
      "cacheRead": 0,
      "cacheWrite": 0,
      "total": 0
    }
  }
}
```

### `decision`

Go type: `contract.DecisionMade`

**When:** A decision hook of the decision layer ([DECISIONS.md](../DECISIONS.md) D-060 to D-077) decided something: it routed a request, escalated a turn, let a tool call through, asked about it, and so on. A hook in **shadow** mode decides and reports too, with `acted: false`; it did not act. The classifier's whole answer is a `larp.decision` entry in the session; this event is the summary for UIs ("routed to frontier: test failure ignored, p=0.82"). It can come anywhere inside a run where a hook runs, and never outside one.

| Field | Meaning |
|---|---|
| `id` | The decision record's ID in the session (may be absent) |
| `hook` | `permission`, `route`, `escalate`, `evict`, `compact`, `tools`, `skills` or `errors` |
| `action` | What the hook decided or, in shadow mode, would have done: `allow`, `ask`, `block`, `route:mid`, … |
| `acted` | `true` when the hook acted on it, `false` in shadow mode |
| `reason` | One line for people |
| `probability` | The top probability among the classifier's answers; absent when no classifier ran |
| `error` | Set when the classifier failed (a backend that is down) and the hook fell back to its no-decision behaviour |

```json
{
  "type": "decision",
  "seq": 6,
  "ts": 1792000000044,
  "runId": "run_route",
  "id": "d-1a2b3c4d5e6f",
  "hook": "route",
  "action": "route:frontier",
  "acted": true,
  "reason": "test failure ignored",
  "probability": 0.82
}
```

### `approval_request`

Go type: `contract.ApprovalRequested`

**When:** A `BeforeToolCall` hook asked the user to approve a tool call and an `Approver` is set. It comes after the assistant message that made the call and before the call's `tool_execution_start`. Hosts answer through the `Approver`, not through this event; it is for observers and logs.

| Field | Meaning |
|---|---|
| `toolCallId`, `toolName`, `args` | The call, with the arguments it would run with |
| `title`, `message` | What the user is asked, and why |
| `tier` | Risk tier to show: `low`, `medium` or `high` by convention |
| `options` | The choices offered: `allow_once`, `allow_always` (only with a `rule`), `deny` |
| `rule` | The permission rule that "allow always" would add |
| `timeoutMs` | How long the user has to answer; absent means no limit |

```json
{
  "type": "approval_request",
  "seq": 8,
  "ts": 1792000000051,
  "runId": "run_ask",
  "toolCallId": "call_1",
  "toolName": "bash",
  "args": {"command": "rm -rf build"},
  "title": "Run a shell command?",
  "message": "The command deletes a directory.",
  "tier": "high",
  "options": ["allow_once", "allow_always", "deny"],
  "rule": "Bash(rm -rf build)",
  "timeoutMs": 60000
}
```

### `approval_resolved`

Go type: `contract.ApprovalResolved`

**When:** An approval request ended. Always follows an `approval_request` for the same call, and is also sent alone when the call could not be put to anyone (`by: "no_ui"`). A denial of any kind blocks the call: the model gets an error result.

| Field | Meaning |
|---|---|
| `toolCallId`, `toolName` | The call |
| `choice` | `allow_once`, `allow_always` or `deny` |
| `by` | `user`, `rule` (a hook resolved it from a stored rule), `timeout`, `no_ui` (no approver), `abort` (the run was aborted while waiting), `error` (the approver failed) |
| `rule` | For `allow_always`, the rule to add |
| `message` | For `deny`, the note that goes to the model |

```json
{
  "type": "approval_resolved",
  "seq": 9,
  "ts": 1792000000093,
  "runId": "run_ask",
  "toolCallId": "call_1",
  "toolName": "bash",
  "choice": "allow_always",
  "by": "user",
  "rule": "Bash(rm -rf build)"
}
```

### `tool_execution_start`

Go type: `contract.ToolExecutionStart`

**When:** A tool call is about to run. **Every** tool call in the assistant message gets exactly one start and one end, even if it is invalid, blocked by a hook, or aborted before running. Those end immediately with `isError: true` and `durationMs: 0`.

| Field | Meaning |
|---|---|
| `toolCallId`, `toolName` | The call |
| `args` | Arguments the tool runs with (after any `BeforeToolCall` modification) |

```json
{
  "type": "tool_execution_start",
  "seq": 17,
  "ts": 1792000000119,
  "runId": "run_par",
  "toolCallId": "call_a",
  "toolName": "read",
  "args": {
    "path": "a.go"
  }
}
```

### `tool_execution_update`

Go type: `contract.ToolExecutionUpdate`

**When:** A running tool reported progress. `bash` streams output this way, coalesced to at most 20 updates per second per call.

| `update.kind` | Fields |
|---|---|
| `output` | `stream` (`stdout`/`stderr`), `chunk` (never splits a UTF-8 character) |
| `progress` | `message` |
| `details` | `details` (tool-specific JSON) |

```json
{
  "type": "tool_execution_update",
  "seq": 12,
  "ts": 1792000000084,
  "runId": "run_bash",
  "toolCallId": "call_1",
  "toolName": "bash",
  "update": {
    "kind": "output",
    "stream": "stdout",
    "chunk": "--- FAIL: TestAdd (0.00s)\n"
  }
}
```

### `tool_execution_end`

Go type: `contract.ToolExecutionEnd`

**When:** A tool call finished. With parallel tools these arrive in **completion order**.

| Field | Meaning |
|---|---|
| `result.content` | What the model sees |
| `result.details` | Tool-specific data for UIs (diffs, exit codes) |
| `result.isError` | Failed call |
| `durationMs` | Execution time (0 if it never ran) |

```json
{
  "type": "tool_execution_end",
  "seq": 19,
  "ts": 1792000000133,
  "runId": "run_par",
  "toolCallId": "call_b",
  "toolName": "read",
  "result": {
    "content": [
      {
        "type": "text",
        "text": "     1\tpackage b\n     2\t\n     3\tfunc B() {}\n"
      }
    ],
    "details": {
      "endLine": 3,
      "path": "b.go",
      "startLine": 1,
      "totalLines": 3,
      "truncated": false
    },
    "isError": false
  },
  "durationMs": 2
}
```

### `turn_end`

Go type: `contract.TurnEnd`

**When:** End of a turn: after the assistant message and all its tool results. Emitted for every `turn_start`, even when the turn was aborted or failed.

| Field | Meaning |
|---|---|
| `message` | The turn's assistant message, or absent/null if none was produced |
| `toolResults` | Tool-result messages in call order |

```json
{
  "type": "turn_end",
  "seq": 11,
  "ts": 1792000000077,
  "runId": "run_text",
  "turn": 1,
  "message": {
    "role": "assistant",
    "id": "msg_a1",
    "timestamp": 1792000000002,
    "content": [
      {
        "type": "text",
        "text": "Hi there, friend!"
      }
    ],
    "api": "mock",
    "provider": "mock",
    "model": "mock-1",
    "usage": {
      "input": 12,
      "output": 4,
      "cacheRead": 0,
      "cacheWrite": 0,
      "totalTokens": 16,
      "cost": {
        "input": 0,
        "output": 0,
        "cacheRead": 0,
        "cacheWrite": 0,
        "total": 0
      }
    },
    "stopReason": "stop"
  },
  "toolResults": []
}
```

### `provider_retry`

Go type: `contract.ProviderRetry`

**When:** The provider is retrying a failed request (rate limit, overload, network). Retries are the provider's job. The engine only reports them. Comes while the assistant message is streaming.

| Field | Meaning |
|---|---|
| `attempt` | 1-based retry number |
| `delayMs` | Wait before this attempt |
| `error` | `ProviderError` that caused the retry |

```json
{
  "type": "provider_retry",
  "seq": 6,
  "ts": 1792000000042,
  "runId": "run_err",
  "attempt": 1,
  "delayMs": 2000,
  "error": {
    "message": "overloaded",
    "code": "overloaded",
    "retryable": true,
    "status": 529
  }
}
```

### `queue_update`

Go type: `contract.QueueUpdate`

**When:** The steering or follow-up queue changed (a message was queued or injected).

| Field | Meaning |
|---|---|
| `steering` | Messages waiting for the next turn boundary |
| `followUp` | Messages waiting for the agent to finish |

```json
{
  "type": "queue_update",
  "seq": 13,
  "ts": 1792000000091,
  "runId": "run_abort",
  "steering": 0,
  "followUp": 0
}
```

### `compaction_start`

Go type: `contract.CompactionStart`

**When:** Older context is being summarized because the context neared the model's limit (`threshold`), the provider reported overflow (`overflow`), or compaction was requested (`manual`). Full history stays on disk.

| Field | Meaning |
|---|---|
| `reason` | `threshold`, `overflow`, or `manual` |
| `tokensBefore` | Estimated context size before |

```json
{
  "type": "compaction_start",
  "seq": 41,
  "ts": 1792000000287,
  "runId": "run_long",
  "reason": "threshold",
  "tokensBefore": 182400
}
```

### `compaction_end`

Go type: `contract.CompactionEnd`

**When:** Compaction finished. The summary replaces older messages in the in-context view as a user message with `origin: "compaction_summary"` (ID `summaryMessageId`). It is not announced with `message_start`/`message_end`; read it with `get_messages`/`Agent.Messages`. If `aborted` is true, nothing changed.

| Field | Meaning |
|---|---|
| `tokensAfter` | Estimated context size after |
| `summaryMessageId` | ID of the summary message |
| `aborted` | Compaction was cancelled; context unchanged |

```json
{
  "type": "compaction_end",
  "seq": 42,
  "ts": 1792000000901,
  "runId": "run_long",
  "tokensAfter": 38150,
  "summaryMessageId": "msg_sum1"
}
```

### `error`

Go type: `contract.ErrorEvent`

**When:** Something went wrong. `fatal: true` means the run is ending (an `agent_end` with reason `error` follows). Non-fatal errors are informational: a listener panicked, a hook failed safe, a compaction fell back.

| Field | Meaning |
|---|---|
| `message` | Human-readable description |
| `source` | `provider`, `tool`, `hook`, `engine`, or `session` |
| `code` | Machine-readable code when available (e.g. a `ProviderError` code, or an engine code below) |
| `fatal` | Whether the run ends |

Engine codes (non-fatal unless noted): `session_write` (fatal: the session file could not be written), `late_close` (the provider closed its stream late), `subscriber_panic` (an event listener panicked), `system_prompt` (building the system prompt failed; previous one used), `before_tool_call` / `after_tool_call` / `transform_context` (a hook or `TransformContext` failed safe; the message names the extension), `compaction_failed` / `compaction_invalid` / `compaction_skipped` (context left unchanged), `compaction_fallback` (the compactor fell back to a simpler summary). A `context_overflow` provider error is first reported non-fatally while the engine compacts and retries.

```json
{
  "type": "error",
  "seq": 9,
  "ts": 1792000000063,
  "runId": "run_err",
  "message": "overloaded (overloaded, HTTP 529)",
  "source": "provider",
  "code": "overloaded",
  "fatal": true
}
```

### `agent_end`

Go type: `contract.AgentEnd`

**When:** Last event of every run, including aborted and failed runs. Exactly once per `agent_start`.

| Field | Meaning |
|---|---|
| `reason` | `completed`, `max_turns`, `hook` (a `FinishTurn` hook ended the run), `aborted`, or `error` |
| `turns` | Turns that ran |
| `usage` | Cumulative usage of the run |
| `cache` | The run's `CacheStats` (see `usage`), a larp extra; absent when the run sent no prompt tokens. `larp -p --mode json` ends each run with it |
| `cacheWaste` | A larp extra, a `CacheWaste` (`missedTokens`, `missedCost`, `missCount`): the run's `cacheMiss` events added up; absent when there were none |
| `finalMessage` | Last assistant message, if any |

```json
{
  "type": "agent_end",
  "seq": 12,
  "ts": 1792000000084,
  "runId": "run_text",
  "reason": "completed",
  "turns": 1,
  "usage": {
    "input": 12,
    "output": 4,
    "cacheRead": 0,
    "cacheWrite": 0,
    "totalTokens": 16,
    "cost": {
      "input": 0,
      "output": 0,
      "cacheRead": 0,
      "cacheWrite": 0,
      "total": 0
    }
  },
  "finalMessage": {
    "role": "assistant",
    "id": "msg_a1",
    "timestamp": 1792000000002,
    "content": [
      {
        "type": "text",
        "text": "Hi there, friend!"
      }
    ],
    "api": "mock",
    "provider": "mock",
    "model": "mock-1",
    "usage": {
      "input": 12,
      "output": 4,
      "cacheRead": 0,
      "cacheWrite": 0,
      "totalTokens": 16,
      "cost": {
        "input": 0,
        "output": 0,
        "cacheRead": 0,
        "cacheWrite": 0,
        "total": 0
      }
    },
    "stopReason": "stop"
  }
}
```
