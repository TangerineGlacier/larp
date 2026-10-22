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
  `resume_session`, `branch`, `fork`), so `Setup` can run many times in one process. Keep per-agent state inside the
  closures you register, not in package variables.

## What `Setup` gets

| Method | Use |
|---|---|
| `Tools()` | The agent's tool registry. `Add` a tool, `Replace` one (built-ins included; it keeps its position), or `Remove` one. |
| `CWD()`, `Env()` | The working directory and the execution backend the tools use |
| `OnEvent(fn)` | Receive every event (see [events.md](events.md)). Returns an unsubscribe function. Keep `fn` fast: it runs on the emitting goroutine. A panic in `fn` is caught and reported once. |
| `BeforeToolCall(hook)` | Block or rewrite tool calls |
| `AfterToolCall(hook)` | Change tool results |
| `TransformContext(hook)` | Rewrite the request sent to the provider |
| `SystemPrompt(contributor)` | Add system-prompt parts |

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

It runs before every provider request. It gets a **deep copy** of the full request (system parts, messages, tools),
so it can change anything: the change reaches the provider but never the agent's messages or the session file.
Return the request (modified in place or new). Hooks chain: each one gets a fresh copy of the previous hook's output.
`agent.Options.TransformContext`, if set, runs after all extension hooks.

The prompt-caching workstream uses this hook to place `CacheHint` values (see `cachebreak` below).

### SystemPrompt

```go
type PromptContributor func(ctx context.Context, pc PromptContext) ([]SystemPart, error)
```

It runs before every request. Its parts are appended after the rest of the system prompt (see ARCHITECTURE §3.9).
IDs should start with `ext:`. Other IDs are prefixed with `ext:<extension name>:`. Contributors should be cheap and
return the same parts for the same input: if a part changes between requests, the provider cannot reuse its prompt
cache.

## Failures are safe

A hook that returns an error or panics never crashes the run. The engine does the safe thing and emits a non-fatal
`error` event (`source: "hook"`, the message names the extension):

| Hook | Safe outcome | `code` |
|---|---|---|
| `BeforeToolCall` | The call is blocked (the model sees why) | `before_tool_call` |
| `AfterToolCall` | The result stays as it was before this hook | `after_tool_call` |
| `TransformContext` | This hook's change is skipped; the chain continues | `transform_context` |
| `SystemPrompt` | This contributor's parts are left out | `system_prompt` |

## Examples

Both live in `core/examples/extensions/` and have tests.

- **`bashguard`** blocks destructive shell commands (`rm -rf /`, force pushes, `git reset --hard`, `mkfs`, writes to
  raw devices, …) with a `BeforeToolCall` hook and tells the model why. It matches text, so it is a guard rail
  against mistakes, not a security boundary. Use a sandboxed `ExecEnv` for untrusted work. `Guard.Rules` replaces the
  default rules.
- **`cachebreak`** marks prompt-cache breakpoints on the last system part and the last tool definition, and
  optionally on the newest message, with a `TransformContext` hook. Its test checks that the provider receives the
  hints and that neither the agent's messages nor the session file contain them.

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
