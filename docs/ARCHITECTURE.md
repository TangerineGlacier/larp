# L.A.R.P. core engine: architecture

Status: **Implemented** (Sprints 0–7; release candidate `core/v1.0.0-rc.1`) · Module: `github.com/sreevatsansridhar/larp/core` (placeholder path, see D-002) ·
Language: **Go 1.26+** · Terminal stack: **Charm** (charm.sh) · Contract version: `1.0.0` (release candidate; `0.1.0` was frozen at the end of Sprint 0)

L.A.R.P. is a minimal, extensible coding-agent harness, written in Go on the Charm ecosystem. This document covers
`core/`, the engine that every other part plugs into. The TUI (Bubble Tea), the model selector/provider layer, prompt
caching, benchmarking and the web UI are built by teammates against the contracts defined here.

The design draws on Pi (`earendil-works/pi`, studied at commit `bd3c9b8`). No Pi code is copied, and Pi is TypeScript,
so nothing could be anyway. Deviations are recorded in `DECISIONS.md`.

---

## 1. Goals and non-goals

**Goals**

1. A small agent loop that streams from any `contract.Provider`, runs tools (in parallel where safe), and can be
   cancelled through `context.Context` or steered at any point. No tool call is ever left without a result.
2. One typed, JSON-safe event stream, consumed unchanged by the Bubble Tea TUI, the web UI (over RPC), and benchmarks.
3. Reliable built-in tools (`read`, `write`, `edit`, `bash`, `grep`, `find`, `ls`) that never call `os` or `os/exec`
   directly. They go through an `ExecEnv`, so they can run locally, in Docker, or in a VM.
4. Append-only JSONL sessions with resume, branching, forking, and compaction that keeps full history on disk.
5. Small, typed extension hooks: tools, `BeforeToolCall`, `AfterToolCall`, `TransformContext`, event listeners, and
   system-prompt contributions.
6. Contracts frozen early (end of Sprint 0) and changed only through the policy in `SPRINT_PLAN.md` §4.
7. **Charm-native at the edges.** The core engine packages import no UI library. `teabridge` turns the event stream into
   Bubble Tea messages. The example CLI and `larp-rpc` use Lip Gloss, `charm.land/log`, and Fang.

**Non-goals for `core/`**

- Real provider adapters (Anthropic, OpenAI, …). The model-selector teammate owns them. Core ships only `MockProvider`.
- The TUI itself (Bubble Tea models, views, keybindings). Core ships only the `teabridge` adapter.
- Cache-breakpoint placement. Core carries `CacheHint` through untouched.
- Benchmark suites and scoring. Core ships `headless.RunTask`.
- MCP, skills, sub-agents, OAuth. These can be built later as extensions.

---

## 2. Repository and package layout

```
larp/
├── go.work                       Go workspace: core/ plus teammates' modules (tui/, providers/, …)
├── .golangci.yml                 golangci-lint v2: gofumpt, revive (doc comments), depguard (layering), …
├── Makefile                      make check | test | cover | build (thin wrappers around go commands)
├── DECISIONS.md
├── CONTRACTS_CHANGELOG.md
├── .github/workflows/ci.yml      lint, vet, test -race on ubuntu, macos, windows
├── docs/                         ARCHITECTURE, SPRINT_PLAN, contracts, events, rpc, extensions, tickets/
└── core/                         module github.com/sreevatsansridhar/larp/core
    ├── go.mod                    go 1.26.10
    ├── contract/                 TYPES + JSON codecs ONLY (stdlib imports only). Teammates import this.
    │   ├── message.go            Message, content blocks, Usage, StopReason, CacheHint
    │   ├── provider.go           Provider, ModelInfo, Request, ProviderEvent, ProviderError
    │   ├── event.go              Event (sealed) + every concrete event type
    │   ├── tool.go               Tool, ToolSpec, ToolResult, ToolContext, ToolUpdate, Concurrency
    │   ├── execenv.go            ExecEnv, FileStat, ExecSpec, ExecResult
    │   ├── extension.go          Extension, ExtensionAPI, hook types
    │   ├── session.go            SessionHeader, SessionEntry, Session, SessionStore
    │   ├── compaction.go         Compactor, CompactionInput, CompactionResult
    │   ├── headless.go           TaskOptions, TaskResult
    │   ├── rpc.go                RPC command/response/event line types
    │   └── version.go            const ContractVersion
    ├── event/                    Bus: Subscribe, Events (iter.Seq), Chan; seq/ts stamping
    ├── execenv/                  LocalEnv, path resolution, process-tree kill, FileTracker
    │   └── docker/               ExecEnv inside a container via docker exec (reference implementation)
    ├── tool/                     Registry, argument validation, truncation helpers, typed-tool helper
    │   └── builtin/              read, write, edit, bash, grep, find, ls
    ├── internal/textedit/        pure edit engine (EOL/BOM handling, matching, hints)
    ├── agent/                    Agent, loop, stream assembler, tool scheduler, queues
    ├── session/                  JSONL store, memory store, tree + context projection
    ├── prompt/                   system-prompt builder, AGENTS.md discovery
    ├── compaction/               token estimation, cut points, Digest and Summary compactors
    ├── extension/                hook runner
    ├── headless/                 RunTask
    ├── rpc/                      JSON-lines server (stdin/stdout)
    ├── teabridge/                Bubble Tea adapter (the ONLY core package importing bubbletea)
    ├── larptest/                 MockProvider, script builders, fixture streams, AssertConsistent, goleak helpers
    ├── cmd/larp-rpc/             RPC binary (Fang + Cobra)
    ├── examples/minimal/         engine + MockProvider; prints events with Lip Gloss (not the TUI)
    └── examples/extensions/      bashguard, cachebreak (see docs/extensions.md)
```

