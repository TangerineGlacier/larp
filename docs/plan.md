# PLAN.md: Go port of pi with a decision-native core

As of 2026-10-22. Based on pi at commit `bd3c9b8` (21 Oct 2026) and the Bifrost notes in `bifrost-for-pi-go-port.md`. Paths like `pi/packages/agent/src/agent-loop.ts` are relative to your Harnesses folder.

## 1. Goals

1. Learn how a coding harness works by porting pi's core to Go, one layer at a time, with a working program at the end of each milestone.
2. Use Bifrost for model providers behind pi-shaped Go types, as the Bifrost notes recommend.
3. Build the decision layer into the core, not as plugins, for the four ideas:
   - intelligent model routing
   - tool, MCP and skill selection and classification
   - agentic memory
   - context and caching management
4. An interactive TUI built on the Charm ecosystem (Bubble Tea, Bubbles, Lip Gloss, Glamour), not a port of pi's own TUI framework.
5. Subagents as a built-in feature. Pi leaves them out on purpose; we add them (section 5, S1).

Low priority, but planned: OAuth subscription logins (Claude Pro/Max, ChatGPT/Codex, GitHub Copilot) and telemetry.

**Non-goals:** the extension/plugin system, package manager, HTML export, and byte-for-byte parity with every pi feature.

The module name `harness` below is a placeholder.

**Toolchain:** Go 1.27.3 or newer, set as `go 1.27.3` in `go.mod`. Bifrost's `core/go.mod` requires it; everything else needs less. Charm v2 libraries need 1.26.0 to 1.26.7 and import from `charm.land/...` (for example `charm.land/bubbletea/v2`), and the official MCP Go SDK needs 1.25.0. Checked against each repo's `go.mod` on 22 Oct 2026.

## 2. What pi is, and what we port

Pi is about 130k lines of TypeScript (non-test). Most of it is provider code, the TUI and the extension system. The core loop is small.

| Package | Lines | What it does | Decision |
|---|---|---|---|
| `packages/agent` | 2.5k | The agent loop, agent state, tool execution, steering and follow-up queues | Port fully. This is the heart of the harness |
| `packages/ai` | 27.7k | Message types, event stream, model catalog, 13.5k lines of provider wire code, classifier APIs | Port the types, event stream and classifier API. Bifrost replaces the provider wire code |
| `packages/coding-agent` | 76k | Session orchestration, JSONL sessions, tools, compaction, prompts, skills, settings, modes, extensions | Port a scoped subset (table below) |
| `packages/tui` | 19.6k | Custom terminal UI framework | Don't port. Replaced by Bubble Tea, Bubbles, Lip Gloss and Glamour (M7). Read pi's `modes/interactive/` for behavior, not code |
| `packages/mcp` | 3.3k | MCP client | Later. Use the official Go MCP SDK instead of porting |
| `packages/telemetry` | 1.2k | Span and metrics interfaces with no-op backends | Low priority (L2). Use OpenTelemetry Go behind the same small interface and in-memory backends |
| `packages/durable` | 27k | A newer durable harness; its examples include a subagent extension | Don't port. Read `test/examples/22-subagent-foreground.ts` and `23-subagent-background.ts` as reference for S1 |
| `chord`, `codemode`, `env`, `evals` | — | Extras | Skip |

### coding-agent: file-level scope

| Area | Files in `packages/coding-agent/src/core/` | Lines | Port when |
|---|---|---|---|
| Tools | `tools/read.ts`, `write.ts`, `edit.ts`, `edit-diff.ts`, `bash.ts`, `grep.ts`, `find.ts`, `ls.ts`, `truncate.ts` | — | M2 |
| Sessions | `session-manager.ts` (JSONL v3 tree, entries, projection) | ~2.7k | M3 (append, load, project; tree and fork later) |
| Message conversion | `messages.ts` (`convertToLlm`) | 0.2k | M1 |
| Orchestration | `agent-session.ts` | 4.4k | M4. Re-implement the thin parts (prompt loop persist, retry, auto-compact). Don't translate line by line |
| Modes | `modes/print-mode.ts`, `json-event.ts`, `modes/rpc/` | 2.0k | Print and JSON in M4, RPC in M6 |
| System prompt and context | `system-prompt.ts`, `resource-loader.ts` (AGENTS.md and context files) | 0.2k+ | M5 |
| Skills | `skills.ts` | 0.5k | M5 |
| Compaction | `compaction/compaction.ts`, `utils.ts` | 1.3k | M5 |
| Settings and models | `settings-manager.ts`, `model-registry.ts`, `model-resolver.ts` | 2.4k | M1–M4, minimal: one settings file, env API keys, model lookup by provider/id |
| Routing | `virtual-models.ts` | 0.2k | D1. Pi's own routing concept; the model for our router |
| Caching | `cache-warmer.ts`, `cache-stats.ts` | 0.5k+ | D2 |
| Tool discovery | `extensions/tool-search/` (BM25 over tool metadata, deferred tool exposure) | 0.3k | D3 |
| MCP | `mcp-servers.ts`, `extensions/mcp/` | 4.6k | Later |
| Branch summaries | `compaction/branch-summarization.ts` | 0.4k | Later |
| Interactive mode | `modes/interactive/interactive-mode.ts` (7k) and `components/` | — | M7. Rebuild in Bubble Tea; use pi only as a feature reference |
| OAuth logins | `pi/packages/ai/src/auth/` (`credential-store.ts`, `oauth/anthropic.ts`, `openai-codex.ts`, `github-copilot.ts`, `pkce.ts`, `callback-server.ts`, `device-code.ts`) | ~1.2k | L1, low priority. Copilot may come free through Bifrost |
| Telemetry | `telemetry.ts` (install-telemetry opt-in) + `packages/telemetry` | — | L2, low priority |
| Skip | `extensions/`, `package-manager.ts`, `export-html/`, `bug-report*.ts`, `remote-catalog-provider.ts`, `project-trust.ts`, `tools/powershell.ts`, `codemode` | — | Not planned |

