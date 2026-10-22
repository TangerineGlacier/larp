# L.A.R.P. core engine: architecture

Status: **Draft for Phase 0 review** · Package: `@larp/core` · Contract version: `0.1.0` (frozen at end of Sprint 0)

L.A.R.P. is a minimal, extensible coding-agent harness. This document covers `packages/core`, the engine that every
other part of L.A.R.P. plugs into. The TUI, model selector/provider layer, prompt caching, benchmarking, and web UI are
built by teammates against the contracts defined here.

The design draws on Pi (`earendil-works/pi`, studied at commit `bd3c9b8`). No Pi code is copied. Where we deviate from
Pi, the reason is in `DECISIONS.md`.

---

## 1. Goals and non-goals

**Goals**

1. A small agent loop that streams from any `ModelProvider`, runs tools (in parallel where safe), and can be aborted or
   steered at any point without leaving orphaned tool calls.
2. One typed, JSON-safe event stream that the TUI, web UI, RPC mode, and benchmarks all consume unchanged.
3. Reliable built-in tools (`read`, `write`, `edit`, `bash`, `grep`, `find`, `ls`) that never touch `fs` or
   `child_process` directly. They go through an `ExecEnv`, so they can run locally, in Docker, or in a VM.
4. Append-only JSONL sessions with resume, branching, forking, and compaction that never loses history on disk.
5. Small, typed extension hooks: tools, `beforeToolCall`, `afterToolCall`, `transformContext`, event listeners, and
   system-prompt contributions.
6. Contracts frozen early (end of Sprint 0) and changed only through the policy in `SPRINT_PLAN.md` §4.

**Non-goals for `@larp/core`**

- Real provider adapters (Anthropic, OpenAI, …). The model-selector teammate owns these. Core ships only `MockProvider`.
- Any terminal or browser rendering. Core emits events; UIs render them.
- Cache-breakpoint placement. Core carries `cacheHint` through untouched; the caching teammate decides where hints go.
- Benchmark task suites and scoring. Core ships `runTask`; the benchmark teammate builds on it.
- MCP, skills, sub-agents, OAuth, and a package manager. These can be built later as extensions.

---

## 2. Repository and module layout

```
larp/
├── package.json                  npm workspaces root ("workspaces": ["packages/*"])
├── biome.json                    lint + format (one config for all packages)
├── tsconfig.base.json            strict, ESM, NodeNext, erasableSyntaxOnly
├── DECISIONS.md                  non-obvious decisions and deviations from Pi
├── CONTRACTS_CHANGELOG.md        every change to a teammate-facing contract
├── .github/workflows/ci.yml      lint, typecheck, test on ubuntu, macos, windows
├── examples/
│   └── minimal.ts                engine + MockProvider, prints events (not the TUI)
├── docs/
│   ├── ARCHITECTURE.md           this file
│   ├── SPRINT_PLAN.md
│   ├── contracts.md              teammate-facing reference for contracts/
│   ├── events.md                 every event, with example payloads
│   ├── rpc.md                    JSON-lines protocol
│   └── tickets/CORE-XXX.md       one GitHub-issue-ready file per ticket
└── packages/
    └── core/
        ├── package.json          name "@larp/core"; exports ".", "./contracts", "./testing"
        ├── src/
        │   ├── contracts/        TYPES ONLY (plus CONTRACT_VERSION). No runtime deps. Teammates import this.
        │   │   ├── json.ts           JsonValue, JsonObject
        │   │   ├── messages.ts       Message, content blocks, Usage, StopReason, CacheHint
        │   │   ├── provider.ts       ModelProvider, ModelInfo, ProviderRequest, ProviderEvent, ProviderError
        │   │   ├── events.ts         AgentEvent union
        │   │   ├── tools.ts          ToolDefinition, ToolResult, ToolContext, ToolUpdate
        │   │   ├── exec-env.ts       ExecEnv, FileStat, ExecSpec, ExecResult
        │   │   ├── extensions.ts     Extension, ExtensionApi, hook signatures
        │   │   ├── session.ts        SessionHeader, SessionEntry, SessionStore, Session
        │   │   ├── compaction.ts     Compactor, CompactionInput, CompactionResult
        │   │   ├── headless.ts       RunTaskOptions, TaskResult
        │   │   ├── rpc.ts            RpcCommand, RpcResponse, RpcEventLine
        │   │   └── index.ts          CONTRACT_VERSION + re-exports
        │   ├── agent/            Agent class, loop, stream assembler, tool scheduler, queues, abort
        │   ├── events/           EventBus (subscribe + async iterator), seq/ts stamping
        │   ├── tools/            registry, validation, the 7 built-ins, truncation, edit engine, diff
        │   ├── exec/             LocalExecEnv, path resolution, process-tree kill, FileStateTracker
        │   ├── session/          JsonlSessionStore, InMemorySessionStore, tree + context projection
        │   ├── context/          system-prompt builder, AGENTS.md discovery, token estimation, compaction
        │   ├── extensions/       hook runner, extension loader
        │   ├── headless/         runTask, RPC server (stdin/stdout JSON lines), larp-rpc bin
        │   ├── testing/          MockProvider, script builders, temp-dir helpers (exported as ./testing)
        │   └── index.ts
        └── test/                 unit/ integration/ abort/ rpc/ fixtures/
```