**Layering rule** (enforced by `core/internal/archtest` in `go test`, mirrored by `depguard` for editor feedback).
A package may import only core packages in a strictly lower layer:

| Layer | Packages |
|---|---|
| 0 | `contract` |
| 1 | `event`, `execenv`, `larptest`, `internal/...` helpers |
| 2 | `tool`, `execenv/docker` |
| 3 | `tool/builtin`, `prompt`, `compaction`, `extension`, `session` |
| 4 | `agent` |
| 5 | `headless`, `teabridge` |
| 6 | `rpc`, `examples/extensions/...` (example extension libraries) |
| 7 | `cmd/...`, other `examples/...`, `internal/archtest`, `internal/cmd/...` |

Teammates import `contract`, plus `larptest` for MockProvider and `teabridge` for the TUI.

- `contract` imports only the standard library.
- `tool/...` must not import `os`, `os/exec`, or `syscall`. Only `execenv` and `session` touch the OS.
- `agent` depends on the `contract.Provider` interface, never on a concrete provider.
- Only `teabridge`, `cmd/`, and `examples/` may import `charm.land/...` packages.
- Exported APIs never use `any`/`interface{}` as a value type. Raw JSON is `json.RawMessage`, unions are sealed
  interfaces, and `any` appears only as a generic constraint. An AST test enforces this.

---

## 3. Contracts (`core/contract`)

Go doc comments on every exported identifier are the source of truth. `docs/contracts.md` explains them for teammates.
The code below shows the intended shapes for review. It is not final source.

### 3.1 JSON, unions, and messages

Everything in a message, event, or session entry must survive `json.Marshal` → `json.Unmarshal` unchanged. A test
enforces this on every fixture and every event the integration suite emits.

**Unions are sealed interfaces.** Each concrete type implements an unexported marker method and marshals with a
`"type"` discriminator. Decoding goes through `contract.UnmarshalMessage`, `UnmarshalBlock`, `UnmarshalEvent`, and so on.
Slices of unions have named types (`Blocks`, `Messages`) with `UnmarshalJSON`, so structs containing them decode with
plain `json.Unmarshal`.

```go
// CacheHint is opaque to core: it is carried through untouched. Owned by the caching teammate.
type CacheHint struct {
    Breakpoint bool            `json:"breakpoint,omitempty"`
    TTL        string          `json:"ttl,omitempty"`  // e.g. "5m", "1h"; meaning defined by the provider layer
    Meta       json.RawMessage `json:"meta,omitempty"`
}

// Block is a content block: *TextBlock, *ImageBlock, *ThinkingBlock, or *ToolCallBlock.
type Block interface{ isBlock(); BlockType() BlockType }

type TextBlock     struct { Text string `json:"text"`; Cache *CacheHint `json:"cacheHint,omitempty"` }
type ImageBlock    struct { MimeType string `json:"mimeType"`; Data string `json:"data"` /* base64 */; Cache *CacheHint `json:"cacheHint,omitempty"` }
type ThinkingBlock struct { Thinking, Signature string; Redacted bool; Cache *CacheHint }   // json tags elided
type ToolCallBlock struct {
    ID, Name  string
    Args      json.RawMessage // a JSON object; "{}" if the model's JSON was invalid
    ArgsError string          // set when the argument JSON was invalid; the call fails validation with this text
    Cache     *CacheHint
}

type StopReason string // "end_turn" | "tool_use" | "max_tokens" | "aborted" | "error"

type Cost  struct { Input, Output, CacheRead, CacheWrite, Total float64 }  // USD
type Usage struct {
    InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens int64
    ReasoningTokens *int64 // subset of OutputTokens, when reported
    Cost            *Cost  // computed by core from ModelInfo.Pricing if the provider omits it
}

// Message is *UserMessage, *AssistantMessage, or *ToolResultMessage.
type Message interface{ isMessage(); Role() Role; MessageID() string }

type UserMessage struct {
    ID        string; Timestamp int64 // unix ms
    Content   Blocks                  // TextBlock | ImageBlock
    Origin    Origin                  // "prompt" | "steer" | "follow_up" | "compaction_summary" | "extension"
    Cache     *CacheHint
}
type AssistantMessage struct {
    ID string; Timestamp int64
    Content      Blocks // TextBlock | ThinkingBlock | ToolCallBlock
    Provider, Model string
    StopReason   StopReason
    ErrorMessage string
    Usage        *Usage
    Cache        *CacheHint
}
type ToolResultMessage struct {
    ID string; Timestamp int64
    ToolCallID, ToolName string
    Content Blocks          // TextBlock | ImageBlock: what the model sees
    IsError bool
    Details json.RawMessage // for UIs (diffs, exit codes); never sent to the model
    Cache   *CacheHint
}
```