Pi already has decision-model support you can port directly:

- `pi/packages/ai/src/types.ts` (lines ~673–720): classifier types with `choice`, `score` and `bool` (Noul) questions and answers.
- `pi/packages/ai/src/api/system-one-shared.ts`: the TypeSafe `/v1/systemone` wire format.
- `pi/packages/ai/src/api/llama-cpp-classify.ts`: on-device classification through llama-server log-probabilities, with no generated tokens.
- `pi/packages/ai/src/api/openai-decisions.ts`: OpenAI's Decisions API.

## 3. Target architecture

```
cmd/harness/        CLI entry: flags, mode selection
internal/
  ai/                pi-owned types: Message, ContentBlock, Usage, Model, AssistantEvent
    catalog/         model catalog (pi's data, embedded JSON)
    bifrostx/        the ONLY package that imports Bifrost
    faux/            fake provider for tests
  agent/             the loop (port of agent-loop.ts), Agent state, queues
  tools/             read, write, edit, bash, grep, find, ls, truncate
  session/           JSONL v3 store, tree, projection to context
  compaction/        cut points, summaries, eviction strategies
  prompt/            system prompt, AGENTS.md and context files, skills
  hooks/             compiled-in hook chain (replaces pi's extensions)
  decide/            decision layer
    classify/        System One client, llama-server classify, LLM fallback
    policy/          hooks.yaml: thresholds, tiers, floors
    log/             decision log, joined to outcomes
    route/ tools/ memory/ context/   one package per idea
  memory/            memory store (files + index)
  subagent/          subagent tool (pi's shape): agent files, child runs, session links (D-100)
    team/            future (F1): task graph, coordinator, teams, worktrees, budgets
  auth/              API keys now; OAuth credential store and flows later (L1)
  telemetry/         small span/metric interface; no-op now, OpenTelemetry later (L2)
  modes/             print, json, rpc
  tui/               Bubble Tea app (M7): built as core/cmd/larp's interactive mode instead (D-071)
```

The TUI is just another consumer of the agent's event channel, like print, JSON and RPC modes. Nothing under `agent/`, `session/` or `decide/` imports Charm packages.

### How a request flows, and where each idea plugs in

```
user prompt
  │
  ▼
agent loop ──► PrepareRequest ────────────── [1 ROUTING] pick model + thinking level
             │  TransformContext ─────────── [4 CONTEXT] keep, evict, set cache breakpoints
             │  ActiveTools ──────────────── [2 TOOLS] shortlist tools, MCP, skills
             │  MemoryRecall ──────────────── [3 MEMORY] retrieve or not; which memories
             ▼
StreamFunc ──► bifrostx adapter ──► Bifrost core ──► provider
             │
             ▼
assistant message with tool calls
             │
             ├─► BeforeToolCall ──────────── [2 TOOLS] risk tier, block, ask
             ├─► execute tool
             ├─► AfterToolCall ───────────── [2 TOOLS] error class; [4] trim output
             ▼
FinishTurn ──────────────────────────────── [1 ROUTING] verify, escalate (sticky)
                                             [3 MEMORY] collect memory candidates
             │
             ▼
session JSONL ──► auto-compact? ──────────── [4 CONTEXT] relevance-based eviction
session end ──────────────────────────────── [3 MEMORY] consolidate: add, update, delete
```