**Layering rule** (enforced by a Biome `noRestrictedImports` rule plus a test):

```
contracts  ←  events  ←  exec  ←  tools  ←  agent  ←  context/session/extensions  ←  headless
   ▲ teammates import only from here (and testing/ for MockProvider)
```

- `contracts/` imports nothing outside itself.
- `tools/` may import only `contracts/` and `exec/` helpers that take an `ExecEnv`. Tool code never imports `node:fs` or
  `node:child_process`. Only `exec/local-exec-env.ts` and `session/jsonl-store.ts` may import them.
- `agent/` depends on `ModelProvider` only, never on a concrete provider.

**Package exports**

| Subpath | Contents | Runtime deps |
|---|---|---|
| `@larp/core/contracts` | Types + `CONTRACT_VERSION` | none |
| `@larp/core` | `Agent`, `ToolRegistry`, built-in tools, `LocalExecEnv`, sessions, `buildSystemPrompt`, `runTask`, `runRpcServer` | see `DECISIONS.md` |
| `@larp/core/testing` | `MockProvider`, script helpers, fixture event streams | none extra |

---

## 3. Contracts (`packages/core/src/contracts/`)

These shapes are the frozen surface. TSDoc on every field is the source of truth; `docs/contracts.md` explains them
for teammates. Code below is the intended shape for review, not final source.

### 3.1 JSON and messages (lingua franca)

Everything in a message, event, or session entry must be `JsonValue`. There are no `Date`, `Error`, `Buffer`,
`undefined`-only fields, `Map`, or class instances. Images are base64 strings.

```ts
export type JsonValue = string | number | boolean | null | JsonValue[] | { [key: string]: JsonValue };
export type JsonObject = { [key: string]: JsonValue };

/** Opaque caching hint. Core passes it through and never reads it. Owned by the caching teammate. */
export interface CacheHint {
  breakpoint?: boolean;
  ttl?: string;           // e.g. "5m" | "1h"; meaning is defined by the provider layer
  meta?: JsonObject;      // free-form, for provider-specific needs
}

export interface TextBlock     { type: "text"; text: string; cacheHint?: CacheHint }
export interface ImageBlock    { type: "image"; mimeType: string; data: string /* base64 */; cacheHint?: CacheHint }
export interface ThinkingBlock { type: "thinking"; thinking: string; signature?: string; redacted?: boolean; cacheHint?: CacheHint }
export interface ToolCallBlock {
  type: "tool_call"; id: string; name: string;
  args: JsonObject;       // parsed arguments ({} if parsing failed)
  argsError?: string;     // set when the model's argument JSON was invalid; the call fails validation with this text
  cacheHint?: CacheHint;
}

export type StopReason = "end_turn" | "tool_use" | "max_tokens" | "aborted" | "error";

export interface Cost  { input: number; output: number; cacheRead: number; cacheWrite: number; total: number } // USD
export interface Usage {
  inputTokens: number; outputTokens: number; cacheReadTokens: number; cacheWriteTokens: number;
  reasoningTokens?: number;     // subset of outputTokens, when reported
  cost?: Cost;                  // computed by core from ModelInfo.pricing if the provider omits it
}

export interface UserMessage {
  role: "user"; id: string; timestamp: number;
  content: (TextBlock | ImageBlock)[];
  origin?: "prompt" | "steer" | "follow_up" | "compaction_summary" | "extension";
  cacheHint?: CacheHint;
}
export interface AssistantMessage {
  role: "assistant"; id: string; timestamp: number;
  content: (TextBlock | ThinkingBlock | ToolCallBlock)[];
  provider: string; model: string;
  stopReason: StopReason; errorMessage?: string; usage?: Usage;
  cacheHint?: CacheHint;
}
export interface ToolResultMessage {
  role: "tool_result"; id: string; timestamp: number;
  toolCallId: string; toolName: string;
  content: (TextBlock | ImageBlock)[];   // what the model sees
  isError: boolean;
  details?: JsonValue;                    // for UIs (diffs, exit codes); never sent to the model
  cacheHint?: CacheHint;
}
export type Message = UserMessage | AssistantMessage | ToolResultMessage;
```

There is no `system` role in `Message`. The system prompt travels separately as `SystemPromptPart[]`, so the caching
teammate can put hints on stable prefix parts. This differs from Pi, which carries the system prompt in transcript
system messages (see `DECISIONS.md`).

### 3.2 `ModelProvider` (model-selector teammate)