There is no `system` role. The system prompt travels separately as `[]SystemPart`, so caching can put hints on stable
prefix parts (D-005).

### 3.2 `Provider` (model-selector teammate)

```go
type ModelPricing struct { InputPerMTok, OutputPerMTok, CacheReadPerMTok, CacheWritePerMTok float64 }
type ModelInfo struct {
    ID, Provider, DisplayName string
    ContextWindow, MaxOutputTokens int
    SupportsImages, SupportsThinking bool
    Pricing *ModelPricing
}
type ToolSpec   struct { Name, Description string; InputSchema json.RawMessage; Cache *CacheHint }
type SystemPart struct { ID, Text string; Cache *CacheHint } // ID e.g. "base", "tools", "agents:/repo/AGENTS.md"
type ThinkingLevel string // "off" | "low" | "medium" | "high"

type Request struct {
    System          []SystemPart
    Messages        Messages
    Tools           []ToolSpec
    MaxOutputTokens int
    Thinking        ThinkingLevel
    Metadata        json.RawMessage // pass-through (session id, run id, …)
}

type ProviderError struct {
    Message   string
    Code      ErrorCode // rate_limit | overloaded | auth | context_overflow | invalid_request | network | unknown
    Retryable bool
    Status    int
}

// ProviderEvent is one of: *StreamStart, *StreamTextDelta, *StreamThinkingDelta, *StreamToolCallStart,
// *StreamToolCallArgsDelta, *StreamBlockEnd, *StreamUsage, *StreamRetry, *StreamDone, *StreamError.
// Index is the content-block index within the assistant message being built.
type ProviderEvent interface{ isProviderEvent() }

type Provider interface {
    Info() ModelInfo
    // Stream sends exactly one terminal *StreamDone or *StreamError and then closes the channel. It must not panic
    // for request or model failures. When ctx is cancelled it must stop sending and close the channel promptly.
    Stream(ctx context.Context, req *Request) <-chan ProviderEvent
}
```

**Why a channel instead of `iter.Seq`?** The engine has to `select` on `ctx.Done()` while waiting for the next event,
so that cancellation works even if a provider is stuck in a network read. With a channel it can stop reading at once.
It then drains the channel in a background goroutine so the producer never blocks forever. Core builds the
`AssistantMessage` itself (D-006). It is defensive: a closed channel without a terminal event, a panic in the producer
goroutine (recovered by `larptest` wrappers in tests), or bad indices all become an `error` stop plus an `ErrorEvent`.

### 3.3 Event stream (TUI and web UI teammates)

Every event embeds `EventMeta{Seq int64; TS int64; RunID string}`. `Seq` is monotonic per `Agent`, `TS` is unix ms,
and `RunID` identifies one `Prompt`/`Continue` call. Events marshal as flat JSON objects with a `"type"` field.

```go
type Event interface{ isEvent(); Type() EventType; Meta() EventMeta }

// One struct per event type (fields abbreviated):
AgentStart{ContractVersion string; Model ModelInfo; SessionID string}
TurnStart{Turn int}
MessageStart{Message Message}                          // user, assistant (empty content), tool_result
TextDelta{MessageID string; Index int; Delta string}
ThinkingDelta{MessageID string; Index int; Delta string}
ToolCallStart{MessageID string; Index int; ToolCallID, ToolName string}
ToolCallArgsDelta{MessageID, ToolCallID, Delta string}
ToolCallEnd{MessageID, ToolCallID string; Args json.RawMessage; ArgsError string}
MessageEnd{Message Message}                            // final, complete message
ToolExecutionStart{ToolCallID, ToolName string; Args json.RawMessage}
ToolExecutionUpdate{ToolCallID, ToolName string; Update ToolUpdate}
ToolExecutionEnd{ToolCallID, ToolName string; Result ToolResult; DurationMs int64}
UsageReport{Turn int; Usage, Cumulative Usage}         // JSON type "usage"
TurnEnd{Turn int; Message *AssistantMessage; ToolResults []*ToolResultMessage}
ProviderRetry{Attempt int; DelayMs int64; Error ProviderError}
QueueUpdate{Steering, FollowUp int}
CompactionStart{Reason string; TokensBefore int}
CompactionEnd{TokensAfter int; SummaryMessageID string; Aborted bool}
ErrorEvent{Message string; Source ErrorSource; Code string; Fatal bool}   // JSON type "error"
AgentEnd{Reason EndReason; Turns int; Usage Usage; FinalMessage *AssistantMessage}
```

**Ordering guarantees** (documented in `docs/events.md` and tested):

1. `agent_start` comes first and `agent_end` comes last in every run, including aborted and failed runs.
2. Per turn: `turn_start` → user messages (prompt, steering, …) → assistant `message_start` → deltas → `message_end`
   → `usage` → tool events → tool-result `message_start`/`message_end` pairs (in original call order) → `turn_end`.
   Every tool call gets exactly one `tool_execution_start` and one `tool_execution_end`, including invalid, blocked
   and aborted calls.
