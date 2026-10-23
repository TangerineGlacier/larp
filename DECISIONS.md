# Decisions

Non-obvious decisions for the L.A.R.P. core engine (`core/`), including every deviation from Pi
(`earendil-works/pi@bd3c9b8`). Newest last. **[contract]** marks decisions that shape a teammate-facing interface.
Changing one goes through the contract-change policy in `docs/SPRINT_PLAN.md` §4.

## Phase 0

### D-001 Go + Charm, not TypeScript
The original task spec named TypeScript/npm/Vitest/Biome. The project direction is **Go with the Charm ecosystem**
(charm.sh), as in the earlier `docs/plan.md`. A first TypeScript scaffold was discarded. Spec items are translated to
Go equivalents:

| Spec (TS) | Go |
|---|---|
| `AbortSignal` | `context.Context` with cancel cause |
| async iterator | `iter.Seq` (range-over-func) + channels |
| npm workspaces / `packages/core` | `go.work` + `core/` module |
| Vitest | `go test -race`, native fuzzing, golden files |
| Biome | golangci-lint v2 + gofumpt |
| "no `any`" | no `any`/`interface{}` as a value type in exported APIs (AST test) |
| TSDoc | Go doc comments (revive `exported`) |
| semver on the package | Go submodule tags `core/vX.Y.Z` |

`docs/plan.md` stays as background reading. It does not bind this plan. Its Bifrost and decision-layer ideas belong to
other workstreams.

### D-002 Module path `github.com/sreevatsansridhar/larp/core` (placeholder) **[contract]**
There is no remote yet. This path is a placeholder and **must be confirmed before the first tag (`core/v1.0.0-rc.1`)**, because
teammates import it. Changing it after the tag is a breaking change.

### D-003 Flat events instead of Pi's `message_update` wrapper **[contract]**
Pi resends the full partial message on every token. We emit flat deltas with `MessageID` + `Index`. The final message
comes once, in `MessageEnd`.

### D-004 Every event carries `Seq`, `TS`, `RunID` **[contract]**
The web UI needs ordering and de-duplication across reconnects. The clock is injectable for golden tests.

### D-005 System prompt as `[]SystemPart`, not transcript messages **[contract]**
Stable, cacheable prefix units with `CacheHint`, and simpler provider adapters. Mid-conversation tool changes are not
announced to the model in the transcript (that would be an additive change later).

### D-006 Core assembles the assistant message; providers stream a channel **[contract]**
`Stream(ctx, req) <-chan ProviderEvent`. A channel, not `iter.Seq`, so the assembler can `select` on `ctx.Done()`
even when a provider is blocked in I/O. Core drains the abandoned channel in the background so the producer can't leak.

### D-007 Providers own retries; core only reports them **[contract]**
`RetryEvent` → `ProviderRetry`. The one exception: compaction followed by a single retry on `context_overflow`.

### D-008 One `ExecEnv` instead of per-tool `*Operations`
A single seam for Docker/VM backends, enforced by depguard (`tool/...` cannot import `os`/`os/exec`).

### D-009 Edit misses fail with a hint; fuzzy matches are never applied
A wrong fuzzy apply is silent corruption. An extra turn costs little.

### D-010 Edit params: `edits[]` with per-edit `replaceAll`
Every edit matches against the original file, and overlapping edits are rejected. There is a single schema for the
model.

### D-011 Stale-write protection: mtime + size, confirmed by SHA-256
A touch alone is not stale. Overwriting an existing file that was never read is refused by default. `edit` on a
never-read file is allowed, because the exact-match requirement already protects it.

### D-012 Writes outside CWD refused by default; reads allowed
Checked after realpath, so symlinks can't escape. Opt out with `AllowWritesOutsideCWD`.

### D-013 Concurrency: `shared` / `keyed` / `exclusive`
Edits to different files can run in parallel. Undeclared tools default to `exclusive`.

### D-014 `ToolExecutionEnd` in completion order; tool-result messages in source order **[contract]**
Same as Pi.