```ts
export interface ModelPricing { inputPerMTok: number; outputPerMTok: number; cacheReadPerMTok?: number; cacheWritePerMTok?: number }
export interface ModelInfo {
  id: string; provider: string; displayName?: string;
  contextWindow: number; maxOutputTokens: number;
  supportsImages: boolean; supportsThinking: boolean;
  pricing?: ModelPricing;
}
export interface ToolSpec { name: string; description: string; inputSchema: JsonObject; cacheHint?: CacheHint }
export interface SystemPromptPart { id: string; text: string; cacheHint?: CacheHint }  // id e.g. "base", "tools", "agents:/repo/AGENTS.md"
export type ThinkingLevel = "off" | "low" | "medium" | "high";

export interface ProviderRequest {
  system: SystemPromptPart[];
  messages: Message[];
  tools: ToolSpec[];
  maxOutputTokens?: number;
  thinking?: ThinkingLevel;
  metadata?: JsonObject;          // pass-through (session id, run id, …)
}

export interface ProviderError {
  message: string;
  code: "rate_limit" | "overloaded" | "auth" | "context_overflow" | "invalid_request" | "network" | "unknown";
  retryable: boolean; status?: number;
}

/** `index` is the content-block index within the assistant message being built. */
export type ProviderEvent =
  | { type: "start"; model?: string }
  | { type: "text_delta"; index: number; delta: string }
  | { type: "thinking_delta"; index: number; delta: string }
  | { type: "tool_call_start"; index: number; id: string; name: string }
  | { type: "tool_call_args_delta"; index: number; delta: string }
  | { type: "block_end"; index: number; signature?: string; redacted?: boolean }
  | { type: "usage"; usage: Partial<Usage> }                   // may arrive more than once; last value wins per field
  | { type: "retry"; attempt: number; delayMs: number; error: ProviderError }   // provider retries; core only reports
  | { type: "done"; stopReason: "end_turn" | "tool_use" | "max_tokens" }
  | { type: "error"; error: ProviderError };

export interface ModelProvider {
  readonly info: ModelInfo;
  /**
   * Stream one assistant response. Must not throw for request or model failures. End with exactly one
   * `done` or `error` event. Should stop promptly when `signal` aborts. Core also stops reading on abort.
   */
  stream(request: ProviderRequest, signal: AbortSignal): AsyncIterable<ProviderEvent>;
}
```

Core builds the `AssistantMessage` from these events. Providers do not need to. Core is defensive: if a provider throws,
ends without `done`/`error`, or sends malformed indices, core converts this into an `error` stop and an `error` event.

### 3.3 Event stream (TUI and web UI teammates)

Every event has `{ type, seq, ts, runId }`: `seq` is a monotonic integer per `Agent`, `ts` is epoch ms, and `runId`
identifies one `prompt()`/`continue()` call. Every event survives a `JSON.stringify`/`JSON.parse` round trip
unchanged. A test enforces this on every event the integration suite emits.

```ts
type Base = { seq: number; ts: number; runId: string };
export type AgentEvent = Base & (
  | { type: "agent_start"; contractVersion: string; model: ModelInfo; sessionId?: string }
  | { type: "turn_start"; turn: number }
  | { type: "message_start"; message: Message }                    // user, assistant (empty content), tool_result
  | { type: "text_delta"; messageId: string; index: number; delta: string }
  | { type: "thinking_delta"; messageId: string; index: number; delta: string }
  | { type: "tool_call_start"; messageId: string; index: number; toolCallId: string; toolName: string }
  | { type: "tool_call_args_delta"; messageId: string; toolCallId: string; delta: string }
  | { type: "tool_call_end"; messageId: string; toolCallId: string; args: JsonObject; argsError?: string }
  | { type: "message_end"; message: Message }                      // final, complete message
  | { type: "tool_execution_start"; toolCallId: string; toolName: string; args: JsonObject }
  | { type: "tool_execution_update"; toolCallId: string; toolName: string; update: ToolUpdate }
  | { type: "tool_execution_end"; toolCallId: string; toolName: string; result: ToolResultPayload; durationMs: number }
  | { type: "usage"; turn: number; usage: Usage; cumulative: Usage }
  | { type: "turn_end"; turn: number; message: AssistantMessage; toolResults: ToolResultMessage[] }
  | { type: "provider_retry"; attempt: number; delayMs: number; error: ProviderError }
  | { type: "queue_update"; steering: number; followUp: number }
  | { type: "compaction_start"; reason: "threshold" | "overflow" | "manual"; tokensBefore: number }
  | { type: "compaction_end"; tokensAfter: number; summaryMessageId: string; aborted?: boolean }
  | { type: "error"; error: { message: string; source: "provider" | "tool" | "hook" | "engine" | "session"; code?: string; fatal: boolean } }
  | { type: "agent_end"; reason: "completed" | "max_turns" | "aborted" | "error"; turns: number; usage: Usage; finalMessage?: AssistantMessage }
);
```

**Ordering guarantees** (documented in `docs/events.md` and tested):

1. `agent_start` comes first and `agent_end` comes last in every run, including aborted and failed runs.
2. Per turn: `turn_start` → assistant `message_start` → deltas → `message_end` → `usage` → tool events → tool-result
   `message_start`/`message_end` pairs (in original call order) → `turn_end`.
3. With parallel tools, `tool_execution_start`/`update`/`end` interleave across calls, and `tool_execution_end` arrives
   in completion order. Tool-result *messages* are always appended and emitted in the assistant's original call order.
4. Every `tool_call_end` in a `message_end` with `stopReason: "tool_use"` has exactly one matching tool result before
   `turn_end`. This holds even on abort, where the result is a synthetic `isError: true` "Aborted" result.

**Two consumption APIs** over the same `EventBus`:

```ts
const off = agent.subscribe((e) => render(e));            // sync callback; returns unsubscribe
for await (const e of agent.events()) { … }               // all future events until agent.dispose()
for await (const e of run.events) { … }                   // events of one run; ends after its agent_end
```

Iterators have unbounded per-consumer buffers and never apply backpressure to the loop. A slow consumer costs memory,
not latency. A listener that throws is isolated: core reports it once as an `error` event (`source: "engine"`) and keeps
calling other listeners.

### 3.4 Tools