3. With parallel tools, `tool_execution_*` events interleave and `tool_execution_end` arrives in completion order.
   Tool-result *messages* are always appended and emitted in original call order.
4. Every tool call in an appended assistant message has exactly one tool result before `turn_end`. This holds even on
   cancellation, where the result is a synthetic `IsError` "Aborted" result.

**Three consumption APIs over one `event.Bus`**:

```go
unsub := agent.Subscribe(func(e contract.Event) { … })    // synchronous callback; returns unsubscribe

for e := range agent.Events(ctx) { … }                     // Go 1.23 range-over-func iterator ("async iterator")
for e := range run.Events() { … }                          // one run; ends after its agent_end

ch := agent.Chan(ctx)                                      // <-chan contract.Event, for select loops and Bubble Tea
```

Every iterator or channel consumer gets its own unbounded buffer, fed by a dedicated goroutine. A slow consumer costs
memory, not loop latency. A callback that panics is recovered and reported once as a non-fatal `ErrorEvent`
(`source: engine`). Other subscribers still receive the event.

**Bubble Tea (`teabridge`)**:

```go
sub := teabridge.Subscribe(agent)              // starts a buffered subscription
func (m model) Init() tea.Cmd { return sub.Next() }
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case teabridge.EventMsg: /* msg.Event is a contract.Event */ return m, sub.Next()
    case teabridge.ClosedMsg: …
    }
}
```

`Next()` returns a `tea.Cmd` that blocks on the subscription channel and returns one event as a `tea.Msg`. The model
re-issues it, and `Update` never blocks. There is also an optional `Coalesce(16*time.Millisecond)` mode, which batches
`TextDelta` events per frame for smooth Glamour re-rendering.

### 3.4 Tools

```go
type ToolUpdate struct {                 // one of three kinds
    Kind    UpdateKind      // "output" | "progress" | "details"
    Stream  string          // "stdout" | "stderr" (Kind == output)
    Chunk   string
    Message string          // Kind == progress
    Details json.RawMessage // Kind == details
}

type ToolResult struct {
    Content Blocks          // TextBlock | ImageBlock
    Details json.RawMessage
    IsError bool
}

type ToolContext struct {
    CWD        string
    Env        ExecEnv
    Files      FileTracker     // stale-write protection, shared per session
    ToolCallID string
    Update     func(ToolUpdate) // becomes ToolExecutionUpdate; no-op after the tool returns
}

type ConcurrencyMode string // "shared" | "keyed" | "exclusive"
type Concurrency struct { Mode ConcurrencyMode; Keys []string }

type Tool interface {
    Spec() ToolSpec                                       // name, description (for the model), JSON Schema
    Concurrency(args json.RawMessage, tc *ToolContext) Concurrency
    // Execute runs the tool. A returned error becomes an IsError result. ctx is cancelled on abort.
    Execute(ctx context.Context, args json.RawMessage, tc *ToolContext) (ToolResult, error)
}
```

`tool.Typed[P]` builds a `contract.Tool` from a parameter struct, a schema, and
`func(ctx, P, *ToolContext) (ToolResult, error)`. Arguments are validated against the schema first, then decoded into
`P` with `DisallowUnknownFields`.

`tool.Registry`: `Add` (error on duplicate), `Replace` (overrides, built-ins included, keeps position), `Remove`,
`Get`, `List`, `Specs` (stable order), `OnChange`.

### 3.5 `ExecEnv` (execution backend)

```go
type FileStat struct { Type FileType; Size int64; ModTime time.Time; Mode fs.FileMode }
type DirEntry struct { Name string; Type FileType }

type ExecSpec struct {           // exactly one of Shell or File
    Shell string                 // run via the platform shell
    File  string; Args []string  // argv, no shell (used by grep/find for rg)
}
type ExecOptions struct {
    Dir string; Env []string; Timeout time.Duration; Stdin []byte
    OnStdout, OnStderr func(chunk []byte)
}
type ExecResult struct { ExitCode int; Signal string; Killed, TimedOut, Aborted bool }

type ExecEnv interface {
    CWD() string
    OS() string                                         // runtime.GOOS of the target environment
    ResolvePath(p string) (string, error)                // ~ expansion, relative → CWD, Clean
    ReadFile(ctx context.Context, path string) ([]byte, error)
    WriteFile(ctx context.Context, path string, data []byte, opts WriteOptions) error   // Atomic, MkdirAll
    Stat(ctx context.Context, path string) (*FileStat, error)       // (nil, nil) if it does not exist
    ReadDir(ctx context.Context, path string) ([]DirEntry, error)
    Realpath(ctx context.Context, path string) (string, error)
    MkdirAll(ctx context.Context, path string) error
    Remove(ctx context.Context, path string) error
    Exec(ctx context.Context, spec ExecSpec, opts ExecOptions) (ExecResult, error)    // kills the whole tree on cancel/timeout
    LookPath(name string) (string, error)
    CreateTemp(ctx context.Context, pattern string, data []byte) (string, error)
}
```

`execenv.Local` is the shipped implementation:

- **Atomic write**: `os.CreateTemp` in the same directory, keep the file mode, `Sync`, `os.Rename`. On Windows, rename
  over an open file can fail, so it retries with bounded backoff.
