# Changelog

Changes to the L.A.R.P. core engine (`core/`). Contract changes (the `contract` package, events, RPC, session
format) are listed separately in [CONTRACTS_CHANGELOG.md](CONTRACTS_CHANGELOG.md).

## Unreleased

- **Fix: the transcript re-wraps when the window is resized.** Only assistant replies were re-rendered for a new
  width. User messages, tool lines, notes and errors kept the wrapping of the width they arrived at, so the text
  broke apart when a window opened beside the terminal.
  - The transcript is now a list of blocks that render themselves for the current width, cached per width.
  - Errors wrap like everything else.
  - The viewport soft-wraps whatever a block cannot, such as a long code line, instead of cutting it off.

- **Fix: scrolling left the TUI.** The mouse wheel scrolled the terminal's own scrollback, past the TUI.
  - The TUI now draws in the alternate screen and takes the mouse. The wheel scrolls the transcript, or the list
    in an open picker.
  - New output no longer pulls the view back down while you read further up; the status line says it is scrolled
    up, and sending something returns to the end.
  - Selecting text now takes shift+drag, as in other full-screen terminal apps.
  - Also fixed: when the completion menu opened or the editor grew, one frame was drawn taller than the window, and
    a long status line could wrap onto an extra row.

- **Prompt editor** (CORE-096):
  - Multi-line editing: shift+enter, or ctrl+j where the terminal cannot tell shift+enter apart. The editor grows
    to 8 rows.
  - ↑/↓ walk the session's prompts.
  - While the agent works, alt+enter queues a follow-up; the queue is shown above the editor.
  - Typing `/` opens a completion menu of the commands and skills; tab or enter accepts.