```ts
export type ToolUpdate =
  | { kind: "output"; stream: "stdout" | "stderr"; chunk: string }
  | { kind: "progress"; message: string }
  | { kind: "details"; details: JsonValue };

export interface ToolResult<D extends JsonValue = JsonValue> {
  content: (TextBlock | ImageBlock)[]; details?: D; isError?: boolean;
}
export type ToolResultPayload = { content: (TextBlock | ImageBlock)[]; details?: JsonValue; isError: boolean };

export interface ToolContext {
  readonly cwd: string;
  readonly env: ExecEnv;
  readonly files: FileStateTracker;     // stale-write protection, shared per session
  readonly signal: AbortSignal;
  readonly toolCallId: string;
  onUpdate(update: ToolUpdate): void;   // becomes tool_execution_update; ignored after the tool settles
}

/** How a call may overlap with others in the same batch. */
export type ToolConcurrency =
  | { mode: "shared" }                         // read-only; runs alongside anything except "exclusive"
  | { mode: "keyed"; keys: string[] }          // e.g. resolved file paths; serialized per key
  | { mode: "exclusive" };                     // runs alone (bash default)

export interface ToolDefinition<P extends JsonObject = JsonObject, D extends JsonValue = JsonValue> {
  name: string;                 // /^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/
  label?: string;               // UI display name
  description: string;          // written for the model
  parameters: JsonObject;       // JSON Schema (draft 2020-12 subset); validated before execute
  concurrency?: ToolConcurrency | ((params: P, ctx: ToolContext) => ToolConcurrency);   // default: exclusive
  execute(params: P, ctx: ToolContext): Promise<ToolResult<D>>;   // may throw; core converts to isError
}
```

`ToolRegistry`: `add(tool)` throws on duplicate name, `replace(tool)` overrides (built-ins included), `remove(name)`,
`get`, `list()`, `toSpecs()`. Built-ins register through the same API, so an extension can replace `bash` with a
sandboxed version without special cases.

### 3.5 `ExecEnv` (execution backend)

```ts
export interface FileStat { type: "file" | "dir" | "symlink" | "other"; size: number; mtimeMs: number; mode: number }
export interface DirEntry { name: string; type: FileStat["type"] }
export type ExecSpec = { shell: string } | { file: string; args: string[] };   // shell string, or argv without a shell
export interface ExecOptions {
  cwd?: string; env?: Record<string, string>; timeoutMs?: number; signal?: AbortSignal;
  onStdout?(chunk: string): void; onStderr?(chunk: string): void;
  stdin?: string;
}
export interface ExecResult { exitCode: number | null; signal: string | null; timedOut: boolean; aborted: boolean }

export interface ExecEnv {
  readonly cwd: string;
  readonly platform: "posix" | "win32";
  resolvePath(input: string): string;                   // ~ expansion, relative→absolute against cwd, normalize
  readFile(path: string): Promise<Uint8Array>;
  writeFile(path: string, data: Uint8Array, opts?: { atomic?: boolean; mkdirp?: boolean }): Promise<void>;
  stat(path: string): Promise<FileStat | null>;         // null = does not exist
  readdir(path: string): Promise<DirEntry[]>;
  realpath(path: string): Promise<string>;
  mkdir(path: string, opts?: { recursive?: boolean }): Promise<void>;
  remove(path: string): Promise<void>;
  exec(spec: ExecSpec, opts: ExecOptions): Promise<ExecResult>;    // kills the whole process tree on abort/timeout
  which(binary: string): Promise<string | null>;
  createTempFile(prefix: string, data: Uint8Array): Promise<string>;  // returns path
}
```

`LocalExecEnv` is the only shipped implementation. Atomic write = write `.<name>.larp-<rand>.tmp` in the same
directory, keep the original file mode, `fsync`, then `rename`. On Windows, `rename` over an open file can fail with
`EPERM`/`EBUSY`, so it retries with bounded backoff.

### 3.6 Extensions and hooks

```ts
export type BeforeToolCallDecision =
  | void
  | { action: "block"; reason: string }                // becomes an isError tool result with `reason`
  | { action: "modify"; params: JsonObject };          // re-validated against the schema before execution

export interface ToolCallInfo { toolCallId: string; toolName: string; params: JsonObject; turn: number; runId: string }

export interface ExtensionApi {
  readonly tools: ToolRegistry;
  readonly cwd: string;
  readonly env: ExecEnv;
  on(listener: (e: AgentEvent) => void): () => void;
  beforeToolCall(hook: (call: ToolCallInfo, signal: AbortSignal) => Promise<BeforeToolCallDecision> | BeforeToolCallDecision): void;
  afterToolCall(hook: (call: ToolCallInfo, result: ToolResultPayload, signal: AbortSignal) =>
    Promise<Partial<ToolResultPayload> | void> | Partial<ToolResultPayload> | void): void;
  transformContext(hook: (request: ProviderRequest, info: { turn: number; model: ModelInfo }, signal: AbortSignal) =>
    Promise<ProviderRequest> | ProviderRequest): void;
  systemPrompt(contributor: (ctx: PromptContext) => Promise<SystemPromptPart[]> | SystemPromptPart[]): void;
}
export interface Extension { name: string; setup(api: ExtensionApi): void | Promise<void> }
```