- **Process trees** on Unix: `SysProcAttr{Setpgid: true}`. On cancel, `SIGTERM` goes to the group, then `SIGKILL`
  after a 2 s grace period.
- **Process trees** on Windows: the child is assigned to a **Job Object** with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`
  (`golang.org/x/sys/windows`). Closing the job kills every descendant. This is more reliable than shelling out to
  `taskkill` (D-016).

### 3.6 Extensions and hooks

Go has no safe dynamic code loading, so extensions are **compiled in**: they are Go values passed to `agent.New`.
Out-of-process extensions can be added later over RPC (D-019).

```go
type BeforeDecision struct {
    Block      bool
    Reason     string          // shown to the model when blocked
    ModifyArgs json.RawMessage // non-nil: replaces args (re-validated)
}
type ToolCallInfo struct { ToolCallID, ToolName string; Args json.RawMessage; Turn int; RunID string }

type BeforeToolCallHook   func(ctx context.Context, call ToolCallInfo) (BeforeDecision, error)
type AfterToolCallHook    func(ctx context.Context, call ToolCallInfo, res ToolResult) (*ResultOverride, error)
type TransformContextHook func(ctx context.Context, req *Request, info TurnInfo) (*Request, error)
type PromptContributor    func(ctx context.Context, pc PromptContext) ([]SystemPart, error)

type ExtensionAPI interface {
    Tools() ToolRegistry
    CWD() string
    Env() ExecEnv
    OnEvent(func(Event)) (unsubscribe func())
    BeforeToolCall(BeforeToolCallHook)
    AfterToolCall(AfterToolCallHook)
    TransformContext(TransformContextHook)
    SystemPrompt(PromptContributor)
}
type Extension interface { Name() string; Setup(api ExtensionAPI) error }
```

- **Order**: hooks run in registration order. `BeforeToolCall` stops at the first `Block`. `ModifyArgs` results
  chain. `AfterToolCall` overrides merge field by field. `TransformContext` hooks chain.
- **Isolation**: `TransformContext` receives a deep copy of the full `Request` (system parts, messages, tools), so
  hints never leak into agent state or the session file.
- **Fail-safe**: a hook that returns an error or panics fails safe. A failing `BeforeToolCall` blocks the call with an
  `IsError` result. A failing `AfterToolCall` keeps the original result. A failing `TransformContext` sends the
  untransformed request. Every case emits `ErrorEvent{Source: hook}`.
- **Early access for caching**: `agent.Options.TransformContext` (a single function) exists from Sprint 1.

### 3.7 Sessions

```go
type SessionHeader struct {
    Type string // "session"
    Version int // 1
    ID, CWD string; CreatedAt int64
    ParentSessionID, ForkedFromEntryID string
}

// SessionEntry is one of: *MessageEntry, *ModelChangeEntry, *CompactionEntry, *BranchEntry, *MetadataEntry,
// *CustomEntry, or *UnknownEntry (preserved verbatim for forward compatibility).
type SessionEntry interface{ isEntry(); Base() EntryBase }
type EntryBase struct { ID string; ParentID *string; Timestamp int64 }