### D-015 Non-zero bash exit → `IsError: true`
The model should notice failing commands. `Details.exitCode` is there for UIs.

### D-016 Windows process trees via Job Objects; shell selection
Pi uses `taskkill /T /F`. We assign the child to a Job Object with `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`, which the
kernel enforces and which has no PID-reuse race. On Unix, `Setpgid` plus signals to the group. Shell: Unix `$SHELL` if
it is bash/zsh/sh, else `/bin/sh`. Windows: Git Bash if found, else `cmd.exe`. The Sprint 3 spike confirms this.

### D-017 Session format is L.A.R.P.-native v1 **[contract]**
The message shape differs from Pi (D-005), so the format can't be byte-compatible. We keep Pi's ideas: append-only,
ID/ParentID tree, compaction entries, tolerant reader, and unknown entries preserved.

### D-018 Branch within a file; fork into a new file
`BranchFrom` records a `BranchEntry` so resume lands on the right leaf. `Fork` copies the path into a new file.

### D-019 Extensions are compiled-in Go values **[contract]**
Pi loads TS extensions at runtime. Go's `plugin` package is fragile (exact toolchain match, no Windows). Extensions are
passed to `agent.New`. Out-of-process extensions can come later over RPC.

### D-020 Providers for binaries via a registry, like `database/sql` drivers **[contract]**
Go can't import a provider module named on the command line. `contract.RegisterProvider` in the teammate's `init()`,
plus a blank import in the integrator's `main`. `larp-rpc` itself ships with `--mock` only.

### D-021 Default compactor is deterministic (`compaction.Digest`)
Testable, no model call, can't fail on provider errors. The LLM summary is should-have and falls back to the digest.

### D-022 Plain JSON Schema (`json.RawMessage`) validated with jsonschema/v6 **[contract]**
Schemas cross process and language boundaries (RPC, web UI, MCP later). There is no coercion and no silent defaults.
`tool.Typed[P]` decodes into a struct after validation.

### D-023 `Prompt` while running returns `ErrBusy`
Callers use `Steer` or `FollowUp`.

### D-024 Charm at the edges only
Engine packages (`agent`, `tool`, `session`, …) import no `charm.land` module. They take `*slog.Logger`, and
`charm.land/log` is plugged in as the handler by binaries. Bubble Tea lives only in `teabridge`. Lip Gloss and Fang live
only in `examples/` and `cmd/`. A headless benchmark build pulls in no UI code. depguard enforces this.

### D-025 Go 1.26 minimum
`charm.land/bubbletea/v2` requires Go 1.26. `go.mod` says `go 1.26.10` (raised from 1.26.0 at the release candidate:
govulncheck found standard-library vulnerabilities in `net/url` and `os` that 1.26.0 has and our code reaches), with
`GOTOOLCHAIN=auto` for older local Go. CI tests that minimum and stable, and runs govulncheck.

## Sprint 0

### D-026 Layer table corrected: agent sits above session/prompt/compaction/extension (CORE-002)
The Phase 0 diagram put `session`, `prompt`, `compaction` and `extension` above `agent`. But `agent` calls all of
them: it estimates and compacts, builds the prompt, and runs hooks. They depend only on `contract`. The enforced
table in `internal/archtest` (ARCHITECTURE §2) is the source of truth.

### D-027 golangci-lint pinned in a separate `tools` module, outside `go.work` (CORE-002)
The system golangci-lint was built with Go 1.25 and can't lint Go 1.26 code. Pinning it with `go get -tool` in
`core/go.mod` would add the linter's ~200 dependencies to core's module graph. Adding `tools` to `go.work` would let
workspace MVS raise core's dependency versions (e.g. `x/text`) during development and tests. So `tools/go.mod` is
built with `GOWORK=off` into `bin/`.

### D-028 govet `shadow` disabled (CORE-002)
It flags the idiomatic `if err := f(); err != nil` pattern everywhere. Real shadowing bugs are covered by
`ineffassign`, `staticcheck` and review.