- Hooks run in registration order. `beforeToolCall` stops at the first `block`; `modify` results chain.
  `afterToolCall` overrides merge shallowly, field by field. `transformContext` hooks chain, each getting the previous
  output.
- `transformContext` receives the **whole** `ProviderRequest` (system parts, messages, tools). Caching needs all three.
  Core passes a `structuredClone`, so a hook can mutate freely. Core reads the hook's output once and does not keep it
  in agent state: hints never leak into the session file unless the hook put them on messages core already holds.
- A hook that throws fails safe. In `beforeToolCall`, the call is blocked with an `isError` result naming the hook. In
  `afterToolCall`, the original result is kept. In `transformContext`, the untransformed request is used. Every case
  emits an `error` event with `source: "hook"`.
- `AgentOptions.transformContext` (a single function) exists from Sprint 1, so the caching teammate is not blocked on
  the full extension system (Sprint 6).

### 3.7 Sessions

```ts
export interface SessionHeader { type: "session"; version: 1; id: string; cwd: string; createdAt: number;
  parentSessionId?: string; forkedFromEntryId?: string }
interface EntryBase { id: string; parentId: string | null; timestamp: number }
export type SessionEntry = EntryBase & (
  | { type: "message"; message: Message }
  | { type: "model_change"; provider: string; model: string }
  | { type: "compaction"; summary: UserMessage; firstKeptEntryId: string; tokensBefore: number; tokensAfter: number; compactor: string }
  | { type: "branch"; fromEntryId: string }                // marks a leaf move, so resume lands on the right branch
  | { type: "metadata"; key: string; value: JsonValue }     // name, labels, tags
  | { type: "custom"; namespace: string; data: JsonValue }  // extension data; ignored by core context building
);

export interface SessionSummary { id: string; path: string; cwd: string; createdAt: number; updatedAt: number;
  name?: string; messageCount: number; firstUserText?: string; parentSessionId?: string }

export interface Session {
  readonly header: SessionHeader;
  readonly leafId: string | null;
  entries(): readonly SessionEntry[];
  append(entry: DistributiveOmit<SessionEntry, "id" | "parentId" | "timestamp">): Promise<SessionEntry>;  // parentId = leaf
  branchFrom(entryId: string): Promise<void>;          // move leaf within this file (tree branch)
  pathTo(entryId?: string): SessionEntry[];            // root → entry (default: leaf)
  buildContext(): { messages: Message[]; model?: { provider: string; model: string } };   // applies compaction
}
export interface SessionStore {
  create(opts: { cwd: string; parentSessionId?: string; forkedFromEntryId?: string }): Promise<Session>;
  open(id: string): Promise<Session>;
  fork(sessionId: string, entryId: string): Promise<Session>;   // new file containing the path to entryId
  list(filter?: { cwd?: string; limit?: number }): Promise<SessionSummary[]>;
}
```

- File: `$LARP_HOME/sessions/<cwd-slug>/<iso-time>_<id>.jsonl` (default `LARP_HOME=~/.larp`). Line 1 is the header,
  then one entry per line. Only appends. Each append is one `write` of one complete line.
- A reader tolerates a torn last line (crash mid-write): it skips the line and reports it, never throws.
- **Context projection**: walk root → leaf. If the path holds a `compaction` entry, the context is
  `[summary, …messages from firstKeptEntryId onward]`. All entries stay on disk.
- `InMemorySessionStore` implements the same interface for tests and for `runTask` when persistence is off.

### 3.8 Compaction

```ts
export interface CompactionInput {
  messages: Message[]; model: ModelInfo; provider: ModelProvider;
  estimatedTokens: number; targetTokens: number; reason: "threshold" | "overflow" | "manual"; signal: AbortSignal;
}
export interface CompactionResult { summary: UserMessage; keepFromIndex: number; details?: JsonValue }
export interface Compactor { readonly name: string; compact(input: CompactionInput): Promise<CompactionResult | null> }
```

- **Trigger**: before each provider call, core estimates context tokens. It uses the last real `usage` plus a
  chars/4 estimate for newer messages. If the estimate exceeds `contextWindow − reserve` (default
  `reserve = max(maxOutputTokens, 16k)`), it compacts. A provider `error` with code `context_overflow` compacts and
  retries once.
- **Cut points** never split a tool call from its result. The kept tail always starts at a user message or at an
  assistant message whose tool results are all kept.
- **Defaults**: `DigestCompactor` (deterministic, no model call) builds a structured digest of the dropped turns: the
  user requests, files read or changed, commands run with exit codes, and the last assistant text. It ships as the
  must-have default. `SummaryCompactor` (should-have) asks the provider for a summary and falls back to the digest on
  failure.

### 3.9 System prompt assembly

```ts
export interface PromptContext { cwd: string; tools: ToolSpec[]; model: ModelInfo; env: ExecEnv; globalDir: string }
export type SystemPromptBuilder = (ctx: PromptContext) => Promise<SystemPromptPart[]>;
export function buildSystemPrompt(ctx: PromptContext, opts?: { base?: string; contributors?: SystemPromptBuilder[] }): Promise<SystemPromptPart[]>;
```

The parts come in a stable order so prompt caching works:

1. `base`: L.A.R.P.'s default instructions, or an override.
2. `tools`: a short usage guide for each active tool. Full schemas go in `ProviderRequest.tools`.
3. `agents:<path>` for each context file: global `$LARP_HOME/AGENTS.md` first, then `AGENTS.md` files from the repo
   root down to `cwd`. The repo root is the nearest ancestor holding `.git`. Without a repo, only `cwd` is checked.