### Hooks instead of plugins

Pi exposes these points through its agent loop config (`pi/packages/agent/src/types.ts`) and its extension events. In Go, compile them in as a hook chain. You get the same seams without a plugin runtime:

```go
// internal/hooks/hooks.go
type Hooks struct {
    PrepareRequest   []func(ctx context.Context, r *RequestState) error                              // model, thinking
    TransformContext []func(ctx context.Context, msgs []agent.Message) ([]agent.Message, error)
    BeforeToolCall   []func(ctx context.Context, c *ToolCallCtx) (*BlockResult, error)
    AfterToolCall    []func(ctx context.Context, c *ToolResultCtx) (*ResultOverride, error)
    FinishTurn       []func(ctx context.Context, t *TurnCtx) (TurnDecision, error)
    BeforeCompact    []func(ctx context.Context, p *CompactionPrep) error
    SessionEnd       []func(ctx context.Context, s *SessionCtx) error
}
```

| Pi seam (TypeScript) | Go hook | Used by |
|---|---|---|
| `prepareRequest` (returns `model`, `thinkingLevel`, `context`) | `PrepareRequest` | Routing, tool shortlist, memory recall |
| `transformContext` | `TransformContext` | Context management |
| `beforeToolCall` (`{block, reason, terminate}`) | `BeforeToolCall` | Risk tier, permission |
| `afterToolCall` (replace `content`, `isError`, `terminate`) | `AfterToolCall` | Error class, output trimming |
| `finishTurn` (`continue` / `end`) | `FinishTurn` | Verify-then-escalate, stuck detection, memory candidates |
| `session_before_compact` event | `BeforeCompact` | Relevance-based eviction |
| `RequestState.Tools` | Tool shortlist | — |
| `setActiveTools()` + tool exposure | — | — |
| `virtual-models.ts` route with `ModelRouteReason` | `PrepareRequest` + `route` package | Routing |

## 4. Core Go types (port first)

Port these from `pi/packages/ai/src/types.ts` and `pi/packages/agent/src/types.ts`. Keep JSON tags identical to pi's field names so sessions and RPC stay compatible.

```go
// internal/ai/types.go
type Message struct { // tagged union by Role
    Role    string         `json:"role"` // "system" | "user" | "assistant" | "toolResult"
    Content []ContentBlock `json:"content"`
    // assistant-only fields: Model, Provider, Usage, StopReason, ErrorMessage …
}

type ContentBlock struct { // tagged union by Type; custom UnmarshalJSON
    Type      string          `json:"type"` // "text" | "thinking" | "image" | "toolCall"
    Text      string          `json:"text,omitempty"`
    Thinking  string          `json:"thinking,omitempty"`
    Signature string          `json:"thinkingSignature,omitempty"`
    ID        string          `json:"id,omitempty"`
    Name      string          `json:"name,omitempty"`
    Arguments json.RawMessage `json:"arguments,omitempty"`
}

type AssistantEvent struct { // start, text_*, thinking_*, toolcall_*, done, error
    Type         string
    ContentIndex int
    Delta        string
    Partial      *Message // assembled so far; final on done/error
}

// Never returns an error: failures end the stream with StopReason "error" or "aborted".
type StreamFunc func(ctx context.Context, m Model, c TranscriptContext, o StreamOptions) <-chan AssistantEvent
```

Check field names against pi's source before freezing them. The JSON tags above are illustrative.

## 5. Milestones

Each milestone ends with something you can run. Core milestones (M) come first; decision milestones (D) build on them.

### M0 · Bifrost spike (1–2 days)

**Build:** a throwaway program that streams one Anthropic request with thinking and a tool call through Bifrost, replays the signed thinking block on turn two, and cancels mid-stream.

**Port from:** nothing yet; read `pi/packages/ai/src/utils/event-stream.ts` for the event shape.

**Done when:** the four behaviors work, and you've measured binary size and build time.

**You learn:** how streaming LLM APIs and reasoning signatures actually behave.

### M1 · Types, event stream, fake provider, the loop (1–2 weeks)

**Build:** ai types, faux provider, bifrostx adapter (the ~300-line event translator), and agent loop with one dummy tool.

**Port from:**
- `pi/packages/ai/src/types.ts` (Message, content, Usage, Model, events)
- `pi/packages/ai/src/providers/faux.ts` (scripted responses for tests)
- `pi/packages/agent/src/agent-loop.ts` (959 lines), `agent.ts`, `types.ts`
- `pi/packages/coding-agent/src/core/messages.ts` (`convertToLlm`)

**Go notes:** the loop is a `for` over turns. Run parallel tool calls with `errgroup`, but emit their results in the original call order, as pi does. Steering and follow-up queues are mutex-guarded slices drained at the same points pi drains them.

