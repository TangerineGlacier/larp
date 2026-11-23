# Writing L.A.R.P. extensions

An extension changes what the agent does without forking the engine: it can add or replace tools, block or rewrite
tool calls, change tool results, rewrite each provider request, add to the system prompt, and watch every event.

Go cannot load code safely at runtime, so extensions are **compiled in**. An extension is a Go value that you pass to
the agent when you build it. The types are in `core/contract/extension.go`, and the runner is `core/extension`.

## A first extension

```go
type audit struct{ log *slog.Logger }

func (audit) Name() string { return "audit" }

func (a audit) Setup(api contract.ExtensionAPI) error {
    api.AfterToolCall(func(ctx context.Context, call contract.ToolCallInfo, res contract.ToolResult) (*contract.ResultOverride, error) {
        a.log.Info("tool ran", "tool", call.ToolName, "error", res.IsError)
        return nil, nil // nil: keep the result as it is
    })
    return nil
}
```

Pass it to the agent, to a headless task, or to the RPC server:

```go
agent.New(agent.Options{..., Extensions: []contract.Extension{audit{log}, bashguard.New()}})
headless.RunTask(ctx, contract.TaskOptions{..., Extensions: exts})
rpc.Serve(ctx, stdin, stdout, rpc.Options{..., Extensions: exts})
```

## Lifecycle

- `agent.New` calls each extension's `Setup` **in order**, before any run. Hooks run in that registration order.
- If `Setup` returns an error or panics, `agent.New` fails with an error that names the extension. Extension names
  must be unique and not empty.
- Register everything inside `Setup`. Registrations made after `Setup` returns are ignored.
- `Setup` runs once per agent. The RPC server creates a new agent on every session switch (`new_session`,
  `switch_session`, `branch`, `fork`), so `Setup` can run many times in one process. Keep per-agent state inside the
  closures you register, not in package variables.

## What `Setup` gets