4. `env`: cwd, platform, and date (date only, no time, so the prefix stays stable within a day).
5. `ext:<name>`: extension contributions, in registration order.

The prompt is built once per run and rebuilt only when the tool set or context files change. A rebuild per turn would
break caching.

### 3.10 Headless API and RPC (benchmark and web UI teammates)

```ts
export interface RunTaskOptions {
  prompt: string | (TextBlock | ImageBlock)[];
  cwd: string; provider: ModelProvider;
  tools?: ToolDefinition[] | "default" | "read-only";   // default: "default" (all 7 built-ins)
  maxTurns?: number;                                    // default 50
  timeoutMs?: number; signal?: AbortSignal;
  extensions?: Extension[]; systemPrompt?: string;
  env?: ExecEnv; session?: Session | "memory" | "persist";   // default "memory"
  onEvent?: (e: AgentEvent) => void;
}
export interface TaskResult {
  finalMessage: AssistantMessage | null;
  events: AgentEvent[];
  usage: Usage;
  durationMs: number;
  toolCallCount: number;
  endReason: "completed" | "max_turns" | "aborted" | "error" | "timeout";
  messages: Message[];
  sessionId?: string;
}
export function runTask(opts: RunTaskOptions): Promise<TaskResult>;   // never rejects for agent failures
```

**JSON-lines RPC** (`larp-rpc` bin, or `runRpcServer({ input, output, providerFactory })` in-process): one JSON object
per line in each direction. Full protocol in `docs/rpc.md`.

```ts
export type RpcCommand = { id: string } & (
  | { type: "prompt"; content: string | (TextBlock | ImageBlock)[] }
  | { type: "steer"; content: string } | { type: "follow_up"; content: string }
  | { type: "abort" }
  | { type: "get_state" } | { type: "get_messages" }
  | { type: "new_session" } | { type: "resume_session"; sessionId: string }
  | { type: "list_sessions"; limit?: number }
  | { type: "branch"; entryId: string } | { type: "fork"; entryId: string }
  | { type: "compact" }
  | { type: "set_model"; model: string }        // delegated to the injected ModelResolver; error if none
  | { type: "shutdown" }
);
export type RpcOutLine =
  | { type: "ready"; contractVersion: string; capabilities: string[] }
  | { type: "response"; id: string; ok: true; data?: JsonValue }
  | { type: "response"; id: string; ok: false; error: { code: string; message: string } }
  | { type: "event"; event: AgentEvent };

/** Supplied by the model-selector teammate; optional. */
export interface ModelResolver { resolve(model: string): Promise<ModelProvider> }
```

`prompt` replies right away (`ok: true, data: { runId }`). Events then stream. Invalid JSON gets a `response` with
`id: "unknown"` and `code: "parse_error"`, and the server keeps running. stdout carries protocol lines only; logs go to
stderr.

---

## 4. Data flow

```
 user / TUI / web UI / runTask / RPC
        │ prompt(text) · steer(text) · abort()
        ▼
┌───────────────────────────────────────────────────────────────────────────────────┐
│ Agent                                                                             │
│  state: messages[], queues{steer,followUp}, AbortController, usage, FileStateTracker
│                                                                                   │
│  ① append UserMessage ──────────────────────────────► Session.append(message)     │
│  ② loop (turn = 1..maxTurns)                                                      │
│     ├─ drain steering queue → append user msgs                                    │
│     ├─ compaction check ── over budget? ─► Compactor ─► Session.append(compaction)│
│     ├─ build ProviderRequest {system parts, context msgs, tool specs}             │
│     ├─ transformContext hooks (caching) ─► request'                               │
│     ├─ provider.stream(request', signal) ─────────────┐                           │
│     │                                                 ▼                           │
│     │   StreamAssembler: ProviderEvent → AssistantMessage + text/thinking/        │
│     │                    tool_call_* deltas, usage → cost via ModelInfo.pricing   │
│     ├─ append AssistantMessage ──────────────────────► Session.append(message)    │
│     ├─ no tool calls? → follow-up queue? → else END                               │
│     ├─ ToolScheduler                                                              │
│     │    for each call (source order): validate args (ajv) → beforeToolCall       │
│     │    schedule by concurrency (shared / keyed / exclusive)                     │
│     │    execute(params, ctx{env, files, signal, onUpdate})                        │
│     │        │   ▲ ExecEnv (LocalExecEnv → fs / child_process, tree kill)         │
│     │    afterToolCall → ToolResultMessage (source order) ─► Session.append       │
│     └─ turn_end, usage                                                            │
│  ③ agent_end{reason, usage, finalMessage}                                         │
└──────────────┬────────────────────────────────────────────────────────────────────┘
               │ every step emits AgentEvent{seq, ts, runId}
               ▼
           EventBus ──► subscribe() callbacks (TUI, extensions' on())
                    ──► events() / run.events async iterators (web UI bridge, runTask collector)
                    ──► RPC server → stdout JSON lines → web UI process
```

Session file for a two-turn run (abbreviated):