**Done when:** pi's `agent-loop.test.ts` cases pass when ported to Go against faux (tool-result order, queue drain points, termination hints).

**You learn:** the agent loop: turns, tool calls, stop reasons, steering.

### M2 · Tools (1 week)

**Build:** read, write, edit, bash, grep, find, ls, with output truncation.

**Port from:** `pi/packages/coding-agent/src/core/tools/`.

**Go notes:**
- `truncate.ts`: keep pi's limits (2,000 lines, 50 KB) and its head/tail rules.
- `edit-diff.ts`: exact match first, then pi's progressive fuzzy normalization (LF, NFKC and so on). Use `golang.org/x/text/unicode/norm` for NFKC.
- grep and find shell out to `rg` and `fd`, as pi does. Keep that; don't reimplement search.
- bash: `exec.CommandContext` with a process group, so abort kills children.
- Tool schemas: hand-write JSON Schema per tool, or generate from structs with `invopop/jsonschema`.

**Done when:** a scripted faux session reads, edits and tests a small repo.

**You learn:** what makes tools reliable for a model: truncation, clear errors, fuzzy edits.

### M3 · Sessions (1 week)

**Build:** append-only JSONL store, entry types, and projection from entries to LLM context.

**Port from:** `pi/packages/coding-agent/src/core/session-manager.ts`.

**Scope now:** entry types `session`, `message`, `model_change`, `thinking_level_change`, `usage`, `compaction`, `custom`, `custom_message`, `context_edit`. Keep the `id`/`parentId` tree and `version: 3` header. Later: `branch_summary`, `label`, `fork` and tree navigation.

**Done when:** a session written by your Go harness loads in pi, and the reverse.

**You learn:** why an append-only tree makes resume, fork and compaction simple.

### M4 · A usable harness: orchestration plus print and JSON modes (1 week)

**Build:** the session runner (prompt loop persist), retries, model selection by `provider/id`, env API keys, `harness -p "…"` print mode and JSON event mode.

**Port from:** the relevant parts of `agent-session.ts`, `modes/print-mode.ts`, `modes/json-event.ts`, plus a minimal `settings-manager.ts` and `model-resolver.ts`.

**Done when:** you use it on a real small task end to end with a real model.

**You learn:** how the pieces compose, and where your earlier abstractions were wrong.

### M5 · System prompt, context files, skills, compaction (1–2 weeks)

**Port from:** `system-prompt.ts`, `resource-loader.ts` (AGENTS.md and similar files), `skills.ts`, `compaction/compaction.ts` (`shouldCompact`, `findCutPoint`, `prepareCompaction`, `generateSummary`).

**Go notes:** make compaction a Strategy interface from the start. Pi's summarizer becomes the default strategy, and D2 adds a relevance-based one.

**Done when:** a long session auto-compacts and keeps working; skills load from `.agents/skills` or your chosen folder.

**You learn:** token estimation, cut points, and why compaction loses information.

### M6 · RPC mode (3–5 days)

**Port from:** `modes/rpc/rpc-types.ts`. Start with `prompt`, `steer`, `follow_up`, `abort`, `get_state`, `set_model`, `compact`, `get_entries`.

**Done when:** a small script drives the harness over stdin/stdout. This becomes your test and eval driver for the decision layer.

### M7 · Interactive TUI with Charm (2–3 weeks)

**Build:** a Bubble Tea app that consumes the agent's event channel.

| Piece | Charm library | Pi reference (behavior only) |
|---|---|---|
| Chat transcript, scrollable | `bubbles/viewport` | `modes/interactive/chat-viewport.ts` |
| Assistant markdown, code blocks | `glamour` (re-render the streaming message on each delta; cache finished messages) | `components/assistant-message.ts`, `markdown-transform.ts` |
| Thinking, tool calls, bash output, diffs | `lipgloss` styled blocks, collapsible | `components/bash-execution.ts`, `diff.ts` |
| Prompt editor | `bubbles/textarea`; queue input while the agent runs (steer vs. follow-up) | `components/custom-editor.ts` |
| Spinner and status footer (model, tokens, cost, cache hits) | `bubbles/spinner`, `lipgloss` | `components/footer.ts`, `status-indicator.ts` |
| Model, session and settings pickers, Slash commands | `bubbles/list` (or `huh` for forms); your own parser in the editor's `Update` | `components/model-selector.ts`, `session-selector.ts`, `settings-selector.ts`, `core/slash-commands.ts` |