type Session interface {
    Header() SessionHeader
    LeafID() string
    Entries() []SessionEntry
    Append(ctx context.Context, e SessionEntry) (SessionEntry, error) // assigns ID, ParentID = leaf, Timestamp
    BranchFrom(ctx context.Context, entryID string) error             // move leaf within this file
    PathTo(entryID string) ([]SessionEntry, error)                    // root → entry ("" = leaf)
    BuildContext() (Messages, *ModelRef, error)                       // applies compaction
}
type SessionStore interface {
    Create(ctx context.Context, opts CreateOptions) (Session, error)
    Open(ctx context.Context, id string) (Session, error)
    Fork(ctx context.Context, sessionID, entryID string) (Session, error)
    List(ctx context.Context, filter ListFilter) ([]SessionSummary, error)
}
```

- **File**: `$LARP_HOME/sessions/<cwd-slug>/<rfc3339>_<id>.jsonl` (default `LARP_HOME=~/.larp`). Line 1 is the
  header, then one entry per line. Each append is a single `Write` of one full line.
- **Crash tolerance**: the reader skips a torn final line and returns it as a warning. It never fails.
- **Projection**: walk root → leaf. A `compaction` entry on the path makes the context `[summary, kept…]`. All entries
  stay on disk.
- **In-memory**: `session.Memory` implements the same interface for tests and in-memory `RunTask`.

### 3.8 Compaction

```go
type CompactionInput struct {
    Messages Messages; Model ModelInfo; Provider Provider
    EstimatedTokens, TargetTokens int; Reason string // threshold | overflow | manual
}
type CompactionResult struct { Summary *UserMessage; KeepFromIndex int; Details json.RawMessage }
type Compactor interface {
    Name() string
    Compact(ctx context.Context, in CompactionInput) (*CompactionResult, error)   // nil result = skip
}
```

- **Trigger**: before each provider call, core estimates the context: the last real `Usage` plus chars/4 for newer
  messages, and 1600 tokens per image. It compacts when the estimate exceeds
  `ContextWindow − max(MaxOutputTokens, 16k)`. A `context_overflow` provider error compacts and retries once, as a
  new turn (D-045).
- **Cut points** never separate a tool call from its result.
- **Defaults**: `compaction.Digest` is deterministic and must-have. `compaction.Summary` uses the LLM and falls back
  to the digest (should-have).

### 3.9 System prompt assembly

```go
type PromptContext struct { CWD string; Tools []ToolSpec; Model ModelInfo; Env ExecEnv; GlobalDir string }
func prompt.Build(ctx context.Context, pc PromptContext, opts prompt.Options) ([]contract.SystemPart, error)
```

The parts come in a stable order so prompt caching works:

1. `base`
2. `tools`: a usage guide per tool
3. `agents:<path>`: global `$LARP_HOME/AGENTS.md`, then one context file per directory (`AGENTS.md`, or `CLAUDE.md` where
   there is none; `prompt.Options.ContextFileNames`) from the repo root (nearest `.git`) down to
   CWD
4. `env`: CWD, OS, and the date (no time)
5. `ext:<name>` contributions

The prompt is rebuilt only when the tools or context files change (`prompt.Cache`, keyed on the tool specs, the
model, the context files' size and modification time, and the date). `Options.Base` replaces the base part.
`Options.Builder` replaces the whole builder. The agent takes it as `agent.Options.SystemBuilder` and calls it before
every request; a failure keeps the previous prompt and emits a non-fatal `system_prompt` error. Context files over
64 KB are truncated with a note. See D-048.

### 3.10 Headless API and RPC (benchmark and web UI teammates)

```go
type TaskOptions struct {
    Prompt     string; Images []*ImageBlock
    CWD        string
    Provider   Provider
    Tools      []Tool          // nil = all 7 built-ins; headless.ReadOnlyTools() for read/grep/find/ls
    MaxTurns   int             // 0 = 50
    Timeout    time.Duration
    Extensions []Extension
    SystemPrompt string
    Env        ExecEnv         // nil = execenv.Local rooted at CWD
    Persist    bool            // write a JSONL session
    OnEvent    func(Event)
}
type TaskResult struct {
    FinalMessage  *AssistantMessage
    Events        []Event
    Usage         Usage
    Duration      time.Duration
    ToolCallCount int
    EndReason     EndReason // completed | max_turns | aborted | error | timeout
    Messages      Messages
    SessionID     string
}
func headless.RunTask(ctx context.Context, opts TaskOptions) TaskResult   // no error return: failures are in EndReason
```

**JSON-lines RPC** (`rpc.Serve(ctx, in io.Reader, out io.Writer, opts)`; binary `larp-rpc`): one JSON object per line
in each direction. The web UI can use any language for its client. Full protocol in `docs/rpc.md`.

```
→ {"id":"1","type":"prompt","content":"fix the test"}
← {"type":"ready","contractVersion":"1.0.0","capabilities":[…]}
← {"type":"response","id":"1","ok":true,"data":{"runId":"r_…"}}
← {"type":"event","event":{"type":"agent_start","seq":1,…}}
```

**Commands**: `prompt`, `steer`, `follow_up`, `abort`, `get_state`, `get_messages`, `new_session`, `resume_session`,
`list_sessions`, `branch`, `fork`, `compact`, `set_model`, `shutdown`.

**Providers for the binary**: Go has no dynamic imports. `contract.RegisterProvider(name, factory)` works like
`database/sql` drivers. The model-selector teammate's package registers its providers in `init()`. `larp-rpc` ships
with only `--mock script.json`. An integrator `main` (e.g. `cmd/larp` in the TUI module) blank-imports the provider
package and calls `rpc.Serve`. `set_model` resolves through the registry.

---

## 4. Data flow

```
 user / Bubble Tea TUI / web UI / RunTask / RPC
        │ Prompt(ctx, text) · Steer(text) · cancel(ctx) / Abort()
        ▼