```jsonl
{"type":"session","version":1,"id":"s_01J…","cwd":"/repo","createdAt":1792000000000}
{"type":"message","id":"e1","parentId":null,"timestamp":…,"message":{"role":"user","content":[{"type":"text","text":"fix the test"}],…}}
{"type":"message","id":"e2","parentId":"e1",…,"message":{"role":"assistant","content":[{"type":"tool_call","id":"tc1","name":"read","args":{"path":"a.ts"}}],"stopReason":"tool_use",…}}
{"type":"message","id":"e3","parentId":"e2",…,"message":{"role":"tool_result","toolCallId":"tc1","isError":false,…}}
{"type":"message","id":"e4","parentId":"e3",…,"message":{"role":"assistant","content":[{"type":"text","text":"Done."}],"stopReason":"end_turn",…}}
```

---

## 5. Agent loop semantics

### 5.1 Turn and termination

- A **turn** is one provider call plus the tool calls it requested.
- A run ends when one of these happens:
  - The assistant stops without tool calls and the follow-up queue is empty (`completed`).
  - `maxTurns` is reached (`max_turns`). Pending tool calls of the last turn still execute, so no tool call is left
    without a result.
  - An abort (`aborted`).
  - A non-retryable provider error, or the provider's retries are exhausted (`error`).
- `stopReason: "max_tokens"` with a truncated tool call: complete calls run. An incomplete call gets an `isError`
  result telling the model its output was cut off.

### 5.2 Parallel tool calls

1. In source order: parse args, validate, run `beforeToolCall`, resolve concurrency.
2. Schedule: `shared` calls run together. `keyed` calls are serialized per key and run in parallel across different
   keys. An `exclusive` call waits for all earlier calls and blocks all later ones, which keeps a sequential barrier
   around bash.
3. Results are collected by index. Tool-result messages are appended and persisted in source order once the batch
   settles.
4. Defaults: `read`/`grep`/`find`/`ls` = shared. `write`/`edit` = keyed on the resolved real path. `bash` = exclusive.
   Unknown/extension tools default to exclusive, the safe choice.

### 5.3 Abort

One `AbortController` per run. `agent.abort()` or an external `signal` triggers it.

| Stage at abort | Behaviour |
|---|---|
| Before provider call / during `transformContext` | No assistant message is appended. `agent_end{aborted}` follows. |
| During streaming | Core stops reading the stream (`iterator.return()`). The partial `AssistantMessage` keeps its streamed text, gets `stopReason: "aborted"`, and is appended. Tool-call blocks that never got `block_end` are dropped from the message. Completed ones get synthetic "Aborted by user" error results. |
| During tool execution | The signal reaches every running tool. `bash` kills its process tree. Unstarted calls get "Aborted before execution" error results. Running calls finish with what they have plus an abort note. |
| During compaction | Compaction is abandoned and nothing is appended. `compaction_end{aborted:true}` is emitted. |
| Between turns / during hooks | Hooks receive the signal. Core checks `signal.aborted` after every await. |

**Invariant, checked by `assertConsistent(messages)` in every abort test**: every `tool_call` in an appended assistant
message has exactly one `tool_result` after it and before the next assistant message. The agent stays usable: the next
`prompt()` works.

### 5.4 Steering and follow-up

- `agent.steer(content)`: queued while running and injected at the next turn boundary, after the current tool batch
  and before the next provider call. Tool calls already requested are never skipped. A steer call while idle starts a
  normal run.
- `agent.followUp(content)` (should-have): processed only when the agent would otherwise stop.
- Both emit `queue_update`. Injected messages appear as normal `message_start`/`message_end` with `origin`.
- `prompt()` while a run is active throws `AgentBusyError`. Callers use `steer`/`followUp` instead.

### 5.5 Errors

| Failure | Becomes |
|---|---|
| Unknown tool / invalid args / args JSON parse error | `isError` tool result with a model-readable message (schema path + expected vs got) |
| Tool throws | `isError` tool result: `Error: <message>`. The stack goes to `details`, not to the model. |
| `beforeToolCall` blocks | `isError` tool result with the hook's `reason` |
| Provider `retry` event | `provider_retry` event. The loop keeps waiting on the same stream. |
| Provider `error` | `AssistantMessage{stopReason:"error"}` appended, `error` event (`fatal: true`), `agent_end{error}` |
| Event listener throws | `error` event (`source: "engine"`, not fatal). Other listeners still run. |
| Session write fails | `error` event (`source: "session"`, fatal). The run aborts, so memory never runs ahead of disk without notice. |

---

## 6. Built-in tools (summary; details in tickets)

All file tools resolve paths through `env.resolvePath` and use `ToolContext.files` (FileStateTracker).