**Go notes:**
- Bridge the agent to Bubble Tea with a `tea.Cmd` that reads one event from a channel, returns it as a `tea.Msg`, then re-issues itself. Never block inside `Update`.
- Glamour re-rendering a long message on every token is slow. Re-render on a ~50 ms tick, and only the message that is still streaming.
- Pin Charm library versions; Bubble Tea's major versions changed APIs.
- Show decision-layer activity in the UI (for example "routed to frontier: test failure ignored, p=0.82"). It makes the decision layer debuggable.

**Done when:** you use the TUI for a full day of real work instead of print mode.

**You learn:** the Elm architecture, streaming rendering, and how much of a harness's feel is UI.

### D0 · Decision layer foundation (1 week, after M4)

**Build:**
- `decide/classify`: a Go client for `/v1/systemone` (works with Jev, CLM, Quyet, Vela-compatible servers) and for llama-server classification (on-device, any GGUF model).
- `decide/policy`: `hooks.yaml` with per-hook backend tiers, thresholds and confidence floors.
- `decide/log`: one JSONL record per decision (hook, backend, version, question, probabilities, action, latency), stored as custom session entries so they replay with the session.
- Shadow mode: each hook decides and logs but doesn't act.

**Port from:** `pi/packages/ai/src/types.ts` classifier types, `api/system-one-shared.ts`, `api/llama-cpp-classify.ts`, `api/classifier-shared.ts`.

```go
// internal/decide/classify/classify.go
// Mirrors pi's ClassifierQuestion / ClassifierAnswer (ai/src/types.ts).
type Question struct {
    Type         string          `json:"type"` // "choice" | "score" | "bool"
    Instructions string          `json:"instructions"`
    // choice: map option -> description; score: ordered levels; bool: {"true": …, "false": …}
    Criteria     json.RawMessage `json:"criteria"`
}

type Answer struct {
    Type        string             `json:"type"`
    Choice      string             `json:"choice,omitempty"`      // choice
    Probabilities map[string]float64 `json:"probabilities,omitempty"` // choice
    Score       float64            `json:"score,omitempty"`       // score
    Probability float64            `json:"probability,omitempty"` // bool
    Confidence  float64            `json:"confidence,omitempty"`  // choice, score
}

type Classifier interface {
    Classify(ctx context.Context, state map[string]any, qs map[string]Question) (map[string]Answer, error)
}

// Tiered: on-device first, escalate when confidence < floor.
type Tiered struct{ Tiers []Classifier; Floors []float64 }
```

**Done when:** replaying M4 sessions in shadow mode produces a decision log you can plot.

### D1 · Intelligent model routing

**Start:** verify-then-escalate in `FinishTurn`. A mid-tier model works; Bool questions check the patch ("tests failing and ignored?", "files unrelated to the request?"); any flag above threshold switches the session to the frontier model. Escalation is sticky, to protect the prompt cache.

**Then:** a `PrepareRequest` router modelled on pi's `virtual-models.ts`. Route by `ModelRouteReason` (`user`, `continuation`, `retry`, `direct`) and a Score question for step difficulty, which also sets the thinking level.

**Record:** each route as a `model_change` entry, so sessions show why the model changed.

**Status (2026-11-25): built** (Sprint 17; CORE-105 to CORE-108, CORE-125): the `escalate` and `route` hooks, measured by
the routing eval (`core/internal/routeeval/REPORT.md`).

### D2 · Context and caching management

**Build:**
- A `TransformContext` hook that scores old tool outputs and file reads for relevance (one Bool per item, batched) and replaces low scorers with a one-line stub. Record it as a `context_edit` entry.
- A relevance-based compaction strategy: evict low scorers first, then summarize the rest.
- Cache breakpoints: place Bifrost `CacheControl` after the stable prefix (system prompt, tools, pinned context). Never evict above the last breakpoint mid-turn, or the cache is lost.
- Port `cache-warmer.ts` and `cache-stats.ts` so cache hits are visible and measurable.

**Status (2026-11-25): built** (Sprints 18 and 19; CORE-110 to CORE-115): relevance eviction (`evict`), the
decision-model compactor (`compact`), cache breakpoints and stats, and cache warming with a spend limit instead of pi's
economics (D-106). Eviction and decision compaction stay in shadow mode after the context eval (D-099).

### D3 · Tool, MCP and skill selection

**Build:**
- A tool registry with an `Exposure` field (`active`, `deferred`), as pi's tools have.
- Port pi's BM25 `tool_search` as the baseline shortlist.
- A `PrepareRequest` hook that asks a Choice or per-tool Bool to pick the active tools for this step, falling back to BM25 when confidence is low.
- The same mechanism for skills: decide which skill descriptions go in the system prompt.
- `BeforeToolCall`: a risk-tier Choice for bash commands and file edits, behind hard-coded deny rules. Never the only gate.
- `AfterToolCall`: an error-class Choice that drives retry policy in code.
- MCP comes in here: use the official Go MCP SDK to list and call tools, and register them as `deferred`.