┌───────────────────────────────────────────────────────────────────────────────────┐
│ agent.Agent                                                                       │
│  state: Messages, steer/followUp queues, run ctx+cancel, Usage, FileTracker       │
│                                                                                   │
│  ① append UserMessage ──────────────────────────────► Session.Append              │
│  ② for turn := 1..MaxTurns                                                        │
│     ├─ drain steering queue → append user messages                                │
│     ├─ over budget? ─► Compactor ─► Session.Append(CompactionEntry)               │
│     ├─ build Request{System, Messages, Tools}                                     │
│     ├─ TransformContext hooks (caching) ─► req'                                   │
│     ├─ provider.Stream(ctx, req') ── <-chan ProviderEvent ──┐                     │
│     │                                                       ▼                     │
│     │   assembler: select{event, ctx.Done} → AssistantMessage + delta events,     │
│     │              usage → cost via ModelInfo.Pricing                             │
│     ├─ append AssistantMessage ─────────────────────► Session.Append              │
│     ├─ no tool calls? → follow-up queue? → else END                               │
│     ├─ scheduler: validate (jsonschema) → BeforeToolCall → shared/keyed/exclusive │
│     │     goroutines: tool.Execute(ctx, args, tc{Env, Files, Update})             │
│     │                   └─► ExecEnv (execenv.Local → os, os/exec, pgid/job object)│
│     │     AfterToolCall → ToolResultMessages in source order ─► Session.Append     │
│     └─ TurnEnd, UsageReport                                                       │
│  ③ AgentEnd{Reason, Usage, FinalMessage}                                          │
└──────────────┬────────────────────────────────────────────────────────────────────┘
               │ every step emits contract.Event{Seq, TS, RunID}
               ▼
           event.Bus ──► Subscribe callbacks (extensions' OnEvent)
                     ──► Events(ctx) iter.Seq / run.Events() (RunTask collector)
                     ──► Chan(ctx) ──► teabridge ──► Bubble Tea Update (TUI)
                     ──► rpc.Serve ──► stdout JSON lines ──► web UI process
```

---

## 5. Agent loop semantics

### 5.1 Turns and termination

A **turn** is one provider call plus the tool calls it requested. A run ends in one of these ways:

- **`completed`**: the model stopped calling tools and the follow-up queue is empty.
- **`max_turns`**: the turn limit was reached. Tool calls from the last turn still get results.
- **`aborted`**: the run's context was cancelled.
- **`error`**: a non-retryable provider error, or the provider gave up retrying.

On `max_tokens`, an incomplete tool call gets an `IsError` result explaining that the output was truncated.

### 5.2 Parallel tool calls

1. **Prepare** each call in source order: parse args, validate, run `BeforeToolCall`, resolve concurrency.
2. **Schedule**:
   - `shared` calls run concurrently with each other.
   - `keyed` calls are serialized per key and run in parallel across different keys.
   - An `exclusive` call is a barrier. It waits for all earlier calls and blocks all later ones.
3. **Collect** results into a slice indexed by call position. Tool-result messages are appended in source order.
4. **Defaults**:
   - `read`, `grep`, `find`, `ls`: shared.
   - `write`, `edit`: keyed on the real path.
   - `bash`: exclusive.
   - Any tool that doesn't declare a mode: exclusive.

All concurrency tests run under `go test -race`.

### 5.3 Abort (context cancellation)

Each run gets a `context.WithCancelCause` derived from the caller's ctx. `Agent.Abort()` calls cancel with
`ErrAborted`. Cancelling the caller's ctx works the same way.

| Stage | Behaviour |
|---|---|
| Before provider call / `TransformContext` | No assistant message is appended. `AgentEnd{aborted}`. |
| Streaming | The assembler stops selecting. The channel is drained in the background. Partial text is kept and the message gets `StopReason: aborted`. Incomplete tool-call blocks are dropped. Complete ones get synthetic "Aborted by user" results. |
| Tool execution | Running tools see `ctx.Done()`, and `bash` kills its process tree. Unstarted calls get "Aborted before execution". |
| Compaction | Nothing is appended. `CompactionEnd{Aborted: true}`. |

**Invariant**: `larptest.AssertConsistent(messages)` holds after every abort. The agent stays reusable afterwards.
`goleak` verifies that no goroutines leak.

### 5.4 Steering and follow-up

- **`Steer(content)`** queues a message that is injected at the next turn boundary: after the current tool batch and
  before the next provider call.
- **`FollowUp(content)`** (should-have) queues a message that runs only when the agent would otherwise stop.
- Both emit `QueueUpdate`.
- Calling `Prompt` while a run is active returns `ErrBusy`.

### 5.5 Errors

| Failure | Becomes |
|---|---|
| Unknown tool, invalid args, or bad args JSON | An `IsError` result with model-readable validation errors |
| Tool returns an error or panics | An `IsError` result. A panic is recovered, and its stack goes in `Details`, never to the model. |
| `BeforeToolCall` blocks | An `IsError` result with the hook's reason |
| Provider `RetryEvent` | A `ProviderRetry` event |
| Provider `ErrorEvent` | The assistant message is appended with `StopReason: error`, then a fatal `ErrorEvent` and `AgentEnd{error}` |
| Subscriber panics | A non-fatal `ErrorEvent{Source: engine}` |
| Session write fails | A fatal `ErrorEvent{Source: session}`, and the run is cancelled |

---

## 6. Built-in tools (summary)

| Tool | Params | Key behaviour |
|---|---|---|
| `read` | `path, offset?, limit?` | Numbered lines. Limits: 2000 lines or 50 KB, and lines over 2000 chars are cut. The truncation note gives the next `offset`. A NUL-byte sniff refuses binary files. png/jpeg/gif/webp (detected by magic bytes) come back as `ImageBlock` (max 5 MB). The read is recorded in `FileTracker`. |
| `write` | `path, content` | Creates parent directories and writes atomically. Refused if the file is stale, or if it exists but was never read (configurable). Returns bytes and lines written. `Details` holds a diff when a file is overwritten. |
| `edit` | `path, edits[{oldText,newText,replaceAll?}]` | Every edit matches against the original file. Overlapping edits are rejected. All edits apply or none do. BOM, CRLF/LF and the trailing newline are preserved. A miss returns a hint (whitespace, unicode or nearest-window) and is never applied. Multiple matches report the count and line numbers. `Details` holds a unified diff (`go-udiff`). |
| `bash` | `command, timeoutSec?` | Timeout defaults to 120 s, max 600 s. Output streams as `output` updates (at most 20 per second). Abort or timeout kills the whole process tree. Large output keeps the first 200 and last 1800 lines (50 KB), and the full output goes to a temp file. The exit code is returned. |
| `grep` | `pattern, path?, glob?, ignoreCase?, literal?, context?, limit?` | Uses `rg --json` when installed, otherwise a Go walker with `.gitignore` support and RE2. Capped at 100 matches by default. |
| `find` | `pattern, path?, limit?` | Uses `rg --files --glob` when installed, otherwise the Go walker with `doublestar`. Respects `.gitignore`. Capped at 1000 by default. |
| `ls` | `path?, all?` | Lists type and size. Directories first. Capped at 500 entries. |

**Stale writes**: `FileTracker` records mtime, size and SHA-256 of each file read. If mtime or size changes, the file is
re-hashed. When the content differs, the write fails with *"x changed on disk since you last read it; read it
again"*. **Writes outside CWD** are refused by default (D-012). Reads are allowed.

---

## 7. Testing strategy

| Layer | How |
|---|---|
| Contracts | JSON round-trip on golden fixtures (`testdata/`), sealed-union exhaustiveness checks, the no-`any` AST test, and the import-graph test |
| Tools | A table-driven test per tool in a `t.TempDir()`. Cases: CRLF, BOM, empty file, no trailing newline, unicode, external change, path outside CWD, symlink escape, binary, 10 MB file, 1M-line output, timeout, cancel with grandchild processes. |
| Edit engine | Table tests plus **Go native fuzzing** (`FuzzApplyEdits`). An edit followed by its inverse must restore the original bytes. |
| Agent loop | `MockProvider` scripts. Golden event-type sequences in `testdata/sequences/*.golden`, updated with `-update`. |
| Abort | A matrix that cancels at each labelled point (`MockProvider.PauseAt`), checks `AssertConsistent`, checks for goroutine leaks with `goleak`, and confirms the next `Prompt` succeeds. |
| Integration | Multi-turn read → edit → bash in a temp repo. Checks the final bytes and the full event sequence. |
| RPC | Builds `larp-rpc` and drives it over stdio with `os/exec`. |
| TUI bridge | `teabridge` tested with `teatest` (x/exp/teatest) or a minimal model |
| CI | ubuntu, macOS and Windows on Go 1.26 and stable. Every test runs with `-race`. Coverage must be at least 90% for `tool/...`, `internal/textedit`, `agent` and `event`, and 80% overall (`covercheck`). |

---

## 8. Dependencies (proposed; justified in `DECISIONS.md`)

| Module | Used by | Why |
|---|---|---|
| `github.com/santhosh-tekuri/jsonschema/v6` | `tool` | Full JSON Schema validation with clear error paths |
| `github.com/aymanbagabas/go-udiff` | `tool/builtin` | Unified diffs. No dependencies. Maintained by a Charm developer. |
| `github.com/bmatcuk/doublestar/v4` | `tool/builtin` | `**` globs for `find` and `grep --glob` |
| gitignore matcher (chosen in CORE-032 spike) | `tool/builtin` | `.gitignore` semantics for the Go fallback walker |
| `golang.org/x/sys` | `execenv` | Windows Job Objects |
| `golang.org/x/text` | `internal/textedit` | NFKC normalization for edit hints |
| `charm.land/bubbletea/v2` | `teabridge` only | The TUI integration point |
| `charm.land/lipgloss/v2`, `charm.land/log/v2` | `examples`, `cmd` | Styled output and logging (`log` is a `slog.Handler`; engine packages take `*slog.Logger`) |
| `charm.land/fang/v2` (+ `spf13/cobra`) | `cmd/larp-rpc` | The CLI |
| test: `github.com/google/go-cmp`, `go.uber.org/goleak` | tests | Readable diffs, goroutine leak checks |

---

## 9. Deviations from Pi

| Topic | Pi (TypeScript) | L.A.R.P. (Go) | Why |
|---|---|---|---|
| Language/UI | TS + own TUI framework | Go + Charm | Project direction |
| Abort | `AbortSignal` | `context.Context` with cause | Idiomatic Go |
| Provider stream | async iterable; provider builds partial message | `<-chan ProviderEvent`; core assembles | Cancel via `select`; thinner provider contract |
| Event shape | `message_update` wraps full partial message | Flat deltas with ids | Smaller socket payloads |
| System prompt | System messages in the transcript | `[]SystemPart` beside messages | Cacheable prefix parts |
| Execution backend | Per-tool `*Operations` | One `ExecEnv` | Single seam for Docker/VM |
| Edit misses | Applies fuzzy match | Fails with a hint | No silent corruption |
| Stale writes | Not enforced | `FileTracker` | Spec requirement |
| Concurrency | parallel/sequential | shared/keyed/exclusive | Parallel edits to different files |
| Extensions | TS modules loaded at runtime | Compiled-in Go values | Go has no safe dynamic loading |
| Schemas | TypeBox | Plain JSON Schema (`json.RawMessage`) | Cross-language (RPC) and no authoring lock-in |
| Windows tree kill | `taskkill /T /F` | Job Objects | Kernel-enforced, no race |
