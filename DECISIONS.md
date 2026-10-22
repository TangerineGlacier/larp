# Decisions

Non-obvious decisions for `@larp/core`, including every deviation from Pi (studied at `earendil-works/pi@bd3c9b8`).
Newest last. Format: context → decision → consequence. **[contract]** marks decisions that shape a teammate-facing
interface. Changing one of those goes through the contract-change policy in `docs/SPRINT_PLAN.md` §4.

## Phase 0

### D-001 `docs/plan.md` is a separate, earlier idea
`docs/plan.md` describes a Go port of Pi with a decision layer. The core engine here is TypeScript, per the project
spec. `plan.md` is left untouched and does not bind this plan.

### D-002 Package name `@larp/core`, three subpath exports **[contract]**
`.`, `./contracts` (types only, zero runtime deps), and `./testing` (`MockProvider`, fixtures). Teammates who only need
types never pull in the runtime deps.

### D-003 Flat events instead of Pi's `message_update` wrapper **[contract]**
Pi emits `message_update` carrying the provider event plus the full partial message. Doing that on every token over a
socket is O(n²) bytes. We emit flat `text_delta`/`tool_call_args_delta`/… events with `messageId` + `index`. The final
message comes once, in `message_end`.

### D-004 Every event carries `seq`, `ts`, `runId` **[contract]**
Web UI clients need ordering and de-duplication across reconnects. Tests inject the clock, so golden sequences are
deterministic.

### D-005 System prompt as `SystemPromptPart[]`, not transcript messages **[contract]**
Pi carries system prompt and tool changes as system messages in the transcript. We keep the system prompt beside the
messages, as ordered parts with ids and optional `cacheHint`. This gives the caching teammate stable prefix units and
keeps provider adapters simple. Consequence: mid-conversation tool changes are not announced to the model in the
transcript. If that is ever needed, it becomes an additive contract change.

### D-006 Core assembles the assistant message from deltas **[contract]**
Pi providers build the partial message. Ours only emit deltas plus a terminal event, and core does the assembly. The
model-selector teammate writes less code, and every provider gets the same defensive handling (throws, missing
terminal event, bad indices).

### D-007 Providers own retries; core only reports them **[contract]**
Per spec. `ProviderEvent.retry` → `AgentEvent.provider_retry`. Core never re-sends a request, except once after
compaction for `context_overflow` (that is a context change, not a transport retry).

### D-008 One `ExecEnv` instead of per-tool `*Operations`
Pi gives each tool its own operations interface. One interface is a single seam for Docker/VM backends, and the
layering lint rule can enforce it.

### D-009 Edit misses fail with a hint and never apply a fuzzy match
Pi falls back to a normalized (fuzzy) match and applies it. We report *why* the exact match failed (whitespace,
unicode, nearest window) and let the model retry. A wrong fuzzy apply is a silent corruption. An extra turn is cheap.

### D-010 Edit params: `edits[]` with optional per-edit `replaceAll`
Like Pi, every edit matches against the original file, and overlapping edits are rejected. The spec's `replaceAll` is
per edit. A single-edit call is just `edits: [{…}]`, with no separate top-level `oldText` form, so the model sees one
schema.

### D-011 Stale-write protection by mtime+size, confirmed by hash
mtime alone false-positives on `touch` and some editors' save-without-change. We compare a sha256 hash only when
mtime/size moved. Overwriting an existing file the agent never read is refused by default
(`requireReadBeforeOverwrite`). `edit` on a never-read file is allowed: the exact-match requirement already protects
it.

### D-012 Writes outside `cwd` refused by default; reads allowed
The spec lists "a path outside cwd" as a test case but sets no policy. This is the simplest safe default.
`allowWritesOutsideCwd` opts out. Paths are checked after realpath, so symlinks can't escape.

### D-013 Concurrency model: `shared` / `keyed` / `exclusive`
Pi has per-tool `parallel`/`sequential`. Keyed locks let edits to *different* files run in parallel while serializing
same-file edits. Tools without a declared mode default to `exclusive` (safe for unknown extension tools). `bash` is
exclusive because its side effects are unknowable.

### D-014 `tool_execution_end` in completion order; tool-result messages in source order **[contract]**
Same as Pi. UIs see results as soon as they finish, and the transcript stays deterministic.

### D-015 Non-zero bash exit code → `isError: true`
The model should notice failing commands. Output and exit code are both included. `details.exitCode` is there for UIs.

### D-016 Bash shell selection
POSIX: `$SHELL` if it is bash/zsh/sh, else `/bin/sh`. Windows: Git Bash if found, else `cmd.exe`. Final choice is
confirmed by the Sprint 3 Windows spike.

### D-017 Session format is L.A.R.P.-native (version 1), not Pi-compatible **[contract]**
Our message shape differs (D-005), so byte compatibility with Pi's v3 format is not possible without a translation
layer. We keep Pi's ideas: append-only, `id`/`parentId` tree, compaction entries, tolerant reader. Readers preserve
unknown entry types for forward compatibility.

### D-018 Branch within a file and fork into a new file
"Branching/forking from any earlier message" is met two ways. `branchFrom` moves the leaf inside the same file and
records a `branch` entry, so resume lands correctly. `fork` copies the path into a new file linked via
`parentSessionId`.

### D-019 Default compactor is deterministic (`DigestCompactor`)
"Ship a simple default": a digest of requests, files, commands and the last answer needs no model call, is testable,
and can't fail on provider errors. The LLM `SummaryCompactor` is should-have and falls back to the digest.

### D-020 `prompt()` while running throws `AgentBusyError`
Explicit is better than silently queueing. Callers use `steer()` or `followUp()`.

### D-021 RPC bin loads providers from a module path
`larp-rpc --provider-module <path>` imports `createProvider()` from the model-selector teammate's package, so core
never depends on it. `--mock <script.json>` drives UI development.

### D-022 Validation with ajv; schemas are plain JSON Schema **[contract]**
Pi uses TypeBox. Plain JSON Schema crosses process boundaries (RPC, MCP later), has no authoring-library lock-in, and
is what providers send anyway. No type coercion and no silent defaults: the model must send what the schema says.

### D-023 Examples run with Node's built-in type stripping
Node ≥ 22.18 strips types by default. `erasableSyntaxOnly` keeps source compatible with it, so no `tsx` dev dep is
needed.

## Dependencies

| Package | Kind | Justification |
|---|---|---|
| `ajv` | runtime | JSON Schema validation with precise error paths (D-022). Writing our own validator is a bug farm. |
| `diff` | runtime | Unified diffs for edit/write `details`. Zero deps. |
| `ignore` | runtime | Correct `.gitignore` semantics (nesting, negation) for the JS grep/find fallback. Zero deps. |
| `picomatch` | runtime | Glob matching for the find fallback. Zero deps. `path.matchesGlob` is still experimental in Node 22. |
| `typescript`, `@types/node` | dev | Stack |
| `vitest`, `@vitest/coverage-v8` | dev | Stack |
| `@biomejs/biome` | dev | Stack |

Deliberately **not** added: `tree-kill` (own code, ~40 lines, needs Windows testing anyway), `nanoid`/`uuid`
(`crypto.randomUUID`), `tsx` (D-023), any tokenizer (chars/4 estimate + real usage).