**Status (2026-11-25): built** (Sprints 16, 19 and 20; CORE-100 to CORE-104, CORE-116 to CORE-121): `tool_search`
(D-101), the MCP client (D-102), and the `tools`, `skills` and `errors` hooks (D-103 to D-105), with the risk-tier
permission hook from Sprint 16. In the tool selection eval (`core/mcp/testdata/tooleval/REPORT.md`) the shortlist kept
every needed tool at about a quarter of the input tokens of declaring all of them; `tool_search` alone was not enough for
a small model.

### D4 · Agentic memory

Pi has no agent memory, so this part is new design rather than a port.

**Build:**
- Store: project memories as markdown files with a small JSON index (path, summary, scope, updated). Keep it human-readable and git-friendly.
- Write path: `FinishTurn` collects candidates (user corrections, stated preferences, discovered facts). At `SessionEnd`, a Choice over `add`, `update`, `delete`, `ignore` against similar existing memories. Only then does the LLM write the memory text.
- Read path: a Bool in `PrepareRequest` ("does the next step need prior-session knowledge?"), then Bool relevance per memory.
- Pinning: Bool "does this message state a standing constraint?" Constraints are pinned so compaction never drops them.

### S1 · Subagents (1–2 weeks, after M5)

Pi's coding agent leaves subagents out on purpose ("Pi ships with powerful defaults but skips features like sub-agents and plan mode", `packages/coding-agent/README.md`). The only built examples are in `packages/durable`, as an extension. We add them to the core because they serve three of the four decision ideas:

- **Context:** exploration (searching a codebase, reading logs) happens in the child's context, and only the answer comes back. This is the strongest context-management tool available.
- **Routing:** each child can run on a cheaper model chosen by the router.
- **Tools:** each child gets a narrow tool set (for example read-only).

**Status (2026-11-24): built, with changes from the first sketch (D-100, CORE-127).** The tool is pi's `subagent` example extension, not the `task` tool sketched here, so sessions and agent files move between pi and larp.

**Build:** a `subagent` tool that runs a child agent loop.

```go
// core/subagent: pi's arguments. One of three shapes per call.
//   {agent, task}              one child (the built-in read-only "scout" when no agent is named)
//   {tasks: [{agent, task}]}   up to 8, four at a time
//   {chain: [{agent, task}]}   in order; {previous} is the last report; stops at the first failure
// A child runs a fresh agent loop under the parent's permission layer and returns its final text plus a usage line.
```

An agent is a Markdown file (`name`, `description`, `tools`, `model`; the body is the prompt) in `$LARP_HOME/agents` or `.larp/agents`. Its `model` may be a tier (`tier:small`), which gives the cheaper-model-for-search case.