| Tool | Params | Key behaviour |
|---|---|---|
| `read` | `path, offset?, limit?` (1-based lines) | `cat -n`-style numbered lines. Limits: 2000 lines / 50 KB per call, lines over 2000 chars are cut. The truncation note gives the exact next `offset`. NUL-byte sniff refuses binary files. png/jpg/gif/webp are returned as `ImageBlock` (≤ 5 MB). Records mtime + size + sha256 in the tracker. |
| `write` | `path, content` | Creates parent dirs. Atomic. Refuses if the file changed since it was last read. Overwriting an existing file that was never read is refused (configurable). Returns bytes and lines. `details` has a diff if the file existed. |
| `edit` | `path, edits: [{oldText, newText, replaceAll?}]` | Every edit is matched against the **original** content. Overlapping edits are rejected. All edits apply or none do. Preserves BOM, CRLF/LF (and mixed-file majority), and trailing newline. A miss gives a hint: whitespace/indent-insensitive match location or nearest fuzzy window with line numbers. Multiple matches report the count and line numbers. Unified diff in `details`. |
| `bash` | `command, timeoutSec?` | Default timeout 120 s, max 600 s. Streams `output` updates (throttled to ≤ 20/s per call). Kills the whole tree on abort or timeout. Head 200 + tail 1800 lines / 50 KB kept, full output written to a temp file whose path is reported. Returns the exit code. |
| `grep` | `pattern, path?, glob?, ignoreCase?, literal?, context?, limit?` | Uses `rg --json` when `env.which("rg")` finds it. Otherwise a JS walker with `.gitignore` support and JS `RegExp`. The default cap of 100 matches is reported when hit. Matching lines over 500 chars are cut. |
| `find` | `pattern (glob), path?, limit?` | `rg --files --glob` or a JS walker + `picomatch`. Respects `.gitignore`. Default cap 1000. |
| `ls` | `path?, all?` | Entries with type (`file`/`dir`/`symlink`) and size. Directories first, then alphabetical. Cap 500 entries. |

**Stale-write protection** (`FileStateTracker`, keyed by real path): `read` records `{mtimeMs, size, hash}`. `write`/
`edit` re-`stat` the file. If `mtimeMs` or `size` changed, they re-hash to rule out a touch-only false positive, and
fail with *"`a.ts` changed on disk since you last read it. Read it again before editing."* if the content differs.
Successful writes update the record, so the agent's own consecutive edits never trip it.

**Paths outside `cwd`**: reads are allowed. Writes and edits outside `cwd` are refused unless
`AgentOptions.allowWritesOutsideCwd` is set. Symlinks are resolved first, so a link cannot escape.

---

## 7. Testing strategy

| Layer | How |
|---|---|
| Contracts | Type tests (`expectTypeOf`). A JSON round-trip test on fixture events/messages. A test that `contracts/` imports nothing else. |
| Tools | Unit tests against `LocalExecEnv` in a fresh temp dir per test. Cases: CRLF, BOM, empty file, no trailing newline, unicode/emoji/combining marks, mid-session external change, outside-cwd path, symlink escape, binary, 10 MB file, 1 M-line output, timeout, abort with grandchild processes. |
| Agent loop | `MockProvider` scripts. Assertions on exact event-type sequences (golden files in `test/fixtures/sequences/`). |
| Abort | A matrix test: abort at each of N labelled points (`MockProvider` exposes hooks like `pauseAt("tool_call_args_delta", 2)`), then `assertConsistent`, then `prompt()` again succeeds. |
| Integration | Multi-turn read → edit → bash in a temp repo. Final file contents and full event sequence asserted. |
| RPC | Spawn `larp-rpc --mock script.json` as a child process and drive it over stdio. |
| CI | ubuntu, macos, windows × Node 22. Coverage thresholds: 90% lines/branches on `src/tools/` and `src/agent/`, 80% elsewhere. |

---

## 8. Dependencies (proposed; justified in `DECISIONS.md`)

| Dependency | Why | Alternative rejected |
|---|---|---|
| `ajv` | Standard JSON Schema validation with good error paths. Tool schemas stay plain JSON (they cross process boundaries and come from extensions). | TypeBox ties schema authoring to one library. A hand-written validator is a source of bugs. |
| `diff` (jsdiff) | Unified diffs for `edit`/`write` details. Zero deps. | Writing Myers diff ourselves. |
| `ignore` | `.gitignore` semantics for the JS grep/find fallback. Zero deps. | Re-implementing gitignore precedence rules. |
| `picomatch` | Glob matching for the `find` fallback and `grep --glob`. Zero deps. | `node:path.matchesGlob` is still experimental in Node 22. |
| dev: `typescript`, `vitest`, `@vitest/coverage-v8`, `@biomejs/biome`, `@types/node` | Stack requirements | — |

No dependency for process-tree killing (own code: POSIX process groups, `taskkill /T /F` on Windows), IDs
(`crypto.randomUUID`), or token estimation.

---

## 9. Deviations from Pi (summary; details in `DECISIONS.md`)

| Topic | Pi | L.A.R.P. | Why |
|---|---|---|---|
| Event shape | Nested `message_update` that wraps the provider event plus the full partial message | Flat `text_delta`, `tool_call_args_delta`, … with ids | Smaller payloads over the socket. Simpler web UI. Matches the spec's event list. |
| System prompt | System messages inside the transcript | `SystemPromptPart[]` beside the messages | Stable, cacheable prefix parts with `cacheHint`. Simpler provider adapters. |
| Execution backend | Per-tool `*Operations` interfaces | One `ExecEnv` for all tools | One seam for Docker/VM backends. |
| Edit misses | Falls back to fuzzy matching and **applies** the fuzzy match | Fails with a hint and never applies a fuzzy match | Predictable edits. The model re-issues with exact text. |
| Stale writes | Not enforced | Enforced via `FileStateTracker` | Spec requirement |
| Concurrency | Per-tool `parallel`/`sequential` | `shared` / `keyed` / `exclusive` | Lets parallel edits to *different* files run together. |
| Assistant message assembly | Provider builds the partial message | Core builds it from deltas | Thinner provider contract for the teammate |