- **Sessions in the TUI** (CORE-097): `/resume [id]` (a filterable list of this directory's sessions), `/new`,
  `/fork` (branch before an earlier message, which comes back in the editor) and `/name <text>`. `app.Runtime`
  switches the agent, keeping the model, the approval gate and increasing `seq`.
- **Footer and `/thinking`** (CORE-098):
  - A line under the status bar shows context use against the window, session cost, cache reads, tokens and the
    thinking level.
  - `/thinking [level]` sets the level, and ctrl+t cycles it.
  - Retries and compaction show in the status pill.

- **TUI decoupled from the CLI** (D-074): `core/app` builds the agent (settings, credentials, session, tools,
  prompt, compaction, skills, model, approvals) for both print mode and the TUI. The TUI moved to
  `core/cmd/larp/internal/tui` and only renders events and forwards input through `app.Runtime`.
- **`/model` in the TUI:** a filterable picker over every provider's models. Providers with a key come first, and the
  current model is marked. Choosing a model whose provider has no key asks for one. `/model provider/id[:level]`
  switches directly, and a reference the catalog lacks (`ollama/<model>`) can be typed. The choice is saved as
  `defaultProvider`/`defaultModel`.
- **Providers and credentials** (D-072): `/login [provider]` stores an API key in `$LARP_HOME/auth.json` (pi's shape,
  0600), and `/logout <provider>` removes it. A stored key wins over the environment variable. `larp-rpc` reads the
  same file. `larp` without any key now opens the TUI with a hint instead of exiting.
- **Tool-call approvals** (D-073): before a tool call runs, the TUI shows what it will do (the command, the edit as
  `-`/`+` lines, the start of a written file) and why it is risky. The answers are **y** (allow), **a** (always allow
  this tool for the session) and **n** (deny; the model is told to wait). There are three modes: `ask` asks about
  every change, `risky` asks only about destructive or large changes, and `off` never asks. Change the mode with ⇧tab
  or `/approvals ask|risky|off` at any time, save it as the default with `/approvals save`, or start with
  `larp --approve <mode>` or `approvalMode` in `settings.json`. Read-only tools never ask, and print mode never asks.

- **Interactive TUI** (M7, first cut; D-071): `larp` without `-p` opens a Bubble Tea TUI in `core/cmd/larp` with
  streamed markdown replies (glamour), highlighted code blocks (`ctrl+y` copies the last one), tool calls with live
  output, steering while the agent runs, `esc` to abort, and a status bar with the model, turns and tokens.
  `larp -p` is unchanged. This supersedes D-069's "`-p` is required".
- **Fixes:** the TUI tests strip ANSI codes before asserting and ignore fasthttp's and regexp2's background goroutines
  in their leak checks; they had failed on `main` since the TUI merged.

## core/v1.0.0-rc.1 (2026-11-15; contract 2.0.0)

The release candidate on the pi-shaped contract. The section below it describes the engine as it was at the end of Sprint 7: that candidate was never tagged, so this one replaces it.
Contract version `2.0.0` (a breaking change from `1.0.0`; see [CONTRACTS_CHANGELOG.md](CONTRACTS_CHANGELOG.md) for the migration table).

### Pi parity (Sprints 8 to 10)

- **Messages and sessions:** pi's message JSON (`toolCall`, `toolResult`, `stop`/`toolUse`/`length`, `usage` with `totalTokens`), the system prompt and tools as system messages in the transcript, pi's model JSON, pi's coding-agent roles
  (compaction and branch summaries, bash executions, custom messages), pi's session format v3 with its projection rules (`compaction`, `context_edit`, model and thinking level on the path), and a loader that reads sessions written by pi.
- **RPC:** pi's command and response shape (`message`, `success`, bare event lines), `fork`/`clone`/`switch_session`, the model, thinking-level, queue, bash, retry and auto-compaction commands, session stats, entries and the tree.
- **Engine:** queue modes (pi's one-at-a-time default), user `bash` commands recorded as `bashExecution` messages, runtime thinking level, a per-message compaction plan (keep, summarize or drop, repaired by the engine and rebuilt exactly on resume), and the decision layer's hooks
  (`PrepareRequest`, `FinishTurn`, `BeforeCompact`, `SessionEnd`, deferred tools).
- **CI and quality:** the Windows exec and abort tests, a Go-version-dependent decode test and the docker job were fixed (CORE-057).

### Real models, CLI and skills (Sprints 11 to 13)

- **`larp` CLI** (CORE-084): `larp -p` with text and JSON output, model and thinking flags, `-c`/`-r` sessions, piped stdin.
- **Settings and model references** (CORE-085): `$LARP_HOME/settings.json` with pi's fields; `--model provider/id:level`, bare IDs and partial names, with "did you mean" on typos; `larp-rpc` now offers the real providers.
- **Providers through Bifrost** (CORE-080): `core/bifrostx` registers `anthropic`, `openai`, `google` and six more; streaming text, signed thinking, tool calls and usage, with error classification and reported retries that `set_auto_retry`/`abort_retry` control (CORE-081). Binaries blank-import it.
- **Model catalog** (CORE-082): pi's 1,643 chat models embedded in `core/catalog` (window, limits, reasoning, prices), used by `bifrostx` for model info and cost; refreshed with `scripts/export-pi-catalog.ts`.
- **Skills** (CORE-086): Agent Skills from `$LARP_HOME/skills` and `.agents/skills`, listed in the system prompt, invoked with `/skill:<name>`, and listed by RPC `get_commands`.
- **Tools (Sprint 11):** `edit` applies pi's fuzzy matches and keeps larp's hints for total misses (D-058); `grep` and `find` call ripgrep and fd as pi does, with pinned, checksum-verified downloads and the Go backend as fallback (D-059); `ls`, `read` and `bash` aligned with pi where it fits (D-064).
- **Module path** is `github.com/TangerineGlacier/larp/core`, matching the Git remote (D-067). Importers update their import paths.
- **Go 1.27.4** is the minimum (CORE-079 set 1.27.3 for Bifrost; 1.27.4 and two dependency bumps fix vulnerabilities govulncheck found reachable through it); the Bifrost spike's findings are in D-061 (CORE-078).
- **Review fixes (2026-11-13):** a tool hidden by a `PrepareRequest` hook stays hidden instead of being re-declared every turn; compaction after a context overflow keeps the request that overflowed; routed requests are recorded as `model_change` entries and a session resumes on its last request's model (D-065).
- **Local Ollama:** `--model ollama/<model>` runs through Bifrost's Ollama provider with no API key, at `OLLAMA_HOST` or `localhost:11434`. The catalog has no Ollama models, so they have no context window and automatic compaction is off for them. Models must make real tool calls (qwen3.5 does; qwen2.5-coder writes them as text).
- **Fixes after the merge (2026-11-15):** `larp -p "message"` no longer fails with "Unknown command" (fang's `completion` subcommand made cobra read the message as one).
- **Quality:** CI is green on Linux, macOS and Windows, including pi compatibility (CORE-057: `cross-spawn` stubbed in the pi-compat loader, Git Bash for the RPC bash tests on Windows, fd installed on Linux so `tool/builtin` passes its 90% gate, `internal/toolbin` gated at 80%). `make check`, `make cover` and `make vulncheck` (0 vulnerabilities reached) pass.

### Not in this candidate

- Anything that needs a real API key: the spike's real-API run (CORE-078), conformance tests on recorded real streams (CORE-081, CORE-083) and the end-to-end real task (CORE-087).
- The interactive TUI (M7, a teammate's workstream).
- The decision layer itself (PLAN D0 to D4); its hooks are in this candidate.

## core/v1.0.0-rc.1 (2026-10-23, never tagged)

The first release candidate. Contract version `1.0.0`.

### Engine

- **Agent loop:** streaming turns with parallel tool execution (shared, keyed and exclusive scheduling), abort at
  every stage with every tool call answered, steering and follow-up queues, max-turn limits, and usage accounting.
- **Built-in tools:** `read`, `write`, `edit` (exact replacement with byte-preserving output and "did you mean" hints),
  `bash` (streamed output, process-tree kill, bounded memory), `grep` and `find` (ripgrep with an equivalent Go
  fallback, `.gitignore`-aware), and `ls`. Stale-write protection through a SHA-256 file tracker; writes outside the
  working directory are refused by default.
- **Sessions:** append-only JSONL with resume, branching, forking and listing, plus an in-memory store.
- **Context:** token estimation; automatic, overflow-triggered and manual compaction with a deterministic digest or
  an LLM summary (with digest fallback), keeping full history on disk; a system prompt built from base instructions,
  tool notes, `AGENTS.md` files and the environment, rebuilt only when an input changes.
- **Extensions:** compiled-in extensions can add or replace tools, block or rewrite tool calls, override results,
  transform provider requests and contribute to the system prompt, with fail-safe isolation. Examples: `bashguard`
  and `cachebreak`.
- **Integration:** a typed event stream (20 event types) with ordering guarantees, a Bubble Tea adapter
  (`teabridge`), a headless `RunTask` for benchmarks, and a JSON-lines RPC server (`larp-rpc`) with a
  language-neutral conformance suite.
- **Testing kit:** `larptest.MockProvider` (scripted streams, pauses, request recording), event-order and
  conversation-consistency checkers, fixture streams, leak detection and `PeakHeap`.

### Quality

- Tests run with `-race` on Linux and macOS (Windows in CI); coverage is 91.5% overall with per-package gates, and every
  un-gated package has a written reason. Architecture rules (layering, no `any` in exported APIs, skips need a
  reason) are tests.
- Performance budgets are measured and enforced (docs/perf.md).
- `govulncheck` is clean; the minimum Go version is 1.26.10.

### Known limitations

- Windows tests run only in CI. The first runs (2026-10-23, 2026-10-26) found failures in the Windows exec tests, a
  Go-version-dependent decode test and the optional docker job; the fixes are in CORE-057 and await a green CI run.
- The token estimate (four bytes per token) undercounts by 5–22% against OpenAI's tiktoken tokenizers, within
  the ±25% target; it has not been checked against Claude's tokenizer (D-052).
- The module path `github.com/sreevatsansridhar/larp/core` is a placeholder until confirmed (D-002).