**Design rules:**
- The child is the same agent loop with a fresh context: its agent's prompt, the task, and nothing from the parent's transcript. (Kept.)
- The child's session is its own JSONL file, named `subagent: …` with `parentSession` set, and hidden from `/resume` and `--continue`. The parent records a `larp.subagent` entry per child. (Kept; the TUI cannot open a child yet.)
- Abort propagates through `context.Context`: cancelling the parent's tool call cancels the child. (Kept.)
- Several calls run in parallel, but only read-only agents run side by side (four at a time); anything that can write runs alone. (Changed: the plan said "same errgroup as other tools".)
- Depth limit of 1: a child never has the `subagent` tool. (Kept.)
- **Children may write.** (Changed: the plan said read-only at first, to be lifted with worktrees.) A child that has write tools runs alone, so there is one writer at a time on the parent's working tree, and no worktree yet. This answers the open question on subagent writes for now.
- **One approval system.** (Changed: the first branch had its own "supervisor" model answering ALLOW or DENY for a child's writes. It is gone.) A child runs under the parent's permission layer (`Layer.ForChild`): the same mode, rules, hard deny rules and classifier. Its questions reach the person through the parent's approver, titled `Subagent <name>: …`. It starts with the parent's "always allow" grants; its own stay its own.
- Return the child's final answer plus a usage line (tool calls, tokens, cost, time) as the tool result, and count the child's cost in the parent's totals. (Kept.)

**Decision hooks:**
- In the subagent tool: a Score for task difficulty picks the child's model and thinking level (D1). **Not built.** Today the agent file names the model or a tier, and the child's `route` hook applies (shadow by default).
- In `PrepareRequest`: a tool shortlist for the child (D3). Children get `PrepareRequest` and the other decision hooks; the shortlist itself is not built.
- Later, a Bool "should this step be delegated?" that nudges the parent to use `subagent` for exploration-heavy steps (D2). Not built.

**Done when:** the parent delegates a codebase search to a read-only child on a cheaper model, and its context grows only by the child's answer. (Met by `scout` and `tier:small`; the real-model run is still to do.)

**Still open:** `larp-rpc` does not offer the tool (it needs TUI-012); no TUI view of a running child (`/children` or its transcript); worktree isolation for writing children; the three decision hooks above; Windows is untested.

**You learn:** context isolation, and how cost and quality trade off across model tiers.

### L1 · OAuth subscription logins (low priority)

**Port from:** `pi/packages/ai/src/auth/` (`credential-store.ts`, `oauth/pkce.ts`, `callback-server.ts`, `device-code.ts`, `oauth/anthropic.ts`, `oauth/openai-codex.ts`).

**Build:** a credential store (file with 0600 permissions, or the OS keychain via `zalando/go-keyring`), PKCE with a local callback server, device-code flow, and token refresh. Add the two native stream adapters the Bifrost notes call for: Anthropic with a bearer token, and the Codex Responses endpoint. GitHub Copilot's token exchange is already in Bifrost.

**TUI:** a login picker and the auth URL screen (pi's `components/oauth-selector.ts`, `login-dialog.ts`, `auth-url.ts`).

**Check first:** each provider's current terms for using subscription logins in third-party tools.

### L2 · Telemetry (low priority)

**Build:** a small telemetry interface (spans, counters) with a no-op default, mirroring `pi/packages/telemetry/src/index.ts`. Back it with OpenTelemetry Go when enabled.

**Instrument:** provider requests (latency, tokens, cost, cache hits), tool calls, compaction, and every decision-layer call (hook, backend, confidence, action). The decision spans double as the D0 decision log's live view.

**Privacy:** off by default and opt-in, as in pi (`PI_TELEMETRY` and an install setting). Never export prompts, code or file paths by default.

### F1 · Multi-agent teams (future extension, after S1, D1 and D3)

S1 gives one parent and short-lived children. F1 grows that into a team: a large model plans, a decision model coordinates, and small worker agents do the work in parallel.

```
┌─────────────────────────────────────┐
│ Orchestrator (frontier model)        │ plans, decomposes, re-plans,
│ called rarely                        │ resolves conflicts, writes the final answer
└──────────────┬────────────────────┬─┘
               │ task graph
┌──────────────▼──────────────────────┐
│ Coordinator (decision model)         │ assigns, checks, routes, escalates
│ called on every event, ~10–100 ms    │ no text generation
└───┬──────────────┬──────────────┬───┘
    │              │              │
┌───▼────────┐ ┌───▼────────┐ ┌───▼────────┐
│ Team: read │ │ Team: edit │ │ Team: test │ small models, narrow tools,
│ explorers  │ │ (worktrees)│ │ runners    │ own contexts and sessions
└────────────┘ └────────────┘ └────────────┘
```

Why the decision model sits in the middle: most coordination calls are closed questions asked many times: which worker gets this task, is this result good enough, are two workers touching the same files, is this task stuck. Asking the frontier model each time would make it the bottleneck and the main cost. The decision model answers those; the orchestrator is called only to plan, to re-plan, and when the coordinator's confidence is low.

**Coordinator decisions:**

| Decision | Primitive | Action in code |
|---|---|---|
| Which team and model tier for this task? | Choice + Score (difficulty) | Assign worker, set model and thinking level |
| Is this worker's result acceptable? | Bool per check (tests pass, scope respected, answers the task) | Accept, retry with a stronger model, or send to the orchestrator |
| Do two tasks conflict? | Bool over the two tasks' file sets and descriptions | Serialize them or merge them |
| Is this worker stuck? | Bool + Choice (waiting, looping, blocked, exploring) | Nudge, reassign or kill |
| Does the plan need to change? | Bool over finished results vs. the plan | Call the orchestrator to re-plan |
| Is the goal done? | Bool over the task graph and results | Ask the orchestrator for the final answer |

**Building blocks** (most come from earlier milestones):
- Task graph: tasks with dependencies, owner, status and results, stored as session entries so a team run can be replayed and resumed. Pi's `packages/durable` docs ("Child Tasks", "Task Graph") are a design reference.
- Workers: S1 child loops, now long-lived and grouped into teams by role. Each team has a tool profile (read-only, edit, test) and a default model tier.
- Isolation: each editing worker gets a git worktree. An integration step merges worktrees, and a merge conflict becomes a task for the orchestrator.
- Messaging: workers don't message each other directly at first. All communication goes through the task graph, which keeps runs reproducible.
- Budgets: per-run limits on tokens, cost, wall time and number of workers, enforced in code. The coordinator can't exceed them.
- UI: a TUI pane with the task graph and each worker's live status; select a worker to open its transcript.

**Phases:**
1. F1a: task graph plus parallel S1 workers, with the frontier model doing all coordination. This is the baseline.
2. F1b: move coordination decisions to the decision model, one at a time, in shadow mode first. Compare against F1a.
3. F1c: teams with roles and tool profiles, worktree isolation, integration step.

**Done when:** on a set of multi-file tasks, the team finishes at lower cost or wall time than the single agent, at the same pass rate.

**Risks:**
- Multi-agent runs multiply token use, and coordination overhead can wipe out the savings. Keep the single-agent harness as the baseline for every comparison.
- Errors compound across workers. A wrong "acceptable" verdict lets a bad result flow into later tasks, so acceptance checks should lean toward escalating.
- Parallel edits conflict. Start teams with read-heavy work (exploration, test triage, review) before parallel editing.

## 6. TypeScript to Go translation notes

| Pi (TypeScript) | Go |
|---|---|
| `AsyncIterable` event stream | `<-chan Event`, closed by the producer; final event carries the full message |
| `AbortSignal` | `context.Context`; check `ctx.Done()` in loops and pass it to every subprocess |
| `Promise.all` over tool calls | `errgroup.Group`; collect into a slice indexed by call position |
| Discriminated unions (`type: "text" | …`) | One struct with a `Type` field and custom `UnmarshalJSON`, or an interface plus a type switch |
| TypeBox tool schemas | `json.RawMessage` schema per tool; validate args with `santhosh-tekuri/jsonschema` |
| Extension events | Compiled-in `hooks.Hooks` chains (section 3) |
| `lazyApi()` provider loading | Not needed; one Bifrost client |
| Generated `*.models.ts` catalog | Export pi's catalog to JSON once with a small Bun script, then `go:embed` it |

## 7. Testing

1. Fake provider first. Every loop, tool and session test runs against faux with scripted responses: no network, no cost.
2. Port pi's tests as golden cases: `pi/packages/agent/test/agent-loop.test.ts` and `agent.test.ts` first; then the tool and session tests in `pi/packages/coding-agent/test/` that cover what you ported.
3. Session compatibility: round-trip sessions between pi and the Go harness in CI.
4. Decision layer: replay recorded sessions through RPC mode in shadow mode; compare decisions to outcomes before enabling any hook.

## 8. Order and rough timeline

Part-time estimates; the point is the order.

| Step | Depends on | Estimate |
|---|---|---|
| M0 Bifrost spike | — | 1–2 days |
| M1 Types and loop | M0 | 1–2 weeks |
| M2 Tools | M1 | 1 week |
| M3 Sessions | M1 | 1 week |
| M4 Usable harness | M2, M3 | 1 week |
| M5 Prompt, skills, compaction | M4 | 1–2 weeks |
| D0 Decision foundation | M4 | 1 week |
| D1 Routing (verify-then-escalate) | D0 | 1 week |
| D2 Context and caching | D0, M5 | 1–2 weeks |
| M6 RPC mode | M4 | 3–5 days |
| M7 Charm TUI | M4 (better after M5) | 2–3 weeks |
| S1 Subagents | M5, M2 | 1–2 weeks |
| D3 Tools, MCP, skills | D0, M5 | 2 weeks |
| D4 Memory | D0, M3 | 2 weeks |
| L1 OAuth logins | M4, M7 for the login UI | 1–2 weeks, low priority |
| L2 Telemetry | M4, D0 | 3–5 days, low priority |
| F1 Multi-agent teams | S1, D1, D3 (and M7 for the team pane) | Future; several weeks per phase |

M6 can move earlier if you want an eval driver before D1. M7 can start as soon as M4 works if you'd rather stop using print mode early; the event channel is the only contract it needs.

## 9. Open questions

- Name for the harness and the Go module.
- Session compatibility: keep pi's JSONL byte-compatible permanently, or only until the port is stable?
- On-device runtime: llama-server as a sidecar process (simplest, and pi already speaks it), or ONNX in-process for encoder models such as Vela?
- Which decision models for the first bake-off. Shortlist in `decision-native-harness.md`.
- Bifrost: pinned version, binary size and build time (answered by M0).
- Subscription logins: check each provider's terms for third-party harness use before building L1.
- Subagent writes: when children may edit files, do they get git worktrees, or a lock on the parent's working tree? **Answered for now (D-100): a lock.** A child that can write runs alone, on the parent's tree. Worktrees stay open for parallel writers (F1).
- Bubble Tea version: v2 (`charm.land/bubbletea/v2`), pinned at M7.