| Method | Use |
|---|---|
| `Tools()` | The agent's tool registry. `Add` a tool, `Replace` one (built-ins included; it keeps its position), or `Remove` one. |
| `CWD()`, `Env()` | The working directory and the execution backend the tools use |
| `OnEvent(fn)` | Receive every event (see [events.md](events.md)). Returns an unsubscribe function. Keep `fn` fast: it runs on the emitting goroutine. A panic in `fn` is caught and reported once. |
| `AppendEntry(ctx, customType, data)` | Write a `custom` entry to the session (pi's `appendEntry`); it does not take part in the context |
| `CustomEntries(customType)` | The data of the session's `custom` entries of one type, in file order: read back what `AppendEntry` wrote when a session is resumed |
| `EmitDecision(d)` | Report a decision as a `decision` event of the active run (the decision layer's hooks use it) |
| `BeforeToolCall(hook)` | Block or rewrite tool calls |
| `AfterToolCall(hook)` | Change tool results |
| `TransformContext(hook)` | Rewrite the request sent to the provider |
| `SystemPrompt(contributor)` | Add system-prompt parts |
| `PrepareRequest(hook)` | Change the model, thinking level, tools and messages of the next request |
| `FinishTurn(hook)` | After a turn: continue, end the run, or switch the model |
| `BeforeCompact(hook)` | Adjust or cancel a compaction |
| `SessionEnd(hook)` | Run once when the agent closes |

## Hooks

Every hook receives the **run's context**. When the user aborts, the context is cancelled. A hook that waits on I/O
should watch `ctx.Done()`. A hook that fails because of an abort is not reported as a failure.

### BeforeToolCall

```go
type BeforeToolCallHook func(ctx context.Context, call ToolCallInfo) (BeforeDecision, error)
```

It runs after the call's arguments passed schema validation and before the call is scheduled. The hooks of one turn's
calls run one call at a time, in the order the model made the calls.

| Return | Effect |
|---|---|
| `BeforeDecision{}` | The call proceeds. |
| `Block: true, Reason: "..."` | The call does not run. The model gets an `IsError` result with `Reason` (or `Blocked by extension "<name>".`). **Later hooks are not called.** |
| `Ask: &contract.ApprovalRequest{...}` | The user is asked before the call runs (see [contracts.md](contracts.md#approvals)). Later hooks still run. If any hook blocks, the block wins and nobody is asked. Several asks for one call become one request. With no `Approver` (headless runs) the call is blocked, and the model is told that the action needs the user's approval. |
| `ModifyArgs: json.RawMessage(...)` | The arguments are replaced. They are validated against the tool's schema again; invalid arguments block the call. Later hooks see the new arguments, and the tool runs with them. |

The `tool_execution_start` event carries the final arguments. The assistant message keeps what the model sent.

### AfterToolCall

```go
type AfterToolCallHook func(ctx context.Context, call ToolCallInfo, res ToolResult) (*ResultOverride, error)
```

It runs right after the tool returns, before `tool_execution_end`. Return `nil` to keep the result, or a
`ResultOverride`. Each override field that is not nil (`Content`, `Details`, `IsError`) replaces that field and nothing
else. The next hook sees the updated result. Content may contain only text and image blocks, and `Details` must be
valid JSON.

Calls in one turn can run in parallel (see `Concurrency` in [contracts.md](contracts.md)), so **AfterToolCall hooks
can run at the same time** for different calls. Protect any shared state.

### TransformContext

```go
type TransformContextHook func(ctx context.Context, req *Request, info TurnInfo) (*Request, error)
```

It runs before every provider request. It gets a **deep copy** of the full request (messages, including the system
messages that carry the sections and tools), so it can change anything: the change reaches the provider but never the agent's messages or the session file.
Return the request (modified in place or new). Hooks chain: each one gets a fresh copy of the previous hook's output.
`agent.Options.TransformContext`, if set, runs after all extension hooks.

Core uses this hook to place `CacheHint` values (`core/cache`, D-094; see `cache` below).

### SystemPrompt

```go
type PromptContributor func(ctx context.Context, pc PromptContext) ([]Section, error)
```

It runs before every turn. Its sections are appended after the rest of the system prompt (see ARCHITECTURE §3.9).
Names should start with `ext:`. Other names are prefixed with `ext:<extension name>:`. Contributors should be cheap and
return the same sections for the same input: when a section's text changes, the engine appends a system message that
replaces it (the earlier part of the request, and its cache, stay as they were), but a changing section still costs
tokens every time.

## Hooks for the decision layer

These four are the seams PLAN.md §3 builds routing, tool selection, memory and context management on (D-062). They
are additive: an agent with none of them behaves exactly as before, and the engine skips the work they need (the
copies of the messages) when none is registered.

### PrepareRequest

```go
type PrepareRequestHook func(ctx context.Context, state *RequestState) error
```

Runs before every provider request, **before** `TransformContext`, in registration order (each hook sees the
previous one's result). Edit `state` in place:

| Field | Effect |
|---|---|
| `Route` | Send this request to another model (`provider`, `model`), opened with `contract.OpenProvider`. One request only; the agent's model does not change. A model that cannot be opened is a failure and the request goes to the agent's model. |
| `Thinking` | The thinking level for this request, clamped to what the model supports. |
| `ActiveTools` | The names of the tools declared to the model. It starts as the tools already declared plus every registered tool whose `Exposure` is active. Adding the name of a **deferred** tool activates it (it stays declared afterwards); removing a name hides the tool. Every name must be registered. |
| `Messages` | The request's messages (system messages included) as a deep copy you may edit or replace. When you change nothing the request is byte-identical to what it would have been. |
| `ContextEdits` | Permanent replacements for the content of earlier **tool results** (a `ContextEdit`: `messageId` and `content`, text or images). Unlike an edit to `Messages`, which affects this request only, each is written to the session as a `context_edit` entry and applied to the agent's conversation, so every later request, a resumed session and pi see it. It is applied to this request too, so leave `Messages` alone for it. A pinned message, a message that is not a tool result, empty or non-text content, and a message edited twice are reported (`prepare_request`) and skipped. It changes the cached prefix from that message on: edit rarely, and not in the middle of a run (the `evict` hook does it at the start of a run, `docs/context.md`). |

A different `ActiveTools` set is written to the transcript as a `toolsAdded` / `toolsRemoved` system patch, so it
moves the cached prompt prefix from that point on. A hook that swaps the set on every step pays for it in cache hits:
add tools rather than replace them, and keep the set stable when you can.

A tool is deferred by setting `ToolSpec.Exposure = contract.ExposureDeferred`. It is registered and can run, but the
model is not told about it (and the `tools` prompt section does not list it) until a hook activates it.

### BeforeCompact

```go
type BeforeCompactHook func(ctx context.Context, prep *CompactionPrep) error
```

Runs before every compaction. Edit `prep` in place: `Instructions` and `TargetTokens` guide the compactor, `Skip`
cancels the compaction, and `Compactor` (CORE-111) is the compactor that will make the plan. It starts as the
agent's own, and a hook may replace it for this compaction or wrap it; nil leaves the agent's in place. The `compact`
decision hook wraps it (`docs/context.md`). A plan that cannot be applied is replaced by the digest's, whoever made it.

### FinishTurn

```go
type FinishTurnHook func(ctx context.Context, outcome *TurnOutcome) (TurnDecision, error)
```

Runs after every turn that ended normally, once its tool calls have finished (not after an error or an abort).
`outcome` has the assistant message, the tool results, `WouldEnd` (the model made no tool calls and nothing is queued)
and a copy of the conversation.

| `TurnDecision` | Effect |
|---|---|
| zero value | Nothing changes. |
| `End: true, Reason` | The run ends after this turn with the end reason `hook`; `Reason` is reported as an `error` event with `source: "hook"` that is not fatal. The first hook that ends the run wins. |
| `Continue: true` | Run another turn although the run would end. Without `Inject` the model sees the same request again, so a verifier normally injects. |
| `Inject` | Content added to the conversation before the next turn, as a user message with the origin `extension`. It is used only when a next turn runs. |
| `SwitchModel` | Switch the agent to this model for this and every later request. **Sticky**: nothing switches back unless a hook asks, which protects the prompt cache. The switch is written to the session as a `model_change`. |

Decisions of several hooks combine: any `Continue` counts, injects are joined in order, the last `SwitchModel` wins.
`max_turns` still applies, so a hook that always continues stops at the limit.

### BeforeCompact

```go
type BeforeCompactHook func(ctx context.Context, prep *CompactionPrep) error
```

Runs before a compactor is asked to compact (threshold, overflow and manual compaction). `prep` has the reason, a
copy of the conversation the compactor will see (read-only until the per-message compaction plan, CORE-070), and the
compactor's `Instructions` and `TargetTokens`, which a hook may change. `Skip: true` cancels the compaction with a
`compaction_skipped` error event (and `SkipReason`); `compaction_end` still follows `compaction_start`. An overflow
that cannot be compacted then ends the run with the provider's error.

### SessionEnd

```go
type SessionEndHook func(ctx context.Context, info *SessionEndInfo) error
```

Runs once when the agent is closed (`Agent.Close`, including when RPC replaces the agent on a session switch), after
its last run has ended and before the event streams close. `info` has the session ID, the working directory, a copy
of the conversation and the usage. It is cancelled after `Options.SessionEndTimeout` (30 s by default). **A failure
is logged, not reported as an event**, because events belong to runs and none is active.

## Failures are safe

A hook that returns an error or panics never crashes the run. The engine does the safe thing and emits a non-fatal
`error` event (`source: "hook"`, the message names the extension):

| Hook | Safe outcome | `code` |
|---|---|---|
| `BeforeToolCall` | The call is blocked (the model sees why) | `before_tool_call` |
| `AfterToolCall` | The result stays as it was before this hook | `after_tool_call` |
| `TransformContext` | This hook's change is skipped; the chain continues | `transform_context` |
| `SystemPrompt` | This contributor's parts are left out | `system_prompt` |
| `PrepareRequest` | This hook's changes are dropped; the chain continues | `prepare_request` |
| `FinishTurn` | This hook's decision is ignored | `finish_turn` |
| `BeforeCompact` | This hook's changes are dropped | `before_compact` |
| `SessionEnd` | Logged only; the other hooks run and the agent closes | none |

## Examples

All three live in `core/examples/extensions/` and have tests.

- **`bashguard`** blocks destructive shell commands (`rm -rf /`, force pushes, `git reset --hard`, `mkfs`, writes to
  raw devices, …) with a `BeforeToolCall` hook and tells the model why. It matches text, so it is a guard rail
  against mistakes, not a security boundary. Use a sandboxed `ExecEnv` for untrusted work. `Guard.Rules` replaces the
  default rules. The engine's own hard deny rules (`core/permission`, D-081) now do this job in every mode and read the
  command through a parser instead of matching text; `bashguard` stays as an example of writing a rule of your own.
- **`permissiongate`** asks the user before the bash tool runs a command that matches a pattern (`rm -rf`, `sudo`,
  `chmod 777`), as pi's `permission-gate.ts` does. It returns `BeforeDecision{Ask: …}` and leaves the rest to the engine:
  the host's `Approver` answers (the TUI dialog, RPC's `extension_ui_request`, `--approve-tty`), and when there is no
  one to ask the call is refused with a reason that tells the model it needs approval, so the extension has no "is there
  a UI?" branch. See "Writing a gate" below.
- **`cache`** (`core/cache`, registered by `larp` and `larp-rpc`; not an example any more) marks prompt-cache breakpoints on the last section and the last tool definition of the leading system message, and
  optionally on the newest message, with a `TransformContext` hook. Its tests check that the provider receives the
  hints and that neither the agent's messages nor the session file contain them. `promptCache` in `settings.json`
  turns it off or sets the TTL.

## Writing a gate

A `BeforeToolCall` hook decides about a call in one of three ways: return the zero `BeforeDecision` to let it run,
`BeforeDecision{Block: true, Reason: …}` to refuse it (the model sees the reason), or `BeforeDecision{Ask: &req}` to put a
question to the user:

```go
api.BeforeToolCall(func(ctx context.Context, call contract.ToolCallInfo) (contract.BeforeDecision, error) {
    if call.ToolName != "bash" || !risky(call.Args) {
        return contract.BeforeDecision{}, nil
    }
    return contract.BeforeDecision{Ask: &contract.ApprovalRequest{
        Title: "Dangerous command", Message: command(call.Args), Tier: "high",
        Rule:  "bash(" + command(call.Args) + ")", // set it to offer "allow always"; the answer comes to Resolved
        Resolved: func(resp contract.ApprovalResponse, by contract.ApprovalBy) { /* store the rule if resp.Choice == contract.AllowAlways */ },
    }}, nil
})
```

The engine presents the question to the host's `Approver` one at a time, in call order. A `Block` from any hook wins over
an `Ask`; several asks about one call are merged into one question. With no `Approver` the call is blocked. These asks
share the engine's own permission layer's behaviour (`docs/permissions.md`): put your gate in `Extensions` after
`permission.Layer` if you want the engine's hard deny rules to refuse first. `core/examples/extensions/permissiongate` is
a complete example with tests.

## Testing an extension

Run an agent with `larptest.MockProvider`, which scripts the model's replies (including tool calls) and records
every request:

```go
m := larptest.NewMockProvider(
    larptest.Turn().ToolCall("bash", `{"command":"rm -rf ~"}`).Build(),
    larptest.Turn().Text("done").Build(),
)
a, _ := agent.New(agent.Options{Provider: m, Tools: reg, Extensions: []contract.Extension{bashguard.New()}})
r, _ := a.PromptText(ctx, "clean up")
r.Wait()
// a.Messages() holds the blocked result; m.Requests() holds what the provider received.
```

Check event streams with `larptest.CheckEventOrder` and conversations with `larptest.AssertConsistent`.