### D-029 Makefile puts the selected toolchain first on PATH (CORE-002)
With `GOTOOLCHAIN=auto` and an older system Go, `go test -cover` on test-less packages spawns the system `go` and
fails with a toolchain version mismatch. The Makefile exports `$(go env GOROOT)/bin` first. CI installs the exact
version, so it is unaffected.

### D-030 Architecture rules are tested in Go, not only linted (CORE-002)
depguard can't check transitive dependencies or layer ranks, and its failures can't be asserted in `go test`.
`internal/archtest` checks the layers, `contract` importing only the stdlib, tools not touching the OS, no Charm in
engine packages (transitively), and no `any` in exported APIs. Each rule has fixture tests proving it fires.

### D-031 Provider stream events are named `Stream*` (CORE-005)
ARCHITECTURE drafts called them `*StartEvent` … `*ErrorEvent`, which clashes with the agent's `ErrorEvent`. They are
`StreamStart`, `StreamTextDelta`, …, `StreamDone`, `StreamError`. They encode as JSON only through
`MarshalProviderEvent`/`UnmarshalProviderEvent` (used by MockProvider scripts and the recorder).

### D-032 The provider registry lives in `contract` (CORE-005)
It is the one piece of runtime state in `contract`: a mutex-guarded map, standard library only. Keeping it next to
`Provider` means provider packages import a single package, and the module needs no extra teammate-facing package.

### D-033 ExecEnv gains OpenFile and a streaming CreateTemp; ToolContext carries the model (CORE-007)
`read` must page through very large files without loading them whole, and `bash` must spill huge output to disk
while it streams. So `ExecEnv` has `OpenFile` (an `io.ReadCloser`), and `CreateTemp` returns a writable `TempFile`
instead of taking all the bytes up front. `ToolContext.Model` lets `read` refuse images for text-only models.

### D-034 FileTracker records a SHA-256 digest, not content (CORE-007)
The digest is recorded on every read and write. `Check` re-stats the file and re-hashes (streaming) only when size or
mtime changed. A single `Record` covers both reads and writes, because the semantics are identical.

### D-035 RPC commands are one flat struct (CORE-007)
`RPCCommand` has optional fields per command instead of a sealed union. Commands are only decoded (by the server),
and clients in any language build them by hand. A flat shape is the easiest to document and to produce. Server
output lines remain typed (`RPCReady`/`RPCResponse`/`RPCEventLine`).

### D-036 Tool result helper is `tool.Fail(msg)`, not a printf-style `Errorf` (CORE-012)
A printf-style helper would put `...any` into an exported API, which archtest forbids. Callers use `fmt.Sprintf`.
Validation errors list every problem as `params.<path>: <reason>` (jsonschema/v6 messages), each capped at 200
runes, and end with an instruction to fix the arguments and call again.

### D-037 Assembler semantics for partial and failed responses (CORE-013)
- **Error stop** (`StreamError` or a protocol violation): every tool call is dropped from the message, so nothing
  executes and nothing needs a result. Text and finished thinking are kept for display.
- **Abort:** finished tool calls are kept and later get synthetic "aborted" results. Unfinished tool calls and
  unfinished thinking blocks are dropped (thinking without a signature can't be replayed). Partial text is kept.
- **`max_tokens`:** an unfinished tool call is kept with `ArgsError` saying the output was truncated, so the model
  learns its call was cut off instead of it vanishing.
- **Protocol:** every block must be closed with `StreamBlockEnd` before `StreamDone` (except on `max_tokens`).
  Events after the terminal event are violations. If the channel isn't closed within 2 s of the terminal event, the
  result stands, the rest is drained in the background, and a non-fatal notice is raised.
- `StreamError` without a code is classified as `unknown`.

### D-038 Built-in tool options are `AllowWritesOutsideCWD` and `AllowBlindOverwrite` (CORE-021)
The ticket named the second `RequireReadBeforeOverwrite` (default true). A Go bool field whose zero value is the
unsafe choice would be a trap, so the option is phrased the other way round: its zero value (false) is the safe
default.

### D-039 Exec kill semantics (CORE-024)
- **Unix:** the child leads a new process group. Cancel or timeout sends SIGTERM to the group. If the shell hasn't
  exited after 2 s, it gets SIGKILL. Then `Exec` polls `kill(-pgid, 0)` until no group member is alive, and kills
  again if needed. So no process of a cancelled tree survives `Exec`, even ones that trap SIGTERM.
- **Windows:** the child is assigned to a Job Object, and cancel calls `TerminateJobObject`. Kill-on-close isn't
  used, so normal-exit behaviour matches Unix.
- **Background processes:** if a command exits normally while a background grandchild still runs (`npm run dev &`),
  the grandchild is left running. `cmd.WaitDelay` (500 ms) stops its open stdout from blocking `Exec`.
- **Known gap (Windows):** the process is assigned to the job right after it starts, so a grandchild spawned in
  the first microseconds could escape. Shells take milliseconds to start. Closing the gap needs `CREATE_SUSPENDED` +
  resume, which `os/exec` doesn't expose. Revisit in CORE-048.
- **Verification:** macOS natively. Linux via `make test-linux` (Docker), which caught a dash `printf`
  portability bug in a test. The Windows code is cross-compiled and vetted here; its tests run only in CI.

### D-040 bash keeps stdout and stderr as separate streams (CORE-025)
They are separate pipes, so the order of stdout lines relative to stderr lines in the model-facing text is
best-effort. Merging them into one pipe (`2>&1`) would preserve the order, but UIs could no longer tell the streams
apart (`ToolUpdate.Stream`). Commands get `PAGER=cat`, `GIT_PAGER=cat` and `GIT_TERMINAL_PROMPT=0`, so they never
block on a pager or a credential prompt. A killed process reports `exitCode: null`.

### D-041 Edit engine writes from the original bytes (CORE-029)
Matching happens in an LF-normalized view of the file, but the output is assembled from the original bytes. An
exact offset map lets everything outside the matches be copied verbatim, and only replacement text is encoded with
the dominant line ending. The result: mixed-ending files, lone `\r`, BOMs and unrelated bytes are never touched.
Other rules:
- **Trailing newline:** if an edit reaches the end of the file, the file's original trailing-newline state is
  restored.
- **BOM in `oldText`:** a leading U+FEFF is treated as a quoted BOM only when the file has a BOM and the exact text
  wasn't found. U+FEFF elsewhere is ordinary content.
- **Fuzzing:** the fuzzer found two engine bugs (BOM stripping) and one test-oracle bug (overlapping occurrences).
  All three are kept as regression inputs in `testdata/fuzz/`.

### D-042 Not-found hints show the actual text, never apply it (CORE-030)
The hints are, in order:
1. a whitespace-insensitive match, naming the indentation, trailing-space or inner-spacing difference
2. a typographic-character match (NFKC, curly quotes, dashes, NBSP), naming the differing character
3. the nearest window by bigram Dice similarity (≥ 0.6), with ±3 lines of context

Every hint shows the exact current text, numbered like `read`, so the model can copy it. Files over 1 MB get only
the whitespace hint. Measured cost: about 30 ms for a 10k-line file.

### D-043 grep: ripgrep defaults, one semantics for both backends (CORE-032)
Both backends behave alike:
- **Ignore files:** `.gitignore`, `.ignore` (which wins) and `.git/info/exclude` are honoured, also outside git
  repositories (`--no-require-git`). Ignore files in parent directories up to the repository root apply.
- **Skipped:** hidden entries, symlinks, and binary files (a NUL in the first 64 KB).
- **Order:** sorted by path.

ripgrep's `--glob` overrides ignore files, so it isn't passed. The glob filters results instead, so ignored files
stay ignored whatever glob the model uses. A glob without `/` matches file names at any depth, one with `/` matches
paths relative to the search root, and globs don't apply when the path is a single file. The shared tests run
against both backends on macOS and on Linux (with and without ripgrep).

### D-044 Session storage details (CORE-036/037)
- **One file per session:** `$LARP_HOME/sessions/<cwd-slug>/<UTC time>_<id>.jsonl`, mode 0600 (sessions can hold
  secrets).
- **Appends:** each entry is one line written in a single write, opening and appending per entry, so no file handle
  is held.
- **Reading:** a torn last line is skipped with a warning and the file is repaired, so the next append starts on a
  fresh line. Corrupt middle lines are skipped with a warning. Files from a newer format version are refused, not
  misread.
- **Branch and fork:** `BranchFrom` appends a `branch` entry whose parent is the branch point. `Fork` copies the path
  into a new file and keeps the entry IDs. Both refuse points that would leave tool calls without results.
- **Listing:** one cheap pass per file. Only user-message and metadata lines are decoded, and `UpdatedAt` comes from
  the file's modification time.
- **Speed:** messages and blocks are decoded in one pass into wide structs. Malformed input falls back to the typed
  decoders, so error messages stay precise. A differential fuzz test keeps the two decoders in agreement. Opening a
  ~50 MB session dropped from 3.1 s to under 2 s.

### D-045 Compaction in the agent loop (CORE-041/042)

- **Where it runs:** the threshold check runs once per turn, after the turn's user input is appended and before
  the request is built. If a threshold compaction changes nothing, it is retried only after the context has grown by
  a quarter of the kept tail, so a context that cannot shrink yet does not add a compaction pair to every turn.
- **Default reserve:** `max(MaxOutputTokens, 16k)`, capped at half the context window. Without the cap, any model
  with a window of 16k or less had a limit of 0 and tried to compact on every turn (found by the Sprint 6 demo).
- **The default compactor is deterministic.** `compaction.Digest` lists requests, files, commands (with exit codes),
  searches and the last reply, and makes no model call, so it cannot fail because of the provider. A second
  compaction carries the first summary forward. The LLM summary compactor (CORE-043) falls back to it.
- **Overflow:** a `context_overflow` provider error is answered by compacting and retrying as a **new turn**, once.
  A second overflow before a successful response is fatal. The failed assistant message stays in the history.
- **Failed messages are not resent.** Assistant messages with `stopReason: "error"` (which never carry tool calls)
  and aborted ones with no content stay in the history and the session, but are left out of provider requests.
  Resending them gave providers empty or broken assistant turns.
- **The cut never separates a tool call from its result:** the kept part never starts with a tool result. Compactor
  results are clamped the same way, and an index outside 1..len−1 is rejected.
- **The summary is not a message event.** It replaces older messages in the in-context view rather than entering the
  conversation, so it has no `message_start`/`message_end`. `compaction_end.summaryMessageId` points at it.
- **Estimates after compaction:** usage reported before the latest summary describes the uncompacted context, so the
  estimate ignores it and counts characters instead.
- **Manual compaction is its own run** (`Agent.Compact`, RPC `compact`): agent_start, the compaction pair, agent_end,
  zero turns. Using a run keeps "one thing at a time" and the RPC rule that a response precedes its events. The RPC
  response is `{"runId"}` rather than the token counts the draft listed; the counts arrive in `compaction_end`.
- **Session:** a `compaction` entry names the session entry of the first kept message. If that message is not in the
  session (messages seeded without one), compaction is skipped with an error rather than writing an entry that would
  rebuild a different context.

### D-046 seq keeps increasing across agents on one RPC connection (CORE-042)

The RPC server replaces its agent on `new_session`, `resume_session`, `branch` and `fork`. Each agent has its own
event bus, so `seq` restarted at 1, breaking the "seq strictly increases" guarantee for RPC clients (found when the
conformance scenario first produced events after `new_session`). New agents now start numbering after the previous
agent's last seq (`agent.Options.SeqStart`, `event.WithSeqStart`). The previous agent is idle at that point, so its
last seq is final.

### D-047 Summary compactor sends a transcript, not the conversation (CORE-043)

`compaction.Summary` sends the compacted messages to the model as one plain-text transcript in a single user
message, with no tools. Replaying them as real messages would have to keep tool calls paired, re-send images and
thinking signatures, and fit provider rules about message order; a transcript avoids all of that. Long tool results
are shortened, thinking is left out, and when the transcript does not fit the model's window the oldest part is
dropped (an earlier summary is always kept). The output is capped (`MaxSummaryTokens`, default 2000). It falls back
to the digest, with a `compaction_fallback` warning, when the call fails, times out (default 2 minutes), is cut off
at the output limit, or returns an empty or over-long summary. Cancelling the run is an abort, not a fallback. The
default stays `Digest`: it costs nothing and cannot fail; `larp-rpc --compactor summary` opts in.

### D-048 System prompt assembly details (CORE-044)

- **Where files are read:** repository `AGENTS.md` files go through the `ExecEnv` (so a container env sees the
  container's checkout); the global `$LARP_HOME/AGENTS.md` is read from the local disk, where `$LARP_HOME` lives.
- **Headless runs skip the global file.** A benchmark result must not depend on the machine it ran on. Repository
  files are still included because they belong to the task. `larp-rpc` includes the global file (`--home` or
  `$LARP_HOME`); `rpc.Options.GlobalDir` empty means none, which keeps tests independent of the developer's home.
- **Change detection** uses each file's size and modification time rather than its contents, so an unchanged prompt
  costs a few `stat` calls per turn. The date is part of the env part (and the key), so the prompt changes once a day;
  it never contains the time, which would defeat prompt caching.
- **Tool guidance** is a short note per built-in tool (the full descriptions already travel with the tool
  definitions); other tools get the first line of their description.
- **Part IDs** of extension contributions always start with `ext:`; parts without the prefix get `ext:<name>:`. A
  contributor that fails or panics is skipped with a warning.

### D-049 Hook runner details (CORE-045)

- **Where hooks run:** `BeforeToolCall` during preparation, one call at a time in call order, after schema
  validation and before scheduling, so concurrency is decided on the final arguments. `AfterToolCall` right after the
  tool returns, inside the call's goroutine, so hooks of parallel calls can overlap. `TransformContext` hooks before
  `Options.TransformContext`. Prompt contributions are appended after the `System`/`SystemBuilder` parts on every
  request (they are expected to be cheap and deterministic, so the prompt stays cache-stable).
- **Invalid `ModifyArgs` block the call** rather than falling back to the original arguments: the extension asked
  for different behaviour, and running the original call silently would be worse.
- **Aborts are not hook failures.** A hook that fails because the run was aborted is not reported; the run's
  abort handling answers the call.
- **Extensions are per agent.** `Setup` runs for every agent, and the RPC server creates one per session switch, so
  an extension must not assume a single Setup per process.
- **Registrations after `Setup` returns are ignored**, so an extension cannot add hooks while a run is reading them.

### D-050 Cross-platform path and process details (CORE-048)

- **The outside-CWD check uses resolved paths only** (as D-012 says). It used to also require the unresolved path to
  be inside the CWD, which refused writes when the same directory was spelled two ways: `/var` and `/private/var` on
  macOS, or a CWD reached through a symlink.
- **Windows extended-length paths** (`\\?\C:\x`, `\\?\UNC\server\share\x`) are turned into their plain form when the
  env receives them, so they compare correctly against the CWD. Go adds the prefix itself for long paths, so nothing
  is lost. Volume GUID paths have no plain form and are left alone.
- **Case:** on Windows and macOS, `relInside` and the file tracker compare case-insensitively (the default
  filesystems are), which errs toward refusing a write on a case-sensitive volume, never toward allowing one.
- **Zombies count as gone.** In a container without an init process, killed orphans are never reaped and stay
  zombies. The process-group wait now ignores zombie members (via `/proc` on Linux), so an aborted command no longer
  waits out the full grace period plus a second there. Test liveness checks treat zombies the same way.
- **Skips:** see "Skipping tests" in the README. Missing-tool skips fail in CI (`LARP_CI`), and every skip states its
  reason (enforced by `internal/archtest`).

### D-051 Docker ExecEnv: docker exec plus tagged process trees (CORE-053)

`execenv/docker` implements `contract.ExecEnv` with the docker CLI, proving the seam: the whole built-in tool suite
passes through it with no tool code changed (only test helpers that opened the bash spill file with the host's `os`
package now read it through the env).
- **File operations** are short POSIX `sh` scripts with paths passed as arguments, never interpolated. Failures
  come back as exit codes and are mapped to `fs.ErrNotExist`/`fs.ErrPermission`. It needs GNU coreutils and
  findutils in the container (the `golang` and `debian` images; not busybox).
- **Killing the tree:** killing the `docker exec` client does not stop the process in the container. Each command
  gets a unique `LARP_EXEC_ID` environment variable; on abort or timeout every container process carrying it gets
  SIGTERM, then SIGKILL after the grace period. A process that clears its environment escapes this; a container
  sandbox is the boundary for untrusted work anyway.
- **Signals** are read from the exit status as docker reports it (129–159 = 128 + signal), so a command that exits
  with such a status itself is reported as killed.
- **Layering:** it is its own package (layer 2) so its container-only code does not weigh on `execenv`'s coverage
  gate; `execenv.ChunkWriter` (the UTF-8-safe output chunker) is exported for it and other ExecEnvs.

### D-052 Token estimate stays at four bytes per token (CORE-041)

Checked on 2026-10-24 against tiktoken's `cl100k_base` and `o200k_base` on this repository's Go source, Markdown
and JSON fixtures, the bytes/4 estimate undercounts by 5% (prose), 13% (Go) and 22% (JSON). That is within the
ticket's ±25%, so the constant is unchanged.
- **Why not tune it:** the estimate only covers messages added since the last provider-reported usage, and the
  reserve (at least 16k tokens, or half the window on small models) absorbs an undercount of that tail. A
  provider's `context_overflow` error still triggers compact-and-retry.
- **Caveat:** neither encoding is a Claude tokenizer. If real counts show a larger gap, switch to about 3.3
  bytes per token for JSON-like text rather than changing the anchor logic.

## Dependencies

| Module | Used in | Justification |
|---|---|---|
| `github.com/santhosh-tekuri/jsonschema/v6` | `tool` | Full JSON Schema validation with precise error locations |
| `github.com/aymanbagabas/go-udiff` | `tool/builtin` | Unified diffs (edit/write `Details.diff`, capped at 64 KB). No dependencies. Maintained by a Charm developer. |
| `github.com/bmatcuk/doublestar/v4` | `tool/builtin` | `**` globs. No dependencies. |
| `github.com/bmatcuk/doublestar/v4` (as the engine of `internal/ignore`) | `internal/ignore` | gitignore matching is our own ~150-line package on top of doublestar, tested against real `git check-ignore`. The existing Go gitignore libraries either lack nesting/negation or pull in all of go-git (CORE-032 spike). |
| `golang.org/x/sys` | `execenv` | Windows Job Objects |
| `golang.org/x/text` | `internal/textedit` | NFKC for edit hints |
| `charm.land/bubbletea/v2` | `teabridge` | TUI integration point |
| `charm.land/lipgloss/v2` | `examples`, `cmd` | Styled output |
| `charm.land/log/v2` | `examples`, `cmd` | `slog.Handler` for the binaries |
| `charm.land/fang/v2`, `github.com/spf13/cobra` | `cmd/larp-rpc` | CLI with Charm styling |
| `github.com/google/go-cmp`, `go.uber.org/goleak` | tests, `larptest` | Diffs, goroutine leak detection (`larptest.VerifyNoLeaks`) |
| `github.com/golangci/golangci-lint/v2` | `tools/` only | Pinned linter (D-027), never a dependency of `core` |
