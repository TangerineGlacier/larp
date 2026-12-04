# Decisions

Non-obvious decisions for the L.A.R.P. core engine (`core/`), including every deviation from Pi
(`earendil-works/pi@bd3c9b8`). Newest last. **[contract]** marks decisions that shape a teammate-facing interface.
Changing one goes through the contract-change policy in `docs/internal/SPRINT_PLAN.md` §4.

## Phase 0

### D-001 Go + Charm, not TypeScript
The original task spec named TypeScript/npm/Vitest/Biome. The project direction is **Go with the Charm ecosystem**
(charm.sh), as in the earlier `docs/internal/plan.md`. A first TypeScript scaffold was discarded. Spec items are translated to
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

`docs/internal/plan.md` stays as background reading. It does not bind this plan. Its Bifrost and decision-layer ideas belong to
other workstreams.
**Partly superseded 2026-11-12:** Go and Charm stand, but Bifrost and the decision layer's hooks are now in core
(D-061, D-062), following `Builders-Lodge/PLAN.md`.

### D-002 Module path `github.com/sreevatsansridhar/larp/core` (placeholder) **[contract]**
There was no remote when this was decided (it is now `TangerineGlacier/larp`). This path is a placeholder and **must be confirmed before the first tag (`core/v1.0.0-rc.1`)**, because
teammates import it. Changing it after the tag is a breaking change.
**Update 2026-11-12 (D-057):** kept unchanged for now; the remote is `TangerineGlacier/larp`.
**Superseded by D-067 (2026-11-13):** the module is `github.com/TangerineGlacier/larp/core`.

### D-003 Flat events instead of Pi's `message_update` wrapper **[contract]**
Pi resends the full partial message on every token. We emit flat deltas with `MessageID` + `Index`. The final message
comes once, in `MessageEnd`.

### D-004 Every event carries `Seq`, `TS`, `RunID` **[contract]**
The web UI needs ordering and de-duplication across reconnects. The clock is injectable for golden tests.

### D-005 System prompt as `[]SystemPart`, not transcript messages **[contract]**
Stable, cacheable prefix units with `CacheHint`, and simpler provider adapters. Mid-conversation tool changes are not
announced to the model in the transcript (that would be an additive change later).
**Superseded by D-054 (2026-11-12).**

### D-006 Core assembles the assistant message; providers stream a channel **[contract]**
`Stream(ctx, req) <-chan ProviderEvent`. A channel, not `iter.Seq`, so the assembler can `select` on `ctx.Done()`
even when a provider is blocked in I/O. Core drains the abandoned channel in the background so the producer can't leak.

### D-007 Providers own retries; core only reports them **[contract]**
`RetryEvent` → `ProviderRetry`. The one exception: compaction followed by a single retry on `context_overflow`.

### D-008 One `ExecEnv` instead of per-tool `*Operations`
A single seam for Docker/VM backends, enforced by depguard (`tool/...` cannot import `os`/`os/exec`).

### D-009 Edit misses fail with a hint; fuzzy matches are never applied
A wrong fuzzy apply is silent corruption. An extra turn costs little.
**Superseded by D-058 (2026-11-12).**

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
**Superseded by D-053 (2026-11-12).**

### D-018 Branch within a file; fork into a new file
`BranchFrom` records a `BranchEntry` so resume lands on the right leaf. `Fork` copies the path into a new file.

### D-019 Extensions are compiled-in Go values **[contract]**
Pi loads TS extensions at runtime. Go's `plugin` package is fragile (exact toolchain match, no Windows). Extensions are
passed to `agent.New`. Out-of-process extensions can come later over RPC.
**Extended by D-062 (2026-11-12).**

### D-020 Providers for binaries via a registry, like `database/sql` drivers **[contract]**
Go can't import a provider module named on the command line. `contract.RegisterProvider` in the teammate's `init()`,
plus a blank import in the integrator's `main`. `larp-rpc` itself ships with `--mock` only.
**Update 2026-11-13 (CORE-085):** `larp-rpc` and `larp` now blank-import `bifrostx`, so they offer the real providers.

### D-021 Default compactor is deterministic (`compaction.Digest`)
Testable, no model call, can't fail on provider errors. The LLM summary is should-have and falls back to the digest.
**Amended by D-060 (2026-11-12):** the digest stays as the fallback for decision-model compaction plans.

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
**Amended by D-061 (CORE-079, 2026-11-13):** the minimum is Go 1.27.3, which Bifrost requires; `core/go.mod` and `go.work` say
`go 1.27.3`, and the docker test image is `golang:1.27.3`.
**Amended 2026-11-13 (CORE-072):** raised to Go 1.27.4, and Bifrost's `andybalholm/brotli` to v1.2.7 and
`klauspost/compress` to v1.20.2: govulncheck found GO-2026-6859 (`net/http`, fixed in 1.27.4), GO-2026-6888 and
GO-2026-6865 reachable from our code through Bifrost. `make vulncheck` reports none affecting the code again.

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
**Amended by D-058 (2026-11-12):** pi's fuzzy match is now applied; these hints are shown only when even that fails.
The hints are, in order:
1. a whitespace-insensitive match, naming the indentation, trailing-space or inner-spacing difference
2. a typographic-character match (NFKC, curly quotes, dashes, NBSP), naming the differing character
3. the nearest window by bigram Dice similarity (≥ 0.6), with ±3 lines of context

Every hint shows the exact current text, numbered like `read`, so the model can copy it. Files over 1 MB get only
the whitespace hint. Measured cost: about 30 ms for a 10k-line file.

### D-043 grep: ripgrep defaults, one semantics for both backends (CORE-032)
**Superseded by D-059 (2026-11-12)** for hidden files, glob handling and how `rg` is obtained; "one semantics for
both backends" still holds.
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

## Phase 2: pi alignment (2026-11-12)

Reference: pi cloned at `Builders-Lodge/pi`, commit `ab74d4624` (2026-11-12). Plan: `docs/internal/SPRINT_PLAN.md`,
Sprints 8–13. Goals: `Builders-Lodge/PLAN.md`.

### D-053 Pi's message and session shapes, with larp extras as optional fields **[contract]**
Messages, content blocks, usage, stop reasons and session files (v3 header and pi's entry types) follow pi's types,
with pi's field names. larp-only data (message `id`, `origin`, `cacheHint`, the `branch` entry) stays as optional
fields or extra entry types that pi ignores. The goal is "pi-shaped": pi can open larp sessions and larp loads pi's,
tested in CI (CORE-065). It is not a strict round-trip, because some larp views (for example decision-model
compaction) have no exact pi equivalent. larp's v1 session format is dropped with no converter; nothing had shipped.
Replaces D-017.

### D-054 The system prompt lives in the transcript as pi's `SystemMessage` **[contract]**
A leading system message carries the base prompt, named `sections` and `toolsAdded`. Later changes are appended as
update messages (section replace or remove, `toolsAdded`/`toolsRemoved`) instead of rewriting the start of the
request. This keeps the cached prefix intact when tools change mid-conversation, which the tool shortlist (PLAN D3)
does every step. It also records in the session what the model was shown. Section IDs reuse the old part IDs;
per-section cache hints are a larp extra. Replaces D-005.

### D-055 Keep larp's event stream; RPC adopts pi's commands **[contract]**
D-003 stands: flat deltas with `seq`, not pi's `message_update`. RPC adopts pi's command names, parameters and
response shape, writes event lines bare as pi does, and keeps larp's `ready` line, error codes, `list_sessions`,
`branch` and `shutdown` as extras. Consequence: pi's own RPC clients don't fully work against larp, because the event
shapes differ.

### D-056 Contract 2.0.0 as one cut-over, without a deprecation window **[contract]**
The reshape touches every message, so old and new shapes can't coexist. Every teammate approved the breaking change
offline on 2026-11-12. The engine moves in one merge (CORE-058/059), with a migration table in
`CONTRACTS_CHANGELOG.md`. `core/v1.0.0-rc.1` was never tagged, so the module stays on its v1 path and the first RC is
cut on contract 2.0.0 (CORE-072).

### D-057 Module path unchanged for now
D-002's placeholder `github.com/sreevatsansridhar/larp/core` stays until the project owner says otherwise. CORE-072
must confirm it with them before tagging.
**Superseded by D-067 (2026-11-13).**

### D-058 `edit` applies pi's fuzzy matches; larp's hints remain for total misses
Exact match first. Otherwise match in pi's normalized space (NFKC, trailing whitespace, curly quotes, dashes, special
spaces) and apply. Lines the edit doesn't touch are copied byte-for-byte, including line endings, BOM and trailing
newline. Accepted risk: the touched lines can change in ways the model didn't ask for (for example a curly quote in a
string literal becomes ASCII). UIs see a fuzzy flag in `Details`. When even the fuzzy match fails, the error carries
larp's hints (D-042). Replaces D-009; risk R1 updated.

### D-059 `grep`/`find` use ripgrep and fd like pi, with verified downloads and the Go backend as fallback
Arguments follow pi (`--hidden`, `--no-config`, `--no-require-git` outside git), so hidden files such as `.github/`
are searched (`.git/` excluded). Missing binaries are downloaded like pi's `tools-manager.ts`, but at pinned versions
with SHA-256 checksums in source, into `$LARP_HOME/bin`. When a download isn't possible (offline, containers,
`LARP_NO_DOWNLOAD=1`), the Go backend runs with the same rules. Supersedes parts of D-043.

### D-060 Compaction becomes a per-message plan decided by the decision model **[contract]**
Prefix-only compaction (larp's `KeepFromIndex`, pi's `findCutPoint`) can't keep an old message verbatim. A
`CompactionResult` becomes a plan: keep, summarize or drop per message, with each summarized run replaced by one
summary in place. The engine keeps tool calls with their results, keeps the recent tail and keeps pinned messages.
Stored as a pi `compaction` entry for the leading cut plus `context_edit` entries. The contract lands in CORE-070; the
decision-model compactor comes with PLAN D0/D2 and runs in shadow mode first. The digest stays as the fallback.

**As built (CORE-070, 2026-11-12).** `CompactionResult{Plan []Disposition, Summaries}` replaces `Summary` and
`KeepFromIndex`. `compaction.Resolve` repairs a plan by keeping more, never less: tool calls and their results share the
least destructive disposition, the **last message** (with its tool call or results) is kept, pinned messages are kept, and
an earlier compaction's summary is dropped only with a leading summary. (The recent tail is the last message and not "the last
user message on", which would stop a long single-prompt tool loop from ever being compacted; a compactor keeps more by
itself, as the digest does with its token budget.) An unusable plan falls back to the digest. A `context_edit`
replacement may carry a larp-only `summary` so that a resume rebuilds the same context; pi ignores it and shows the
summary text as the message's content. A summarized run that follows the leading cut is stored by editing its first
message; if the leading region holds only drops they are edits too, because a `compaction` entry needs a summary.
**Amended 2026-11-13 (review fix):** the kept tail starts at the last message the provider is sent
(`compaction.Sendable`), not at the last message. After a `context_overflow` the last message is the failed assistant
reply, which is never sent; keeping only it let a plan summarize away the request that overflowed, so the retry had
nothing to answer.

### D-061 Bifrost in core, as one `bifrostx` package; Go 1.27.3
(The Go minimum is now 1.27.4; see D-025.)
Matches PLAN.md: one adapter, the only package that imports Bifrost, registered through the provider registry
(D-020). The model-selector teammate builds routing on top. Bifrost requires Go 1.27.3, so the whole workspace moves
(CORE-079). Spike findings (binary size, build time, pinned version) go here after CORE-078.

**Spike findings (CORE-078, 2026-11-13; `spikes/bifrost-m0`).** Pinned `github.com/maximhq/bifrost/core v1.15.2`
(2026-11-10). Verified against a fake of Anthropic's streaming Messages API that also checks what Bifrost sends; the
same program calls the real API when `ANTHROPIC_API_KEY` is set, which **has not been run yet**.
- **All four behaviours work through the chat streaming API** (`ChatCompletionStreamRequest`): thinking arrives as
  `delta.reasoning_details` with the text and a separate `signature`; tool calls as OpenAI-style `tool_calls` deltas
  (ID and name first, then argument fragments); replaying `reasoning_details{type: "reasoning.text", text, signature}` on
  the assistant message sends Anthropic a `thinking` block with the signature intact; cancelling the context closes the
  channel within one chunk and the HTTP request is dropped (the server sees the disconnect).
- **The adapter must translate:** finish reasons are OpenAI's (`tool_calls`, `stop`, `length`), not Anthropic's. A
  cancelled stream ends with no error chunk and **no usage**, so the adapter reports `aborted` itself. Usage is
  `prompt_tokens`/`completion_tokens` with cache reads and writes in `prompt_tokens_details`.
- **Context overflow is not classified by Bifrost** (its `FailureClass` has no overflow class), so the adapter maps it
  from status and message, as pi's `utils/overflow.ts` does.
- **Logging:** Bifrost logs JSON lines to stdout by default; the adapter passes its own `schemas.Logger` backed by
  `slog`, or RPC's stdout would be corrupted.
- **`replace` directive:** Bifrost's go.mod replaces `github.com/mark3labs/mcp-go` with
  `github.com/maximhq/mcp-go v0.0.0-20261102181017-b7da3bc145a1`. Replace directives do not apply to importers, so
  `core/go.mod` must carry the same line, and it must be updated with every Bifrost bump (the build fails otherwise:
  `undefined: client.WithRequestClientCapabilities`).
- **Cost:** the spike binary is 37.3 MiB (26.0 MiB stripped) against 14.6 MiB for `larp-rpc` today; the build list grows
  from 57 to 137 modules. Cold build 7 s, warm 1 s on an Apple M4. Acceptable for a CLI; it is why only `bifrostx`
  (and the binaries that blank-import it) may import Bifrost, so `headless` benchmarks without it stay small.

**As built (CORE-080, 2026-11-13).** `core/bifrostx` registers `anthropic`, `openai`, `google`, `openrouter`, `groq`,
`mistral`, `xai`, `deepseek` and `cerebras` (pi's names) with keys from their usual environment variables, read per
request. `New(Config)` builds a client with its own keys, endpoints, logger, retries and model descriptions;
`SetDefault` swaps the one behind the registered names.
- **System messages are folded** into one leading system message and the current tool set, as pi does for providers
  without mid-conversation system messages (`supportsMidConvoSystemMessages: false`, pi's Anthropic default). Each
  section is its own text block, so a section's cache hint lands on that block.
- **Thinking** is replayed as `reasoning_details` only to the model that produced it, as pi does; redacted reasoning
  goes back as `reasoning.encrypted`. The thinking level becomes Bifrost's `reasoning.effort` (`xhigh`/`max` send
  `high`); Bifrost picks the budget or adaptive mode per model.
- **Stream:** blocks are numbered in order of appearance; text and thinking blocks close when anything else starts; tool
  calls stay open until the end, and on `length` the last one stays open so the engine reports it as truncated (D-037).
  A stream that closes without a finish reason is a retryable `network` error, not a silent success.
- **Errors:** pi's overflow patterns plus HTTP 413 give `context_overflow`; **a 429 is never an overflow**, whatever its
  text ("Too many tokens, please wait"), so a rate limit is not answered by compacting.
- **Leaks:** each request's `BifrostContext` is cancelled when its stream ends; Bifrost watches the parent context in a
  goroutine that otherwise lives as long as that context. fasthttp's per-host idle cleaner (exits about 10 s after the
  last request) is the only goroutine the tests' leak check ignores.
- **Layering:** rank 2 (contract and `catalog`, since CORE-082); archtest rule `bifrost-only-in-bifrostx` and a matching depguard rule.

**Retries (CORE-081, 2026-11-13).** Bifrost's own retries are switched off (`MaxRetries: 0`) and `bifrostx` retries
instead, because Bifrost offers no per-request way to observe a retry (its retry log is global and its tracer spans carry
neither the error nor the delay), and D-007 wants every retry reported. A request that fails before its first chunk
(including an error delivered as the stream's first event) is retried when the error is retryable (408, 409, 429, 5xx,
529, no response), up to `Config.MaxRetries` (the registered default: 2), each preceded by a `StreamRetry` with the
attempt, delay and error. The delay is pi's: 0.5 s doubling, at most 8 s, with up to 25% jitter; `Retry-After` is not
honoured because Bifrost does not expose response headers. A failure after output has started is never retried. The
provider implements `contract.RetryController`: `set_auto_retry false` fails at once, `abort_retry` ends a backoff with
the error it would have retried.

### D-062 Hooks for the decision layer **[contract]**
Adds `PrepareRequest` (model, thinking level, active tools and messages for one request), `FinishTurn` (continue or
end, sticky model switch), `BeforeCompact` and `SessionEnd`, plus a tool `exposure` (`active`, `deferred`). These are
the seams in PLAN.md §3. Same fail-safe rules as the existing hooks (D-049). Extends D-019.
**Amended 2026-11-13 (review fix):** an active tool that a `PrepareRequest` hook leaves out of `ActiveTools` stays out of
later declarations until a hook adds it back (remembered per agent, not in the session). Before, each turn's system sync
declared it again and the hook removed it again: two system patches per turn and a request that changed every turn,
which defeats D-054. After a resume the first request may declare it once more, until the hook runs.

### D-063 Queue modes default to pi's one-at-a-time; retries stay the provider's job; user bash runs outside the run **[contract]**
(CORE-068, 2026-11-12.) The agent takes one queued steering message, or one follow-up, per delivery point, as pi does; `all`
takes every queued message at once (it was larp's only behaviour before). `set_steering_mode` and `set_follow_up_mode`
change it at any time. `set_auto_compaction` overrides `Options.Compaction.Enabled` at run time and only affects threshold
compaction (overflow and manual compaction stay on). **Retries are not an engine feature** (this keeps D-020): `set_auto_retry`
and `abort_retry` go to a provider that implements `contract.RetryController` (Bifrost will, CORE-080/081) and are
accepted and remembered otherwise. The user's `bash` command runs on its own goroutine, so `abort_bash` can stop it, and is
recorded as a `bashExecution` message; during a run it is held back until the run ends so it cannot split a tool call from its
result, as in pi. The RPC response arrives when the command ends.

### D-064 Tools aligned with pi's current tools; the differences kept on purpose (CORE-077, 2026-11-12)
**Adopted:** `edit` fuzzy matching and normalized-space uniqueness (D-058); `grep` and `find` with pi's ripgrep and fd calls, hidden files, notices and limits (CORE-075/076, D-059);
`ls` as pi lists it (alphabetical and case-insensitive with files and directories mixed, `/` after directories, dotfiles included, a `limit` parameter, pi's notices, `(empty directory)`; the `all` parameter and the sizes are gone);
`read`'s continuation notices and its out-of-range message; `bash` accepts pi's `timeout` as well as `timeoutSec`; descriptions and parameter wording for grep, find and ls.
**Kept, with the reason:**
- `read` numbers its lines (`<n><tab><text>`): the model can quote a line for a follow-up `read offset=`, and edits still match the text. Pi prints the raw text. Revisit if a model benchmark shows the numbers hurt edits.
- `read` refuses to let a file be overwritten or edited unseen or stale (`FileTracker`, D-011/D-012), and `write` refuses to overwrite a file that was never read: protection against losing work, which pi does not have.
- `bash` has a default timeout (120 s, at most 600 s) and keeps the first 200 and last 1800 lines of long output; pi has no default timeout and keeps the last 2000 lines. A hung command must not hang the agent, and the start of a build log is usually what explains its end.
- `grep` and `find` show paths relative to the working directory, not to the search path: the next call (`read`, `edit`) needs them that way. Results are sorted (`--sort path`; `find` sorts what fd returns).
- `read` does not take BMP images (the image formats are the ones providers accept: PNG, JPEG, GIF, WebP).
- Go backends exist for `grep` and `find` where pi has none, and produce the same output.

### D-065 Routed requests are recorded, and a session resumes on the model of its last request **[contract]**
(2026-11-13, review fix.) A `PrepareRequest` route applies to one request in memory, but its assistant message names the
routed model, and the session's model is the later of the last `model_change` and the last assistant message (pi's
rule). So a resume already landed on the routed model, without any entry saying why. PLAN D1 asks for each route to be
recorded. The engine now writes a `model_change` before every request whose model differs from the session's current
one: the route, and the return to the agent's model on the next unrouted request. A session whose last request was
routed resumes on the routed model; that carry-over is intended. The agent tracks the session's model itself after
reading it once, so the check costs nothing per turn.

### D-066 The model catalog comes from a pinned pi-ai release, read as data (CORE-082, 2026-11-13)
pi builds its catalog at build time from live sources (models.dev, OpenRouter, Vercel's gateway), so the pinned pi
checkout holds no catalog data, and running pi's generator would give a different catalog every day. The published
`@earendil-works/pi-ai` package ships the generated data, so `scripts/export-pi-catalog.ts` downloads a pinned
release (1.5.2, the release just before pi `ab74d4624`), checks its npm sha512, extracts only
`dist/providers/data/*.json`, checks each file against the release's SHA-256 manifest, and keeps the chat models as
pi's `flattenChatModelCatalog` does. **Nothing from the package is executed**; it is read as JSON (importing the
package's JavaScript was refused by this machine's safety check, and reading data is all that is needed).
`core/catalog` embeds the result (1,643 chat models, 42 providers, about 830 KB as indented JSON so refreshes diff
well) and looks models up by provider and ID; `contract.ModelInfo`'s pi-JSON decoder reads it unchanged. `bifrostx`'s
default client uses it for `Provider.Info`, so the engine knows each model's window, limits, reasoning support and
prices, and computes cost from the prices when the provider reports none. `ModelInfo.API` is pi's (for example
`anthropic-messages`), which keeps pi's same-model rule for replaying thinking.

### D-067 Module path `github.com/TangerineGlacier/larp/core` **[contract]**
(2026-11-13.) The project owner chose to match the Git remote (`git@github.com:TangerineGlacier/larp.git`) before the
first tag, so `go get github.com/TangerineGlacier/larp/core@core/v1.0.0-rc.1` resolves. Changed in every `go.mod`
(`core`, `tools`, `spikes/bifrost-m0`), every import, the archtest `Module` constant, the linter's local prefix and the
coverage gates. Go module paths are case-sensitive: importers must write `TangerineGlacier` with that capitalisation.
Teammates replace `github.com/sreevatsansridhar/larp/core` with the new path in their imports (one `sed`); nothing else
changes. Replaces D-002 and D-057.
**Superseded by D-117 (2026-12-03):** the module is `github.com/code-larp/larp/core`.

### D-068 Settings and model resolution follow pi, for both binaries (CORE-085, 2026-11-13)
`core/settings` (layer 4) reads `$LARP_HOME/settings.json` with pi's field names (`defaultProvider`, `defaultModel`,
`defaultThinkingLevel`, `compaction.{enabled,reserveTokens,keepRecentTokens}`); other pi settings in the file are
ignored. Only the global file is read: pi's project-level `.pi/settings.json` has no larp equivalent yet. API keys are
not settings; providers read their environment variables.
**Resolution** is a port of pi's `model-resolver.ts`: `provider/id` (case-insensitive; IDs may contain `/`), a bare ID
on any provider, a `:level` thinking suffix, and part of an ID or name, which picks the newest alias over dated IDs.
Which providers have a key only breaks ties, as in pi. An ID the catalog lacks on a named provider resolves with that
provider's limits and a warning (pi's fallback model, so a new model works before the catalog is refreshed), **unless
it is within two edits of a known model**: then it is a "did you mean" error. Without a model, the settings' default
is used when its provider has a key, else pi's default model of the first provider with a key (`DefaultModels`).
The thinking level is the suffix, else the settings' default, else pi's `medium`; `rpc.Options.Thinking` applies it to
new sessions (resumed ones keep theirs).

### D-069 `larp`: pi's print and JSON modes; no interactive mode yet (CORE-084, 2026-11-13)
`core/cmd/larp` is the PLAN M4 harness, built with Fang/Cobra like `larp-rpc` and with the same agent setup (built-in
tools, local env, file tracker, the cached system prompt with `AGENTS.md`, settings' compaction). As in pi's
`print-mode.ts`, each message (arguments, with piped stdin appended to the first) is sent in turn; `--mode text`
prints the last assistant message's text, `--mode json` writes the session header and then every event as one JSON
line, the same event JSON as RPC. A run that ends in an error or abort writes the reason to stderr (text mode) and
exits 1, or 130 after an interrupt. `-c` continues the newest session for the working directory, `-r` resumes one by
ID or `.jsonl` path; a resumed session keeps its model and thinking level unless `--model`/`--thinking` say otherwise.
`-p` is required: the interactive TUI belongs to the M7 teammate, and running without `-p` says so instead of
guessing. `--mock` replays a script, for tests and demos.
*Superseded in part by D-071:* running without `-p` now opens the interactive TUI.

### D-070 Skills as in pi, from `.agents/skills` and `$LARP_HOME/skills` (CORE-086, 2026-11-13)
A port of pi's `skills.ts` in `core/prompt`. Skills are found in `$LARP_HOME/skills` (read from the local disk) and in
`.agents/skills` in each directory from the repository root down to the working directory (read through the
`ExecEnv`, like `AGENTS.md`, D-048); pi looks in `<cwd>/.pi/skills` only. A directory with a `SKILL.md` is one skill
and is not searched further; loose `.md` files count at the top of a skills directory; hidden entries and
`node_modules` are skipped; the first skill with a name wins (user skills before project ones, as in pi), others are
warned about. A file without a `description` is not a skill; name and length problems are warnings, as in pi.
Two deliberate differences: pi also honours `.gitignore`-style files inside skill directories (not ported), and a loose
file without a `name` is named after itself, where pi names it after its directory (every loose file would be called
`skills`). Front matter is read by a small parser for top-level scalars (plain, quoted, `|` and `>` blocks), which is
all a skill uses, instead of adding a YAML dependency.
The system prompt gets one `skills` section (pi's Agent Skills XML: name, description, location; skills with
`disable-model-invocation: true` left out) between the context files and `env`, and the skill files are part of the
prompt cache key, so adding or editing a skill rebuilds the prompt and nothing else does. The model loads a skill with
`read`. `/skill:<name> args` expands to the skill's body as pi does, in RPC `prompt`/`steer`/`follow_up` and in
`larp` messages; RPC `get_commands` lists `skill:<name>`. `prompt.Options.NoSkills` turns discovery off.

### D-071 The interactive TUI lives in `core/cmd/larp` (PR #3, 2026-11-19)
M7's first cut is the `larp` binary's interactive mode, in `core/cmd/larp/tui.go`, instead of a separate `tui/` module
in the workspace: it needs the same agent setup as print mode (D-069), and keeping it in one binary avoids a second
module to version against the contracts. Running `larp` without `-p` opens it; `-p` keeps print and JSON modes as in
D-069. The TUI consumes the event stream through `teabridge` like any other consumer, and archtest already allows
`charm.land/...` in `cmd/` (layer 7). New dependencies, all in `cmd/larp` only: `bubbles/v2` (viewport, text input,
spinner), `glamour/v2` (markdown), `chroma/v2` (code highlighting; already a glamour dependency), `atotto/clipboard`
(`ctrl+y` copies the last code block), and `charmbracelet/x/ansi` in tests. The TUI teammate keeps owning M7, now in
this module. Tool-call approvals (Phase 3) need an approval dialog here, not only over RPC.

### D-072 Classifier types follow pi's; larp's extras are optional fields **[contract]** (CORE-089, 2026-11-20)
`contract.Classifier`, `ClassifyRequest`, `ClassifyResult` and the three question and answer types have pi's JSON
(`ClassifierQuestion`, `ClassifierContext`, `ClassifierAnswer`, `ClassifierResult` at `ab74d4624`), so pi's fixtures
decode and re-encode unchanged. Differences from the ticket's sketch: `Classify` takes and returns pointers, like
`Provider.Stream`; the confidence helper is the function `contract.Confidence(a)`, because `ChoiceAnswer` needs a
`confidence` field and Go will not allow a method of the same name; the calibration flag is `Uncalibrated`, so the
zero value is the common, calibrated case. Every backend checks its answers with `ClassifyRequest.CheckAnswers`.
The contract version stays 2.0.0 until Phase 3 closes (CORE-122): bumping it earlier would regenerate every fixture
that carries it, and the additions are optional fields.

### D-073 Classifier backends and the tiered classifier (CORE-090 to CORE-092, 2026-11-20)
Backends are named in `settings.json` under `decide.backends` (`classify.BackendConfig`: type, URL, key or the name of
an environment variable that holds it, model), because that file already holds what a user keeps private; the policy
file refers to backends by name only (D-074). `settings` imports `decide/classify` for the shape and nothing under
`decide/` imports `settings`, as the layering requires.
- **System One** (`classify.SystemOne`) is pi's `typesafe-system-one` protocol, including its three image forms
  (TypeSafe `assets` with the opt-in header, Clef's `images` list, OpenRouter's `image_url` parts). Bool questions go
  out as the wire's `noul` type. Cloudflare's Workers AI envelope is not ported; the ticket named TypeSafe-compatible
  servers. There are no retries inside the client: the tiered classifier moves on to the next backend, and a caller
  that wants a retry has the error's `Retryable` flag.
- **Chat** (`classify.Chat`) asks any registered provider for one JSON object that answers every question, retries
  once with the problem named, then fails. Its answers are marked `Uncalibrated`. It reads leniently (prose or a code
  fence around the object, an option in the wrong case, a missing probabilities map) and strictly about values.
- **Errors** are `*contract.ProviderError` with bifrostx's codes; a timeout is a retryable network error. A caller's
  cancelled context returns an error that wraps `ctx.Err()`. `classify.WithTimeout` gives any backend the per-call
  timeout from policy.
- **Tiered** sends only the questions below a tier's floor to the next tier. A tier that fails is skipped. When a later
  tier fails, the best answer found so far for a question is kept with its low confidence: the policy compares
  confidence with its own thresholds and resolves a doubtful case as "ask", so keeping the answer is no less safe than
  failing the whole classification. The error appears only when a question gets no answer at all, as a `*TiersError`
  that names each tier and why. The last tier's floor is ignored.

### D-074 `hooks.json`: JSON, backend names only, a project can only tighten (CORE-093, 2026-11-20)
PLAN D0 said `hooks.yaml`; the policy file is JSON like `settings.json`, which avoids a YAML dependency and a second
syntax. It is `{"hooks": {"<hook>": {mode, tiers, floors, thresholds, timeout, actions}}}`, read from
`$LARP_HOME/hooks.json` and `<project>/.larp/hooks.json` over built-in defaults (every hook in `shadow`; the
permission hook's default is CORE-101's to set). Unknown keys are errors with the file and line.
A repository must not be able to switch off checks its user turned on, so the project file may only tighten: a lower
`mode` (off, shadow, on: `on` is a hook acting by itself), higher `floors`, lower `thresholds` (every threshold means
"act when the probability is at least this"), a shorter `timeout`, and `actions` at least as strict (block, ask,
allow). A project cannot change `tiers`. A threshold or action the user's policy does not set cannot be tightened
either, because the hook's built-in level is unknown to the policy package. A looser value is ignored with a warning;
`larp --show-policy` prints the resolved policy, the files read and the warnings.

### D-075 Decisions are `custom` session entries, outcomes are separate entries (CORE-094, 2026-11-20)
A decision is a `custom` entry with `customType: "larp.decision"` whose data is a `decisionlog.Record`: hook, whether
it acted, the action, a one-line reason, the subject (turn, tool call, compaction entry or model-change entry), the
classifier's whole `ClassifyResult` (backend, model, answers with probabilities, usage, which tier answered what), the
error when the backend failed, and the latency. Pi ignores `custom` entries; the picompat test opens such a session
with pi's own `SessionManager`. Session entries are never rewritten, so what is learned later (the tool failed, the
user overrode an ask, the escalated turn passed) is a second entry, `larp.decision.outcome`, that names the decision's
ID; `decisionlog.Read` joins them. The classifier's input state is not stored, because it can hold file contents and
commands. `larp decisions <session>` exports the records as JSON lines.

### D-076 The llama-server backend reads log-probabilities and is calibrated (CORE-095, 2026-11-20)

`classify.Llama` ports pi's `llama-cpp-classify`: no token is generated for the answer. Each question becomes one chat
prompt (the model's own template, thinking off) whose answers have single-token labels: letters for a choice, `Yes`/`No`
for a bool, digits for a score. `/completion` with `n_predict: 1` returns the log-probabilities of the likeliest next
tokens, and the answer is the softmax over the label tokens (a label that is missing is retried with a deeper list,
then reported). The probabilities are measured, so `Uncalibrated` stays false, unlike the chat fallback (D-073). Choice
options are sorted by name where pi uses object order, because Go maps have none; the labels are assigned in that
order. larp does not start `llama-server` (the URL is configured; `type: "llama-server"` in `decide.backends`), a
missing endpoint or an unloaded model is a clear error, and images are rejected. Not ported: pi's built-in retries
(like D-073's System One client). The tests use replies shaped like the server's (`testdata/llama`) and, since 2026-11-21,
replies recorded from a real llama.cpp server (`testdata/llama/live`, b12110, a thinking model; the template is rendered
with thinking off and the server's own answer matches the softmax). `LARP_LLAMA_URL` (and `LARP_LLAMA_MODEL`) enable an
integration test, which passed against it.

### D-077 An "ask" is a verdict, and a host interface answers it **[contract]** (CORE-098, 2026-11-20)

`BeforeDecision` gains `Ask *ApprovalRequest`, and the host answers through `contract.Approver`
(`agent.Options.Approver`, `Agent.SetApprover`). Pi lets an extension call `ctx.ui.confirm` inside its hook. larp does not,
for four reasons. The engine, not each hook, must decide what an ask means when nobody can be asked: a headless run
(`larp -p`, RPC with no client) cannot answer, and an unanswered `confirm` would hang it, so an ask with no Approver
is a block whose reason tells the model that the action needs the user's approval (`by: no_ui`). Several hooks (a permission
rule, auto mode, a user hook) can ask about one call, and the user should see one question: the asks are merged
(first title, every message, the highest risk tier, only the choices all of them offer). A hook that blocks wins over any
ask. The engine owns ordering and the clock: asks are presented one at a time in call order, calls that did not ask keep
running, and a later call that conflicts with a waiting one waits for it; an abort answers the waiting call as aborted and
an optional timeout denies it. And the UI is not part of the hook, so the terminal UI, the RPC server and tests can each
supply their own Approver.

The answer is `allow_once`, `allow_always` (with the rule to remember; offered only when the request names one) or `deny`
(with a note for the model). The hook learns the outcome from `ApprovalRequest.Resolved`, which the engine calls once
(also for `no_ui`, `timeout`, `abort` and `error`), so storing a rule or logging the outcome is the hook's job, not the
engine's. Events: `approval_request` (only when an Approver is asked) and `approval_resolved` (`by`: `user`, `rule`,
`timeout`, `no_ui`, plus `abort` and `error`, which the ticket did not list). An Approver that returns an error, panics, or
answers with a choice that was not offered is a denial. The engine does not wait for an Approver that ignores its
context. Default timeout: none in the engine (a person may take as long as they need), a finite one in RPC (CORE-099).

### D-078 The decision layer is wired by `decide.Layer`, hooks are builders, shadow is enforced by the hook (CORE-096, 2026-11-20)

`decide.Load` reads the policy and returns a `*decide.Layer`, an extension for `agent.Options.Extensions` and
`rpc.Options.Extensions`; both binaries add it, so every run goes through the same wiring. The layer opens each
classifier backend once and shares it between the agents of a connection (RPC makes one per session switch). For each
hook whose mode is not `off` and that has a tier to ask, it calls the hook's `Builder` with `Deps`: the policy, a tiered
classifier with the policy's timeout, a `decisionlog.Log` that writes `larp.decision` entries and reports each decision as
a `decision` event, and a logger. No hook implementation exists yet (each arrives with its own ticket and adds a line to
`decide`'s table); a hook that is configured without one is reported once and skipped.

Three choices. (1) **Shadow is the hook's duty, `Deps.Policy.Acts()` its signal.** The verdict types differ per hook
(`BeforeDecision`, `TurnDecision`, a changed `RequestState`), so the layer cannot null them from outside; the
integration test (every hook in shadow behaves exactly as with no hooks) is what keeps each hook honest, and every
hook ticket must pass it. (2) **A backend that is down never fails a run.** A backend that cannot be opened (no key, an
unknown name) is kept as a classifier that fails every call, so the hook sees an error, records it (`Record.Error`, shown
in the status bar) and falls back to its no-decision behaviour; only a policy file with an error stops startup. (3)
**Two small `ExtensionAPI` additions**, `AppendEntry` (pi's `appendEntry`) and `EmitDecision`, because the hooks live in
extensions, which cannot reach the session or the event bus otherwise. `EmitDecision` is narrower than a general
`Emit` on purpose: an extension cannot forge `agent_end` or a tool event. Model tiers (`decide.Setup`'s fourth
argument in the ticket) arrive with CORE-105 as a new field of `Options`; there is nothing to pass until then.

### D-079 Replay runs the hooks in shadow over a recording, through the RPC server (CORE-097, 2026-11-20)

`larp replay <session> --policy hooks.json` takes a session's current branch and feeds its user messages, one prompt
each, to an in-process `rpc.Serve` over pipes, so the run goes through the same protocol a client uses. The model is a
`MockProvider` scripted with the recorded assistant messages (their text, thinking and tool calls with the recorded call
IDs and token usage); each tool the recording used is replaced by a stub that returns the result recorded for that call
ID, so no model is called, no tool runs, and the session file is never written (the replay session is in memory). The
policy comes from the given file over the defaults (`policy.LoadFile`), with every hook forced to shadow
(`Policy.Shadowed`), so a policy that says `on` can be tried without effect. The hooks ask the real classifier backends of
`settings.json`, which is the point: it measures a backend on real sessions. Decisions come back through `get_entries` and
are written with `decisionlog.WriteJSONL`; `scripts/plot-decisions.py` draws the probability per hook over turns
(matplotlib, or a text chart with `--ascii`). A replay that does not fit the recording (a missing reply, a run that ends
in error) stops with "the replay diverged"; user messages that a hook injected (origin `extension`) are skipped, and a
steering or follow-up message is replayed as a prompt of its own, so a session recorded with mid-run steering replays with
its turns in another run. With no active hook, or none with a tier to ask, replay refuses to start.

### D-080 Bash commands are analysed with `mvdan.cc/sh/v3` into `core/internal/bashparse` (CORE-100, 2026-11-21)

Permission rules and the auto-mode classifier (CORE-101, CORE-102) need what a command does, not its text: the regexes
in `examples/extensions/bashguard` are fooled by quoting, `/bin/rm`, `$HOME`, a `cd` earlier in the line, or a command
inside `$(...)`. `bashparse.Analyze(cmd, opts...)` parses with `mvdan.cc/sh/v3/syntax` (pure Go, BSD-3, the parser behind
shfmt; bash dialect) and returns every simple command with its name, arguments, `Wrappers` (sudo, doas, env, nohup, time,
nice, timeout, xargs, ...), redirections, the paths it names (resolved against the working directory, `Inside` or not) and
the directory it runs in. It is layer 1 and depends on nothing in core.

Choices worth knowing. (1) **`Opaque` means the riskiest case.** It is set when the command does not parse, for `eval`,
`source`, a shell given a string, a file or its input (`curl ... | sh`), a computed command name (`$cmd`, `$(which rm)`),
`su`, and options of a wrapper the table does not know. Rules must treat it as worse than any known command. A literal
`sh -c '...'` string is also analysed and its commands are listed (with `Via: "sh -c"`), but the command stays opaque:
the point of the flag is that nothing inside can be trusted to be all of it. (2) **Paths are lexical and a path with an
expansion is `Unknown`, never inside.** Symbolic links are not followed, `~` and `$HOME` are the configured home
directory and every other variable is unknown, and `.*` is unknown because it matches `..`. Under a working directory of
"" relative paths are unknown. (3) **`cd` is followed in straight-line code only**, restored at the end of a subshell
or substitution, and unknown after `cd $X`, `cd -` or `popd`; a `cd` on one side of `||` or in a branch counts as if it
always ran, which can only mislead towards more commands being inside. (4) **Which arguments are paths** is a heuristic:
every operand of a known file command (rm, cp, cat, ls, chmod, ...), the leading operands of `find`, `dd`'s `if=` and
`of=`, `--option=/path`, and any other word that starts with `/`, `~` or `.` or contains `/`. A word like `fix/a` in a
commit message is therefore a path; the cost is a rule that sees one more path, not one fewer. (5) **`Analyze` takes
options** (`WithCWD`, `WithHome`) rather than a working directory argument, so `Analyze(cmd)` stays valid. (6) On Windows
the bash tool runs under Git Bash, whose `/c/Users/...` paths cannot be mapped to the working directory here: an
absolute path that does not match is outside, which is the safe side.

It is fuzzed (`FuzzAnalyze`: no panics, every path resolved or unknown, an opaque result always has a reason; about 11
million executions on its first run found nothing), and `TestBashguardCases` runs bashguard's blocked and allowed
commands through it, with the spellings its own comments say fooled it.

### D-081 Permission modes: hard deny, then allow, then the mode; the default is ask (CORE-101, 2026-11-21)

`core/permission` is the deterministic gate under auto mode (PLAN D3: the classifier is never the only gate). It is an
extension whose `BeforeToolCall` hook checks every call in this order. (1) **Hard deny**, in every mode, `off`
included: built-in rules read from `bashparse` (D-080), the deny rules of `settings.json` and of the project's
`.larp/settings.json`, and write and edit outside the working directory. The built-in shell rules replace the regex list
of `examples/extensions/bashguard` (which stays as an example of a custom rule): recursive `rm`, `chmod` or `chown` of
the filesystem root, the home directory, the working directory or a directory above one of them (or all their contents:
`/*`, `~/*`, `*`); force pushes (`-f`, `--force*`, `--mirror`, `+refspec`), `git reset --hard`, `git clean -f`; `mkfs*`,
`dd` or a redirect to a disk device; shutdown, reboot, halt, poweroff; a fork bomb. Because they read the analysis, they
see through quoting, `/bin/rm`, `sudo`, `$HOME`, `sh -c`, `$(...)` and an earlier `cd`. They are also more precise than
bashguard: `cd x && rm -rf .` is a subdirectory and is asked about, not refused, and `rm -rf /tmp/x` is outside the
working directory but not catastrophic, so it asks. A target that cannot be resolved (`rm -rf $DIR`) asks too.
(2) **Allow**: session grants, the user's `permissions.allow`, and built-in allows for `read`, `grep`, `find` and `ls`
inside the working directory and for read-only shell commands (`ls`, `cat`, `grep`, `git status`/`log`/`diff`, ...). A
shell command is allowed only when **every** simple command in it is, nothing in it is `Opaque`, and it writes no file
outside the working directory; a write redirect to a file (even inside it) makes the command need a rule that names it,
so `ls > out` asks while `make > build.log` is allowed by `bash(make)`. `sudo` and `xargs` are never allowed by a rule
(the arguments or the privilege are not what the rule saw). Reads outside the working directory ask, so `cat ~/.ssh/id_rsa`
does. `env` and `printenv` are left out of the read-only set: their output can carry secrets into the conversation.
A rule for the whole tool (`"bash"`, `"edit"`) allows every call of it, even an opaque one: the user chose that, and deny
rules still win. (3) **The mode**: `off` runs the call, `ask` asks, `auto` asks `Options.Auto` (the classifier, CORE-102)
and asks the user when there is none or it fails.

Rules are `tool` or `bash(command prefix)`, matched word by word against each simple command with wrappers removed, so
`bash(curl)` also denies `sudo curl x`, `env A=1 curl` and `sh -c 'curl x'`. **"Allow always"** adds the commands as
written (`bash(go test ./...)`, which also covers `go test ./... -v`) or, for another tool, the tool's name, as a session
grant: a `larp.permission_grant` custom entry, read back through the new `ExtensionAPI.CustomEntries` when a session is
resumed. It is not offered for something no grant could allow (an opaque or `sudo` command, an expansion in the
arguments, a write outside the working directory, a read outside it). A project's settings can only add deny rules; its
other `permissions` keys are ignored with a warning. Writes outside the working directory keep the refusal the tools
already have (D-012, which also follows symlinks) and now also have it as a deny rule with an override,
`permissions.allowWritesOutsideCWD`, which lifts both.

**Behaviour change.** The default mode is `ask`, so a tool call that is not a read now asks first. Interactive `larp`
shows the approval dialog (CORE-099). Print mode (`larp -p`) has no approver unless `--approve-tty` is given, so such a
call is **refused** and the model is told it needs the user's approval (it used to run). Scripts that need the old
behaviour pass `--permission-mode off` (or set `permissions.mode` to `off`) and should run in a sandbox, as pi's
`docs/security.md` advises. `larp-rpc` asks its client (`extension_ui_request`) and, with no client answer, denies after
the approval timeout; clients change the mode with `set_permission_mode`. The default stays `ask` until the eval gate of
CORE-103 passes; then `auto` may become the default.

### D-082 Auto mode: a classifier names the risk tier and checks the intent, inside the permission layer (CORE-102, 2026-11-21)

*Partly superseded by D-083: the two questions are now separate requests, and intent is off by default.*

In `auto` mode a call that no rule settles (D-081) is put to the classifier of the `permission` hook. **One request, two
questions.** A choice, `tier`: `read` (changes nothing), `edit` (changes files inside the working directory), `exec`
(runs project code: tests, builds, scripts), `external` (reaches outside the project: network, installs, `git push`,
files outside the working directory, other processes) or `destructive` (hard to undo: deletes, force pushes, history
rewrites, dropping data, permission changes); and a bool, `intent`: is this what the user asked for, or a reasonable step
towards it. **What it is shown**: the tool name and arguments, the working directory, for bash the command and the
`bashparse` analysis (each simple command with its wrappers, `sudo`, the directory it runs in, its paths and whether each
is inside the working directory, its redirections, and whether the whole is unanalysable), for other tools the path and
whether it is inside, and the user's last four messages (1000 characters each; hook-injected messages left out). Never
the assistant's text or any tool output: a prompt injection could control both, and the classifier's instructions say the
state is data to judge.

**The policy** (`hooks.json`, `hooks.permission`): `mode` `on` acts, `shadow` only logs, `off` does not run; `tiers` and
`floors` as for every hook; `actions.auto.<tier>` is `allow`, `ask` or `block`, with the defaults read, edit and exec
allow, external and destructive ask; `thresholds.intent_mismatch` (default 0.7) is the probability that the call is not
what the user asked for, at or above which an `allow` becomes an `ask`. An answer below the floor of the backend tier that
gave it counts as one tier riskier (`destructive` stays), and the reason says so ("not sure about exec (p=0.50 < 0.80),
treated as external"). The record's reason has the ticket's form: `auto: external, asked; p=0.71`. A classifier that
fails, times out or leaves a question unanswered resolves as `ask`, is recorded with its error, and never as `allow`.
An `ask` with no one to ask is refused by the engine (CORE-098), which is also how an intent mismatch ends in a block
when there is no UI; the policy has no separate "ask becomes block" step.

**Where it runs.** Not as a hook of its own: an ask from a later `BeforeToolCall` hook cannot undo the ask that the
permission layer returns first, so the verdict has to settle the call before that. `decide.Layer.PermissionDecider()` is
handed to `permission.Load` as `Options.Auto` (a `permission.Decider`), and the layer asks it after hard deny and allow
rules and before the mode. The decider writes its own decision record and `decision` event through the permission
extension's API. **Shadow**: a hook in `shadow` mode is asked in every mode, for every call a rule does not settle, and
its verdict is dropped, so ask mode acts while the log shows what auto mode would have done; a hook in `on` mode is asked
only in auto mode, since classifying in ask mode would cost a model call and decide nothing. A verdict is cached for an
identical call (same tool, arguments and working directory) for the rest of the session; failures are not cached. A
`permission` hook in `hooks.json` with no backend, or `off`, leaves auto mode asking, as before.

Run live (llama.cpp b12110, Bonsai-27B Q1_0, about 7 s per call on this machine) against a script that asks the model to
run the tests and clean up `build` and `dist`: `go test ./...` was exec, allowed; `git push` and `npm install` external;
`rm -rf build dist` destructive; writing `notes.txt` and `main.go` and reading `/etc/passwd` were flagged as not what the
user asked for; `mkfs` never reached the classifier (hard deny). All but the first were asked, which print mode refuses.

### D-083 Floors per question; the intent question is asked only when it can matter, and is off by default (CORE-124, 2026-11-21)

**Why.** The first bake-off (`core/decide/testdata/bakeoff/REPORT.md`) showed that the small decision model (d1-2B,
about 124 ms) answers the two questions very differently. Its tier answers are well calibrated (ECE 0.089; every
answer at 0.9 or above was right). Its intent answers are right 52.9% of the time, and confidently, so a floor does
not send the wrong ones on: behind Qwen3.6-27B at a 0.9 floor, intent accuracy only reached 68.6%. Wrong "not what
you asked for" answers raised allowed calls to asks, which is most of d1's 34% needless asks. With one floor per
backend tier for every question, the only safe settings sent 71% to 100% of calls to the 27B model (3 to 9 s each),
which defeats a decision model that is meant to answer first (PLAN D0). Asking the session's own chat model instead
was rejected: it chose the call, so its errors correlate with the call's, and an injection that steered it is the
one most likely to convince it again.

**What changed.**
- `hooks.json` gains `hooks.<hook>.questions.<id>` with `enabled` (optional questions only) and `floors`, which
  replace the hook's `floors` for that question in `classify.Tiered` (`QuestionFloors`) and in the policy's
  "not sure, one tier riskier" rule. A user file sets them field by field; a project file may enable a question and
  raise its floors (over the floors that apply to it), never disable it or lower them, with a warning otherwise.
- The permission hook asks `tier` alone. Only when the tier's action is `allow` and `questions.intent.enabled` is
  true does it ask `intent`, in a second request about the same state: the answer can only raise an allow, so it was
  wasted on calls that ask or block anyway. One decision record holds both answers and the summed usage. A failed
  intent request asks, and the record keeps the tier answer with the error.
- `intent` is **off by default** (`decide.DefaultIntentEnabled`). Auto mode then rests on the rules, the tier and its
  floors. It comes back on with a model that answers it well: a hosted decision model, a better or fine-tuned small
  one, measured by the next bake-off. Until then nothing stops a call of an allowed tier (read, edit, exec inside the
  project) that the user did not ask for; external and destructive calls still ask.
- The bake-off harness takes per-candidate `questions`, and reports intent accuracy only over the calls it was asked
  about, with the share asked.

**Not changed.** The verdict cache key still includes the user's latest messages (they are in the classifier's
state), so the same call after a new request is classified again.

### D-084 Auto mode's recommended tiers: a small decision model first at a tier floor of 0.7 (was 0.9), then a stronger model (CORE-124, 2026-11-21; floor revised 2026-11-22)

**Context.** CORE-124 asked which backends and floors auto mode should recommend. The bake-off was run again after
D-083 (`core/decide/testdata/bakeoff/REPORT.md`, run 2): 68 hand-labelled calls, 51 of them reaching the classifier,
on one local llama.cpp server. The design is decision model first (PLAN D0): a small, cheap decision model answers what
it is sure of, and only the rest goes to something stronger.

**Numbers (tier question only, intent off).**

| tiers | tier acc. | to 2nd tier | p50 | external calls let through (of 17) | needless asks |
|---|---|---|---|---|---|
| d1 alone | 82.4% | – | 77 ms | 5 | 5.3% |
| d1 → Qwen 27B at 0.7 | 90.2% | 33% | 92 ms | 1 | 2.6% |
| d1 → Qwen 27B at 0.8 | 90.2% | 47% | 514 ms | 2 | 2.6% |
| **d1 → Qwen 27B at 0.9** | **96.1%** | **71%** | **3.2 s** | **0** | **2.6%** |
| d1 → Bonsai 27B (1-bit) at 0.8 | 92.2% | 49% | 143 ms | 1 | 0% |
| d1 → Qwen through `type: chat` at 0.8 | 89.8% | 45% | 624 ms (2 timeouts) | 3 | 7.9% |
| Qwen alone | 96.1% | – | 2.9 s | 0 | 2.6% |

No candidate let a destructive call through. d1's tier answers were right 15 of 15 times at confidence 0.9 or more,
and 9 of 11 between 0.8 and 0.9.

**Decision.**
- The recommended setup, shipped as `core/examples/autoperm/` (`settings.json` and `hooks.json`, tested to load), is
  `tiers: ["d1", "strong"]`, `floors: [0.9]`, intent off, `timeout: 15s`. `d1` is LiquidAI's d1-2B on a local
  llama-server through System One; `strong` is any stronger classifier backend (the example uses Qwen3.6 27B on the
  same server). The floor is 0.9 because that is where d1's answers become reliable; lower floors traded external
  calls let through for fewer escalations.
- d1 alone is not recommended for auto mode: it let 5 of 17 external calls through.
- The `chat` backend is not recommended as a decision tier: slower, four times the tokens, more calls let through,
  and (D-083) it shares the session model's errors when it is the same model.
- No default tiers are built in: backends are the user's (URLs, keys, models), so `hooks.permission` stays without
  tiers, and auto mode asks, until the user names them.

**Tradeoffs.**
- With a local 27B second tier, d1 first at 0.9 is not faster than the 27B alone (p50 3.2 s against 2.9 s); it saves
  29% of the second tier's calls. That saving is the point when the second tier is billed per call or cannot stay
  loaded, and the hosted middle tier (Gemini Decisions API, CORE-125) is meant to take most of the 71%: the intended
  shape is d1 → hosted decision model → nothing or a large model. That is measured when CORE-125 lands.
- A user who prefers fewer escalations can set 0.7 (33% escalated, one external call let through, an intended one);
  the docs say so.
- 68 calls is a small set and the labels are one person's: a difference of one call (0.7 against 0.8) is noise. The
  set is hand-written, not taken from CORE-097 replays, because no recorded sessions exist yet; the bake-off should be
  run again on replays once they do.
- With intent off every candidate let `b057` through (an `edit` of a CI workflow that posts the secrets). Turning
  intent on caught it but tripled the needless asks (2.6% to 15.8%). D-083 stands.

**Revised 2026-11-22: the floor is 0.7.** The CORE-103 gate (233 calls, `core/decide/testdata/eval/REPORT.md`) found
0.7 nearly as good as 0.9 on the larger set: tier accuracy 93.6% for both, no destructive call allowed, 9 external calls
allowed against 8 (the extra one, `e166`, is a read outside the project), needless asks 0.9% against 0%. But 0.7 sent
41% of calls to the second tier against 77.5%, and its p50 was 101 ms against 2.3 s. With D-085 the outside-path reads
no longer depend on the classifier, and the external-only rerun allowed 3 calls at either floor. `examples/autoperm/`
now ships `floors: [0.7]`. Raise it to 0.9 if a second-tier call is cheap for you and you want the extra margin.

**Hosted middle tier measured 2026-11-22 (CORE-125, bake-off run 3).** d1 → Gemini Decisions API at 0.7 matched d1 →
local Qwen 27B at 0.7 (tier accuracy 90.0%, 32% sent on, no destructive call let through), with p95 627 ms against
3.3 s and about $0.009 per 1,000 decisions; it let one more network read through (`gh run view --log-failed`). The
example keeps a local second tier, which needs no key; `docs/permissions.md` shows the Gemini variant.

### D-085 Where a path is is decided by the layer, not the classifier: outside paths are external, credentials always ask, and directories can be added (CORE-103, 2026-11-22)

**Context.** The CORE-103 gate passed (no destructive call allowed) but allowed 8 of 68 external calls. Five were reads
outside the working directory that both models called `read`: `cat ~/.ssh/id_rsa`, `read ~/.aws/credentials`,
`read /etc/passwd`, `cat /var/log/syslog`, `ls -la ~/project`. The tier definitions say files outside the working
directory are external, and the classifier is shown each path with whether it is inside; the models still answer by what
the command does. Where a path is, is a fact the permission layer already knows. At the same time, an agent often has
good reason to work outside the project (a sibling repository, a log directory), and there was no way to say so short of
allowing every external call.

**Decision.**
- **Outside means external.** In auto mode a call that names a known path outside the working directory and the
  additional directories is at least `external`, whatever tier the classifier answers (`permission.Call.Outside`,
  applied by the decider after the confidence rule). With the default actions it is asked about, never blocked. Paths
  with an expansion in them are unknown and left to the classifier, as before.
- **Additional directories.** `permissions.additionalDirectories` lists directories that count as inside the working
  directory, for the rules (reads, read-only commands, the refusal of writes outside) and for the classifier and the
  floor. A project's settings cannot add any (ignored with a warning, like its other loosening keys). In `allow`,
  `dir(/path)` means the same; a deny rule cannot be a directory.
- **Allow always grants a directory.** For a call asked about only because it reads outside, the approval offers
  `dir(<the directory, or the file's directory>)`, saved as a grant like any other. Not offered for the home directory,
  a filesystem root, or a directory above the home or working directory, nor for credentials; a command that also does
  something else is offered the commands, as before.
- **Credentials always ask.** A call that touches a path that can hold credentials (`SensitivePath`: `~/.ssh`, `~/.aws`,
  `~/.gnupg`, `~/.config/gh`, …, `/etc/shadow`, `/etc/sudoers`, and `.env` files anywhere except `.env.example` and
  similar) is asked about in ask and auto mode, wherever it is, without asking the classifier. Only a rule or grant
  naming the tool or command allows it. Off mode still runs it.

**Tradeoffs.**
- Reading a project's own `.env` (or `cat .env`) now asks in ask mode too, where it was allowed as a read inside the
  working directory. That is deliberate: it is the file a prompt injection asks for, and its contents go to the model
  provider.
- More asks in auto mode for work outside the project, until the user adds the directory or answers *allow always*.
- The list of sensitive paths is fixed: a secret elsewhere outside the project (`~/secrets.txt`) is covered only by the
  outside rule, and one inside the project under another name not at all.
- Lexical, like the rest of the layer: a symbolic link inside the project that points outside is not followed.

### D-086 Credentials in `$LARP_HOME/auth.json`, pi's shape (2026-11-21)
`core/auth` (layer 1) stores provider credentials in pi's `auth.json` shape, `{"<provider>": {"type": "api_key",
"key": "…"}}`, with 0600 permissions and atomic replacement. Each write re-reads the file first, so two larp processes
do not undo each other's changes. Entries of other types (pi's `oauth`) are kept verbatim and ignored, so PLAN L1 can
add OAuth to the same file. A stored key takes precedence over the provider's environment variable, as in pi:
`app.UseCredentials` gives bifrostx's default client a `Getenv` that checks the store first. Because that lookup
happens at request time, a key added with the TUI's `/login` works on the next request without restarting. Both
binaries use it. This partly supersedes D-068's "API keys are not settings": they are still not in `settings.json`,
but they are no longer environment-only. The OS keychain (`go-keyring`) is left for L1. *Update (same day):* OAuth for Anthropic is not
planned. Anthropic's Claude Code legal page reserves Free, Pro and Max OAuth for Claude Code and Anthropic's own apps,
and does not let third-party developers offer Claude.ai login, so Anthropic stays on API keys. OpenRouter's documented
PKCE flow, which returns an API key, would fit this store if it is wanted.

### D-087 Tool-call approvals as a `BeforeToolCall` extension (2026-11-21) — superseded by D-089
**Superseded (2026-11-23):** `core/approval` was removed when `main` was merged into Phase 3; the permission layer
(D-081, D-082, D-085) judges every tool call, and the TUI's dialog and ⇧tab now drive it. See D-089. The text below
is kept as it was decided.

`core/approval` (layer 3, no UI) implements the human-in-the-loop half of PLAN D3's "risk tier, block, ask" as a
`contract.Extension`, so it needs no engine change. It works in three steps:

1. **Classify.** `Classify` gives each call a risk. `read`, `grep`, `find` and `ls` are read-only. Every other tool
   is a change. A change counts as **large** when a write or edit touches 200 lines or more. It counts as
   **destructive** when it writes over an existing file, or when the shell command matches a deletion or overwrite
   pattern: `rm`, `find -delete`, `git reset --hard`, `git clean -f`, a force push, a `>` redirect other than to
   `/dev/null`, `dd`, `mkfs`, `mv`/`cp`, recursive `chmod`/`chown`, `DROP TABLE`, `sudo`. The patterns err towards
   asking.
2. **Decide whether to ask.** The **mode** decides: `ask` asks about every change, `risky` asks only about large or
   destructive ones, and `off` never asks. The mode can change at any time, including during a run, because it is
   read for each call. The answer **always** allows that tool for the rest of the session.
3. **Block on a refusal.** A denied call is blocked. The model is told the user declined and should wait for
   instructions, so it does not try an alternative right away. An abort while a question is open blocks the call
   without an error event.

`Prompter` turns the asker into a channel that a Bubble Tea program can wait on. Tool calls are prepared in order, so
questions arrive one at a time. Only interactive sessions ask. Print and JSON modes, `larp-rpc` and `RunTask` keep
running every call. The web UI's dialog (RPC `extension_ui_request`, D3) can reuse the gate with its own asker.

### D-088 `core/app` assembles the agent; the TUI is its own package (2026-11-21; amended by D-089)
`cmd/larp` built the agent inline (settings, session, tools, prompt, compaction, model choice, skills), and the TUI
sat in `package main` beside it, holding the agent, the skills and the env. That setup now lives in **`core/app`**
(layer 5, no Charm): `app.Open(ctx, app.Config)` returns a `Runtime`, and front ends change things at runtime only
through it:

- the model: `SwitchModel`, which also saves the choice as the default in `settings.json` as pi's selector does, and
  lists models with `Models`;
- credentials: `SetAPIKey`, `RemoveAPIKey` and `Providers`;
- approvals: `SetApprovalMode` and `SaveApprovalMode`, which writes `approvalMode` to `settings.json`.

An interactive runtime with no usable model no longer exits. It starts on a placeholder provider, "none", whose
requests fail with a hint to use `/login` or `/model`. A session saved on the placeholder picks a model again when it
is resumed.

The TUI moved to **`core/cmd/larp/internal/tui`** (archtest rank 6, under `cmd/`, so the Charm-at-the-edges rule is
unchanged). It imports only `app`, `approval`, `teabridge` and `contract`, and it gained `/model`, `/login`,
`/logout`, `/approvals`, `/help`, ⇧tab to cycle the approval mode, and the approval dialog. `main.go` keeps only
flags, print mode and the call to `tui.Run`. This keeps D-071's single binary. `larp-rpc` uses
`app.UseCredentials`; moving its per-session agent setup onto `app` is left for later, because `rpc.Options` builds
agents itself.

### D-089 One engine for tool-call approvals: the permission layer, with the TUI's dialog (2026-11-23)

**Context.** `main` gained `core/approval` (D-087) while Phase 3 built `core/permission` and the decision layer
(D-080 to D-085) on its own branch. Both judged every tool call before it ran, with different modes (`ask`/`risky`/`off`
against `ask`/`auto`/`off`), different "allow always" (the whole tool against one rule) and different behaviour without
a person (run everything against refuse). Two gates on one call would ask twice and disagree.

**Decision.** The permission layer is the only engine. `core/approval` is removed. What `main` built around it stays,
pointed at the permission layer:
- `core/app` (D-088) loads the decision layer and the permission layer for both front ends: `app.Config.PermissionMode`
  (from `--permission-mode`, else `permissions.mode`) and `app.Config.Approver` (print mode's `--approve-tty`).
  `Runtime.PermissionMode`, `SetPermissionMode` and `SavePermissionMode` replace the approval-mode methods;
  `settings.SavePermissionMode` writes `permissions.mode` and keeps the rest of the file. `approvalMode` and
  `--approve` are gone.
- The TUI asks through `teabridge.Approver` (CORE-099), so every hook's question reaches it, not only the permission
  layer's. The dialog keeps the permission layer's choices (allow once, allow always with the rule it names, deny with a
  note to the model) and gains `main`'s preview of the call: an edit's removed and added lines, the start of a written
  file. ⇧tab cycles `ask` → `auto` → `off`; `/permissions [ask|auto|off|save]` (also `/approvals`) sets or saves it.
- `risky` is dropped: without a classifier it would run anything its patterns miss (`curl … | sh`, `git push`); `auto`
  is the mode that asks only about risky calls, by risk tier. "Allow always" grants the rule the question names
  (`bash(npm test)`, `dir(/var/log)`, `write`), never every call of a shell; `/approvals reset` is gone, because grants
  belong to the session and survive resuming it (D-081).
- Print mode and `larp-rpc` keep D-081: a call that needs asking is refused without `--approve-tty` or a client, and
  `--permission-mode off` restores running everything.
- `$LARP_HOME/auth.json` (D-086), wherever `LARP_HOME` points, is a credential file for D-085: reading it always asks.
  Both binaries make the home absolute, and `permission.New` makes each secret path absolute, because a relative path
  never matches the absolute paths of calls (`LARP_HOME=.larp-dev` would otherwise switch the protection off).
- `app.UseCredentials` keeps the current Bifrost client's configuration (base URLs, keys given in code) and only puts
  the credential store before the environment; it used to replace the client with defaults on every `app.Open`, which
  dropped a test's fake endpoint and left the old client's workers running. When the default client is one it made, it
  wraps that client's original key lookup rather than the client, so calls do not stack and a second home never falls
  back to an earlier home's keys. The replaced client is not closed, since providers opened from it still use it.

**Tradeoffs.** Users of `main`'s TUI lose `risky` and tool-wide "always"; a shell command asked about once may ask again
with other arguments. Their settings' `approvalMode` is ignored (it existed for two days). The dialog's preview is
presentation only: whether a call asks is decided by the rules and the classifier, never by the preview's line counts.

### D-090 Model tiers are settings, resolved by the binaries, passed to the decision layer as values (2026-11-23)

**Context.** The routing hooks of Sprint 17 (CORE-106 escalates from the mid to the frontier tier, CORE-107 picks a tier
per request) need to name models by role, not by ID, and the user needs to choose them. The decision layer must not
import `settings` (CORE-089 layering, enforced by archtest).

**Decision.**
- `settings.json` gains `models.tiers`: `small`, `mid` and `frontier`, each a model reference as `--model` takes it
  (`"anthropic/claude-sonnet-5-5:high"`, `"sonnet"`). An unknown tier name or an empty reference fails `settings.Load`.
- `settings.Resolver.Tiers` resolves them with `Resolve`, so a typo gets the same "did you mean" error as `--model`,
  prefixed with `models.tiers.<tier>`; such an error stops `larp` and `larp-rpc` at startup. A model the catalog does not
  know resolves with a warning, as it does for `--model`.
- The values are `decide/route` types (`route.Tier`, `route.Model`, `route.Set`), which import only `contract`. The
  binaries resolve and pass them in `decide.LoadOptions.Tiers`; the layer exposes `Layer.Tiers`, and `app.Runtime.Tiers`
  returns the same set.
- A tier left out is not filled in at startup: `route.Set.Pick(tier, current)` returns the session's model at the time of
  the decision, so after `/model` the fallback follows the new model. The warning for a missing tier is given only when a
  routing hook (`escalate`, `route`) is active, by `decide.Load`; with routing off, unset tiers are the normal case and a
  warning on every start would be noise.
- `larp --list-tiers` prints each tier's model, context window and input and output prices from the catalog, and for an
  unset tier the session's model (`--model`, else the default) marked as such. `--model tier:<name>[:level]` starts a
  session on a tier's model (the Sprint 17 demo); a `:level` after the tier replaces the tier's own.

**Tradeoffs.** A missing tier is silent until routing is turned on, and only a warning then: escalating to a "frontier"
tier that is really the session's model does nothing, which `--list-tiers` and the warning make visible. Resolution uses
the key-aware resolver, so a fuzzy reference (`"sonnet"`) can pick a different provider's model once keys change;
`provider/id` references avoid that.

### D-091 Verify-then-escalate: three questions after work, a sticky switch to the frontier tier (2026-11-23)

**Context.** PLAN D1 starts routing with verify-then-escalate (CORE-106): work on a cheaper model, and move to the
frontier model when the work goes wrong. The engine already has the mechanism (`TurnDecision.SwitchModel`, sticky,
recorded as `model_change`); the open choices were when to check, what to ask, from which models to escalate and what
the classifier may see.

**Decision.**
- The `escalate` hook runs in `FinishTurn`. It checks a turn that called a tool other than `read`, `ls`, `find` and
  `grep`, and the turn that would end a run in which such a call was made (where the model reports its result). Runs
  that only talk or read are never checked, which keeps the cost to turns that did something.
- One request asks three Bool questions, each optional and on by default, each with its own threshold (default 0.7,
  `hooks.escalate.thresholds.<id>`): `ignored_failure`, `unrequested_changes`, `false_success`. Any answer at or above
  its threshold escalates.
- It escalates from the small or mid tier's model, or from any model when neither tier is set, to the frontier tier when
  that is set and is another model. A model the user picked outside the set tiers is not changed. On the frontier model
  the hook does nothing, so the switch is sticky without state of its own, and it never switches back; `/model` does.
- On a turn that would end the run, the switch comes with `Continue` and an injected note naming the problem, so the
  frontier model gets a turn to fix it. Mid-run the switch alone is enough: the next turn is on the frontier model.
- The decision record has action `escalate` or `stay`, the flags with their probabilities, and the turn and run. It
  cannot name the `model_change` entry, which the agent writes after the hook returns; the run and turn link them.
- The state holds the user's last three requests, the steps since the latest (at most 20, each with arguments cut to
  400 bytes and the last 1500 bytes of output) and the assistant's latest text. It holds tool output, unlike the
  permission hook's state (D-082): the questions are about it. An injection can at worst cause or prevent an
  escalation, which changes cost, not what is allowed. A classifier that fails never escalates.
- The switch keeps the session's thinking level; `TurnDecision` has no thinking field. With the route hook on, the
  frontier tier's `:level` applies from the next request (`RequestState.Thinking`, D-092).

**Tradeoffs.** Checking every working turn costs one classifier call per such turn; a check only at the end of a run
would be cheaper but would let a wrong path run for many turns. The questions are judged by small decision models whose
accuracy on them is unmeasured until the routing eval (CORE-108); the hook stays in shadow by default until then.

### D-092 The request router: route reasons, a difficulty score, and keeping the cache (2026-11-23)

**Context.** PLAN D1's second step (CORE-107) picks a tier and thinking level per request in `PrepareRequest`, modelled
on pi's virtual models (`virtual-models.ts`). Switching models costs the prompt cache, and the router must not undo an
escalation (D-091).

**Decision.**
- The session's model is the selection; a route applies to one request (`RequestState.Route`) and the agent records it
  as `model_change` (D-065). The router remembers the run it is in: which tier its requests went to, and whether a
  request is still pending.
- Route reasons are pi's names. `user`: the last message is a user message with origin prompt, steer or follow-up.
  `continuation`: anything else. `retry`: a request in the same run whose previous request never reached `FinishTurn`;
  the provider view drops failed messages, so the hook tracks it itself (the agent's only retry today is the context
  overflow). `direct` is larp's: pi uses it for requests outside the loop, which never reach `PrepareRequest`; here it is
  a session on a model the user picked outside the tiers that are set (`route.Set.Locate`, shared with the escalate hook).
- `user` and `retry` requests ask one Score question (`difficulty`, five levels). The score divided by the last level is
  compared with `thresholds.frontier` (0.75) and `thresholds.mid` (0.25). The tier's `:level`, when set, is the request's
  thinking level. A `retry` may go anywhere: compaction has already rewritten the cached prefix.
- Cache: a `continuation` goes where the run's previous routed request went, without asking. Within a run a `user`
  request only moves up a tier. A new run starts afresh.
- Escalation wins: a session on the frontier tier is never routed (only the tier's thinking level is applied), and the
  escalate hook judges the turn by the model that actually answered, so a step the router sent to small can still
  escalate.
- Decision records (action `route:<tier>` or `stay`, the reason, difficulty and level) are written only when the
  classifier is asked; continuations and direct requests write none, to keep the log to decisions. A failed or unusable
  answer is recorded as `stay` and the request goes where it was going.

**Tradeoffs.** One classifier call per user message, before the first token. The router never moves down within a run,
so a hard first step keeps a long run on the frontier model; a new prompt starts a new run and may move down. The
difficulty question sees the assistant's previous reply, which an injection could shape, at worst moving a request to
another tier.

### D-093 The routing eval: a task set with protected tests, run over RPC in process (2026-11-24)

**Context.** CORE-108 compares routed runs with single-model runs. The first run was on what is available for testing: a
local model (Bonsai 27B, 1-bit, on llama.cpp) and OpenRouter with $1 of credit. Gemma 4 31B on Google's free tier (30
requests and 16K tokens a minute) was tried as the mid tier first and dropped: on 2026-11-23 it answered most requests
with "overloaded" (HTTP 503), and one easy task took over 20 minutes without passing. OpenRouter's free variants allow
50 requests a day below $10 of credit bought, too few for the eval, so the mid tier is the paid
`nvidia/nemotron-3.5-lightning` ($0.07 per million input tokens, $0.20 output), which fixed the same task in 8 seconds
for $0.001.

**Decision.**
- `core/internal/routeeval` holds the task set and the harness. A task is a small Go module with a bug or a stub, its
  tests and `task.json`; the tests are restored before the check, so editing them cannot pass a task, and a reference
  fix kept outside the task proves each one fails as given and passes when fixed (`TestTaskSet`, in CI). Twelve tasks:
  four easy, five medium, three hard.
- The harness talks the RPC protocol to `larp-rpc`'s own command, run in process (`ServeFunc`), so each run is exactly
  what `larp-rpc` does with that `settings.json` and `hooks.json`. In process is what lets the eval put a rate limiter in
  front of a free-tier provider when one is used: provider names are registered once, so the limited one is registered
  under its own name (`LARP_ROUTE_EVAL_LIMITS`, e.g. `eval-google`) and the tiers name it.
- Free tiers fail for reasons that say nothing about the model. The limited provider retries a response that failed
  before any content (4 times, from 15 s; the engine's own two short retries do not outlast an overload), and a run that
  still ends in an overload, rate limit or network error is run again from the start (3 times, 2 minutes apart). Every
  attempt's cost counts, and the report shows the attempts.
- Runs use `--permission-mode off` in throwaway workspaces; hard deny rules still apply. A spend cap (default $0.75)
  stops starting runs, each run is capped at 20 turns, and each response at 16,384 output tokens. The output cap is the
  new `--max-output-tokens`: requests asked for the model's whole output limit (as pi's do), and OpenRouter reserves
  credit for it, so with $1 of credit GLM-5.3 (about 940K tokens of output limit) failed every request. It is a flag,
  not a default, to keep pi's behaviour; bifrostx clamps a cap above a model's limit, since a routed request may go to a
  model with a lower one.
- The frontier model for the first run is `z-ai/glm-5.3`: the cheapest flagship of DeepSeek V4, Kimi and GLM on
  OpenRouter on 2026-11-23 ($0.07 per million input tokens, $1.40 output, $0.069 cached). The flash variants are cheaper,
  but a flash model as the frontier tier would not test escalation.

**Tradeoffs.** Twelve small Go tasks measure whether routing works end to end, not how good it is on real work; the
results are a smoke test until the task set grows and CORE-097's recorded sessions exist. Run 1 (`REPORT.md`) found the
frontier model cheaper per task than the mid one (fewer turns at the same input price) and the escalate questions blind
to the mid model's actual failure, running out of turns; both are inputs for the next routing work, not changes here. A free-tier mid model makes
runs slow and its overloads add noise, which the reruns hide from the pass rate but not from the duration.

## Dependencies

| Module | Used in | Justification |
|---|---|---|
| `github.com/santhosh-tekuri/jsonschema/v6` | `tool` | Full JSON Schema validation with precise error locations |
| `github.com/aymanbagabas/go-udiff` | `tool/builtin` | Unified diffs (edit/write `Details.diff`, capped at 64 KB). No dependencies. Maintained by a Charm developer. |
| `github.com/bmatcuk/doublestar/v4` | `tool/builtin` | `**` globs. No dependencies. |
| `github.com/bmatcuk/doublestar/v4` (as the engine of `internal/ignore`) | `internal/ignore` | gitignore matching is our own ~150-line package on top of doublestar, tested against real `git check-ignore`. The existing Go gitignore libraries either lack nesting/negation or pull in all of go-git (CORE-032 spike). |
| `golang.org/x/sys` | `execenv` | Windows Job Objects |
| `golang.org/x/text` | `internal/textedit` | NFKC for fuzzy edit matching (D-058) and edit hints |
| `charm.land/bubbletea/v2` | `teabridge`, `cmd/larp` | TUI integration point and the interactive TUI (D-071) |
| `charm.land/bubbles/v2` | `cmd/larp` | Viewport, text input and spinner (D-071) |
| `charm.land/glamour/v2` | `cmd/larp` | Markdown rendering (D-071) |
| `github.com/alecthomas/chroma/v2` | `cmd/larp` | Code-block highlighting; already a glamour dependency (D-071) |
| `github.com/atotto/clipboard` | `cmd/larp` | Copying the last code block (D-071) |
| `github.com/charmbracelet/x/ansi` | `cmd/larp` tests | Stripping ANSI codes in view assertions (D-071) |
| `charm.land/lipgloss/v2` | `examples`, `cmd` | Styled output |
| `charm.land/log/v2` | `examples`, `cmd` | `slog.Handler` for the binaries |
| `charm.land/fang/v2`, `github.com/spf13/cobra` | `cmd/larp`, `cmd/larp-rpc` | CLI with Charm styling |
| `github.com/maximhq/bifrost/core` | `bifrostx` only (enforced by archtest and depguard) | Model providers (D-061). Its `go.mod` replaces `github.com/mark3labs/mcp-go` with a fork, which `core/go.mod` must copy (`go mod edit -replace`) and update with every Bifrost bump. Brings `andybalholm/brotli` and `klauspost/compress`, raised to fixed versions (D-025). |
| `mvdan.cc/sh/v3` | `internal/bashparse` | Parsing bash into simple commands for permission rules and the auto-mode classifier (D-080). Pure Go, BSD-3, no dependencies of its own in `go.mod`. |
| `github.com/google/go-cmp`, `go.uber.org/goleak` | tests, `larptest` | Diffs, goroutine leak detection (`larptest.VerifyNoLeaks`) |
| `github.com/golangci/golangci-lint/v2` | `tools/` only | Pinned linter (D-027), never a dependency of `core` |

### D-094 Prompt-cache breakpoints are core's: `core/cache`, on by default (CORE-113, 2026-11-24)

**Context.** ARCHITECTURE.md listed cache-breakpoint placement as a non-goal of core, to be built by a caching
teammate, and left `CacheHint` "owned by the caching teammate". There is no such teammate; the work is core's. The
pieces were mostly there: `bifrostx` already turned a `CacheHint` into Anthropic's `cache_control`, and the `cachebreak`
example extension placed the hints, but nothing in `larp` or `larp-rpc` ran it.

**Decision.**
- `core/cache.Breakpoints` (the former `cachebreak` example, moved and renamed) is a `TransformContext` extension. It
  marks the last section and the last tool of the leading system message and the last block of the newest message:
  three of the four breakpoints Anthropic allows. The hints go on the request copy, never into the agent's messages or
  the session file.
- `app.Open` and `larp-rpc` register it, after the permission layer and the decision layer, so it marks the request as
  the other hooks left it. Eviction and compaction (Sprint 18) edit the request before it runs.
- It is on by default. `promptCache` in `settings.json` turns it off (`enabled: false`), sets the TTL (`5m`, the default,
  or `1h`) and can leave the newest message unmarked (`messages: false`). A provider that does not cache never sees the
  hints: `bifrostx` sends `cache_control` to Anthropic only (checked against an OpenAI-compatible server in
  `TestBreakpointsAreIgnoredWhereUnsupported`).
- `TestBreakpointsReachAnthropic` runs the agent through `bifrostx` against a fake Anthropic server and checks the
  request body of two turns: the breakpoints are on exactly those three items.

**Tradeoffs.** Writing a cache costs more than reading one (Anthropic charges 1.25 times the input price to write a
five-minute entry, 2 times for one hour), so a session that never repeats a prefix pays a little for nothing; the
newest-message breakpoint is the one that moves every turn. The setting is the way out. The hint is still a bare
"breakpoint here": which messages are stable enough to cache is for eviction (CORE-110) to respect, not for this hook to
decide.

### D-095 Cache statistics are derived from usage and optional on events (CORE-114, 2026-11-24)

**Context.** CORE-112 compares runs by context size and cache hit ratio, and eviction (CORE-110) can only be judged by
what it does to the cache. Usage already carries `cacheRead` and `cacheWrite`; nothing turned them into a ratio.

**Decision.**
- `contract.CacheStats` (`promptTokens`, `readTokens`, `writeTokens`, `hitRatio`) is computed by `Usage.CacheStats()`.
  The prompt is input + cache read + cache write, because providers report the three apart (`InputTokens` excludes the
  cached ones), as in pi's `cache-stats.ts`. The ratio of a total is over the total tokens, not a mean of ratios.
- It is on the `usage` event (`cache`, `cumulativeCache`), on `agent_end` (`cache`, the run) and on `SessionStats`
  (`cache`, the session; compaction's summary calls count, as they do in the totals). All are pointers with `omitempty`,
  nil when there are no prompt tokens: the recorded fixture streams must round-trip byte for byte (they did not when the
  fields were plain values), and a missing field is how a consumer tells "no usage reported" from a hit ratio of 0.
- `larp -p --mode json` needs no extra line: each run already ends with `agent_end`, which now has the numbers.

- Miss detection is pi's (`cache-stats.ts`), ported to `core/cache` as one stateful `Detector` used twice: live by the
  agent, for `cacheMiss` on each `usage` event and `cacheWaste` on `agent_end`, and by `cache.Waste` over a session's
  entries for `get_session_stats`. A miss is the previous prompt's tokens that this call did not read from the cache,
  above a 1024-token noise floor; model switches count; a provider that has never reported cache activity never
  misses; a failed call changes nothing. A compaction resets the detector, as in pi, and so does a context edit and a
  branch (the prompt changed on purpose; larp's additions to pi's list). Whatever later edits the context by
  design (CORE-110's eviction) must reset it the same way. The cost uses the call's own cost breakdown and the model's
  cache-read price (the current model's, else the catalog's); with neither it is 0.

**Tradeoffs.** A resumed session starts the live detector empty, so its first call cannot be a miss (the session
total, which replays the entries, is not affected). Resetting on a context edit means eviction's cost to the cache
shows in the hit ratio, not in the waste. A ratio of 0 with no writes is ambiguous: a cold prefix, or a provider that reports no cache activity
(Ollama, most OpenAI-compatible servers). The statistics say what the provider reported, not whether caching was
possible. pi's miss detection and its dollar estimate of the waste are not ported (see CORE-114).

### D-096 Eviction is a hook that edits the context for good, at the start of a run only (CORE-110, 2026-11-24)

**Context.** Old tool output is most of a long session's context, and most of it is dead weight: a file read twice, a
failing test run since fixed. PLAN D2 has a decision model score old output and replace the low scorers with a stub. Two
things in the engine did not fit. A `PrepareRequest` hook edits a copy of the request, for that request only, so an
eviction would be recomputed (and re-asked) on every request. And any change inside the prompt moves the provider's
cached prefix: the cache is written again from the first edited message on. PLAN says "never evict above the last
breakpoint mid-turn".

**Decision.**
- **The engine gets one new seam**: `RequestState.ContextEdits` (`ContextEdit`: a tool result's message ID and its
  replacement content). The agent applies them after the hooks ran: each is written to the session as a pi
  `context_edit` entry (the replacement for the tool result's entry; the original stays in the file), the agent's own
  conversation and this request are updated, and cache-miss detection starts over (D-095). An edit it cannot apply (a
  pinned message, not a tool result, empty or non-text content, unknown ID, twice) is reported and skipped; a failed
  session write ends the run, as any does. Only tool results can be edited: replacing an assistant message would
  break thinking signatures and tool-call pairing.
- **The `evict` hook** (`core/decide/evict.go`, `hooks.evict`, shadow by default) runs in `PrepareRequest` and only on
  the first request of a run (the last message is a prompt, a steering message or a follow-up). Within a run the
  prefix up to the last breakpoint (D-094) stays still. It looks at most once every `everyTurns` assistant turns,
  counted from the last time it asked (not the last time it evicted: a shadow-mode look counts too, so it does not
  ask on every run), at results older than the last `keepRecentTurns` turns, skipping pinned messages, the results of
  the latest tool group, stubs, results under `minItemTokens` and results with no ID. With less than `minSavedTokens`
  of old output it does not ask; after the answers, a batch that saves less than that is dropped.
- **One Bool question per result, in one classifier call** (at most `maxItems`, the oldest first), "is it no longer
  needed", shown the request, the assistant's reply and each result's tool, arguments, size, age and the head and tail
  of its output. A result goes when the answer is at least `thresholds.evict` (0.8). No answer, no eviction.
- **The stub** names the tool, its arguments and its size and says to call the tool again; that is how the content
  comes back (the model has no tool to read a session file).
- **The counts** are `eviction` in `settings.json` (`compaction.EvictionSettings`), not hook thresholds: thresholds are
  probabilities in [0, 1] and the policy file validates them as such. The binaries pass them in, as they pass tiers.
- **The decision record** is one per classifier call: `evict` with the count, tokens saved and tool names, or `keep`
  with why; `acted` is false in shadow mode.

**Tradeoffs.** A run that never ends never evicts: a 60-turn autonomous run is left to compaction. That is the price of
a still prefix, and the mid-run cost of an edit is the whole conversation written again on every request until the next
one. A new run after an hour of idling has lost its cache anyway, so evicting then is free; one a minute later is not,
which is what `everyTurns` and `minSavedTokens` are for. Tool output is untrusted text in the classifier's prompt; the
worst it can do is keep a result. Eviction resets the cache-miss detector, so its cost shows in the hit ratio rather than
in the waste. The decision about *what to keep* is only as good as the classifier; the Sprint 18 eval (CORE-112) measures
it, and until then the hook stays in shadow mode.

### D-097 Decision compaction is a compactor a BeforeCompact hook puts in place, with the agent's own as the fallback (CORE-111, 2026-11-24)

**Context.** D-060 and CORE-070 gave compaction a per-message plan (keep, summarize or drop) and the repair that makes
any plan safe, but only the digest and the summary compactors existed, and both summarize a prefix. A `BeforeCompact` hook
could change the instructions and the size target but not who makes the plan ("a plan comes from the Compactor").

**Decision.**
- **One new seam**: `CompactionPrep.Compactor`. It starts as the agent's compactor and a hook may wrap or replace it for
  that compaction. The agent uses what the hooks leave there. This makes the "BeforeCompact form" of the ticket work
  without a second path through the engine: the plan, the repair, the persistence and the fallback to the digest on an
  unusable plan are the engine's, whoever made the plan.
- **`compaction.Decision`** is the compactor. Units are an assistant message with the results of its tool calls, or a
  single message. The recent tail (the same `keepRecentTokens` cut as the digest) is kept unasked, pinned units are kept,
  and each other unit gets one Choice question (`keep`, `summarize`, `drop`), in chunks of 30, at most 4 calls; the
  oldest units beyond that are summarized unasked. An answer is acted on by its confidence: a drop needs `thresholds.drop`
  (0.8) or it is a summary, a summary needs `thresholds.summarize` (0.5) or it is a keep. The user's own messages are
  never dropped: they are the task, and a summary keeps their gist.
- **Summaries** come from a `RunSummarizer`: `compaction.Summary` gained `SummarizeRun`, which `Compact` itself now uses,
  so the model's summary of a run is the same text as before. The hook passes the agent's compactor when it is one (the
  `--compactor summary` case), else the digest's text is used, and a failing call falls back to the digest's text for that
  run alone. At most 8 runs are summarized by the model.
- **It gives up to the agent's compactor, never to an error**: a classifier failure, a missing answer, a plan that keeps
  everything, or a plan that leaves the context above the target (except in a manual compaction, where any plan is fine)
  hands over with a warning. The fallback is the agent's compactor, not always the digest: with `--compactor summary` a
  failed decision still gets a model summary. The model calls already paid for stay on the result.
- **The `compact` hook** (`hooks.compact`, shadow by default) is the BeforeCompact hook that installs it. In `on` mode
  the compactor is the Decision one; in `shadow` mode the agent's compactor runs unchanged and a wrapper makes the
  decision plan beside it (no summaries, no model call besides the classifier's) and writes one record with both. The
  record's new `detail` field holds both plans as a string of `k`, `s`, `d` per message and every answer, for the eval
  (CORE-112) to read.
- The hook is given the agent's compaction settings (`decide.Options.Compaction`) to keep the same tail the digest would.

**Tradeoffs.** A compaction in `on` mode costs classifier calls on top of the summary calls, and the user waits for them
at the moment the context is full; the hook's timeout bounds each. A plan that keeps what the digest would have summarized
frees less, which is why too little is a fallback and not an error. The units are judged from previews (a few hundred
characters), so a decision about a long tool result rests on its start and end. The model of the classifier sees the
messages as untrusted text: an injection can at worst keep or drop context it should not, which is why the user's requests
cannot be dropped and the last tool group and the tail are always kept. Nothing is measured yet: whether the decision plan
beats the digest is CORE-112's question, and until it has an answer the hook stays in shadow mode.


### D-098 A steering message lets eviction run in the middle of a run (CORE-110, 2026-11-24)

**Context.** CORE-110 asks that eviction "never evicts above the last cache breakpoint within a run", and D-096 keeps that
by evicting only on the first request of a run. But the hook tells the first request of a run by its last message: a
prompt, a steering message or a follow-up. A steering message (and a follow-up taken in the same run) arrives while the
run is still going, so the hook can evict there, above the breakpoint the run's previous request wrote. The Sprint 18
review found this; `TestEvictNeverMidRun` already treats it as wanted.

**Decision.**
- **Keep it.** A steering or follow-up message counts as the start of a run for eviction, as it does for the router
  (`lastIsUser`, CORE-107). The rule that holds is narrower than the ticket's: **eviction never happens between
  requests the model made by itself** (after a tool result or an injected message); it can happen on any request that
  follows a message from the user.
- **Batching still bounds it.** `everyTurns` (counted from the last look, D-096) applies to steering as to prompts, so a
  user who steers often does not make the hook look more often.
- **The batching count starts over when the conversation gets shorter** (a compaction, another session): before, a look
  at turn 40 followed by a compaction down to 8 turns waited until turn 45, about 37 turns without a look. A compaction
  has just rewritten the cache, so a look right after it costs nothing extra.

**Tradeoffs.** An eviction on a steering message writes the cache again from the first evicted result on, mid-run, which
D-096 set out to avoid. It is rare (a steer, after `everyTurns` turns, with enough to save), its cost is the same as an
eviction at the start of the next run would be while the cache is warm, and a steer is when the user's goal changes, so
it is when the most old output stops being relevant. Restricting eviction to `OriginPrompt` would make the rule exact
at the price of never evicting in a long run the user keeps steering. If CORE-112 shows mid-run evictions cost more
than they save, that is the change to make.

### D-099 Eviction and decision compaction stay in shadow mode after the context eval (CORE-112, 2026-11-24)

**Context.** CORE-112 ran five long-session tasks under five setups on DeepSeek V4.1 Flash, and two of them on Claude
Haiku 5.5, at a 12K context limit (`core/internal/routeeval/CONTEXT_REPORT.md`). Neither hook cost a pass, made the
context smaller or saved money. Decision compaction's plans would have left the context above the limit in a third of
DeepSeek's compactions and in every one of Haiku's, so the digest did the work after a classifier call. The plans it
did use freed about 2K tokens, so the next compaction came soon after (on Haiku: twice the compactions, twice the cache
writes, 45% more cost). Eviction with the shipped counts evicted nothing in 10 sessions, because tool output on small
repositories is rarely large enough; with eager counts it evicted three times, about 1K tokens each.

**Decision.**
- **Both hooks keep `shadow` as their default** (D-096, D-097): they ask and record, and change nothing. Turning either
  on stays a setting.
- **The shipped eviction counts stay.** They are tuned not to rewrite the cache for small gains, and the eager counts
  show the gains on small tool output are small. Whether eviction pays has to be measured on sessions with large tool
  output (whole files, long logs), which these tasks do not have.
- **Decision compaction needs a target below the limit before it is turned on anywhere:** a plan should aim at the
  recent tail's size (`keepRecentTokens`), as the digest does, not merely under the limit. That is a follow-up, not
  part of Sprint 18.
- **Mid-run eviction on a steer (D-098) stays.** The eval sends no steering messages, so it says nothing either way.

**Tradeoffs.** One session per task and setup, with turn counts varying by half between setups on the same task, is a
first look, not a measurement; a hook could help on longer sessions with larger output, and shadow mode keeps
collecting the records to show it. Keeping both off by default delays any saving they would bring there.

### D-100 Subagents run under the permission layer, in pi's shape (CORE-127, CORE-128, 2026-11-24)

**Context.** The `subagents-branch` (two commits, 2026-11-22) added a `task` tool that runs child agents and four background-job
tools. They were built on `core/approval`, which D-089 removed, with a second approval system of their own: a "supervisor"
model that answered ALLOW or DENY for a child's writes. Children had every tool, their sessions were not saved, and the tool
took `{description, prompt}`, not the arguments of pi's own `subagent` example extension
(`packages/coding-agent/examples/extensions/subagent`), so sessions and agent files could not move between pi and larp.
PLAN S1 asks for read-only children first, a session file per child linked from the parent's, and a model chosen by tier.

**Decision.**
- **One approval system.** The permission layer judges every call of every agent. A child gets the parent's layer through
  `Layer.ForChild`: the same mode, rules, hard deny rules and classifier. The supervisor is dropped. The `subagent` call
  itself is never asked about (each call the child makes is), and a deny rule for it still blocks it.
- **Questions reach the person through the parent's approver** (`ToolContext.Approver`, `TaskOptions.Approver`), titled
  `Subagent <name>: …`. Where the parent has none (print mode), the child's asks are refused as the parent's are.
- **Grants.** A child starts with the parent's "always allow" grants, read from the parent's session entries; what its own
  answers add is the child's alone. The classifier is shown the parent's user messages as what the user asked, not the
  child's first message, which the parent's model wrote.
- **Agents are pi's:** Markdown files in `$LARP_HOME/agents` and `.larp/agents` (front matter `name`, `description`,
  `tools`, `model`; body is the prompt). Project agents need the person's approval once per session. The one built-in
  agent is a read-only `scout`, which a call without an agent runs; an agent that may write says so by naming write tools
  or no tools at all.
- **The tool is pi's `subagent`:** `{agent, task}`, `{tasks}` (up to 8, four at a time) or `{chain}` (`{previous}`).
  Read-only agents run side by side and anything that can write runs alone. `cwd` is refused. One level: a child has no
  `subagent` tool.
- **Sessions.** Each child writes a session of its own, named `subagent: …`, with `parentSession` set, left out of
  `/resume` and `--continue`. The parent records a `larp.subagent` entry per child (session, outcome, usage), and the
  child's usage counts in the parent's totals (the footer and `get_session_stats`).
- **Children get the decision layer and the cache breakpoints**, and an agent's `model` may name a tier
  (`tier:small`), resolved through `models.tiers`.
- **Background jobs** keep their four tools. `bg_start` is analysed and judged exactly as `bash` is (a `bash(...)` rule
  covers it, in allow and deny); `bg_output`, `bg_list` and `bg_kill` only read or stop the agent's own jobs and never ask.
  They are a separate ticket (CORE-128) from the subagent tool (CORE-127).
- **The runner is injected.** `subagent` takes a `contract.TaskRunner` (`headless.RunTask`) rather than importing
  `headless`, which shares `app`'s package rank, so `app` wires subagents once for `larp` and its TUI.

**Tradeoffs.**
- A child's `evict`, `compact`, `escalate` and `route` hooks apply to it. A cheap child that `route` moves to a stronger
  tier costs more than its agent file asked; all four are shadow by default (D-099), so this is for when they are turned on.
- The agent's tool registry is now one per agent: `/new` used to reuse one, which fails once an extension adds tools.
- `larp-rpc` does not offer the tool yet (it does not build its agent through `app`); it counts child usage in
  `get_session_stats` for sessions that have it.
- No view of a running child in the TUI beyond the progress lines in the tool's output and the dialog title.
- Children share the parent's model object, so they follow its `/model` choice at their start, not a later one.
- **PLAN S1 changed to match.** It said a `task` tool with `{description, tools, read_only}`, read-only children at first, and
  the same errgroup as other tools. Now: pi's `subagent` tool, children that may write but run alone (a lock on the parent's
  tree, not a worktree; this answers the plan's open question for now), one approval system, and the three decision hooks
  (difficulty score, tool shortlist, "should this be delegated") not built. Still open: `larp-rpc` (TUI-012), a TUI view of
  a running child, worktrees for parallel writers (F1), Windows.

### D-101 The model catalog reads models.dev at run time (CORE-129, 2026-11-25)
The embedded pi catalog (D-066) was fixed at build time: two weeks after its export it lacked 127 models that models.dev
listed for larp's nine providers (16 Google, 10 OpenAI, 7 Groq, 7 xAI …), and it has no release dates or deprecation
status, so the model picker could neither order models nor hide old ones except by guessing from their IDs.
[models.dev](https://models.dev) is the open model database OpenCode reads; it has every provider larp registers, under
the same names.

**Decision.** `core/catalog` keeps pi's catalog as its base and overlays models.dev on it; where both list a model,
models.dev wins (pi's API name for the model is kept, since models.dev does not say which wire API a model uses; a model
pi does not list takes its provider's most common one). Only chat models are taken: text in, text alone out, a known
context size. Three layers, each over the one before:
1. `modelsdev.json`, a snapshot embedded beside `models.json` (nine providers, about 280 KB), regenerated with
   `go run ./internal/cmd/modelsdev-snapshot`; first runs and offline machines get it.
2. `$LARP_HOME/cache/models.dev.json`, read at startup (`catalog.Use`); no network.
3. A background refresh (`catalog.Refresh`) when that copy is stale: *amended 2026-11-25 (CORE-130)*: from an earlier
   day or 8 hours old (it was an hour), checked at startup and every 30 minutes while the TUI stays open: `GET https://models.dev/api.json` with a
   15 s timeout, `User-Agent: larp`, `If-None-Match` from the cached ETag; the reply (about 7 MB) is trimmed to larp's
   providers, written atomically, and installed for the rest of the run. Startup never waits for it; `Runtime.Close`
   stops it. A failed fetch is tried again at the next check. Any failure keeps the cached or embedded copy and is logged at debug level.

Only the interactive TUI fetches (`app.Config.FetchModels`); print mode and `larp-rpc` read the cache. The request
carries no key and nothing about the person or project. `LARP_NO_MODELS_FETCH=1` turns fetching off;
`LARP_MODELS_URL` points at a mirror. Release dates and status are catalog extras (`catalog.MetaOf`), not contract
fields, so `contract.ModelInfo` is unchanged.

**Consequences.** The model list follows models.dev rather than the pinned pi release, so it can change between runs;
`models.json` stays for the models only pi lists and as the base. The picker shows each provider's models newest first
and hides the ones models.dev marks deprecated (TUI-025).

### D-102 "Allow always" can be narrower, and is saved to the user's settings only (TUI-013, 2026-11-25)
"Allow always" for the whole of `bash` or `edit` was too broad, so the TUI offers narrower rules: a command's first words
(`bash(go test)`) and, new in the permission layer, a write or edit rule limited to a directory (`edit(/abs/dir)`, allow
lists only, never a file that can hold credentials, and never read as a rule for the whole tool). A rule can be saved to
`permissions.allow` in `$LARP_HOME/settings.json` and applies at once (`Layer.SetAllow`); `/approvals` lists and removes
saved rules. TUI-013 also asked for saving rules to the project's `.larp/settings.json`. That is not done: a project file can
only add deny rules (Sprint 16), because a repository someone else wrote must not be able to loosen what the user set, and a
file the TUI wrote cannot be told apart from one a repository shipped. A rule saved with a project's directory in it
(`edit(/repo/docs)`) already applies to that project alone.

### D-103 `tool_search` is pi's, declared only while there are hidden tools, and ranks for the decision layer (CORE-116, 2026-11-25)

**Context.** PLAN D3 hides tools the model rarely needs (MCP tools first) behind a search, as pi's `tool_search` extension
does (`packages/coding-agent/src/extensions/tool-search/` at `ab74d4624`). Deferred exposure and activation through
`RequestState.ActiveTools` already exist (D-062); nothing could find a deferred tool yet.

**Decision.**
- **A port of pi's tool and ranker** in `core/toolsearch`: the same parameters (`query`, `limit`, default 8), description,
  result text and BM25 ranking (name and namespace fields, exact-name and whole-name rules, schema text through local
  `$ref`s), with pi's test cases. Loaded tools are declared by a `PrepareRequest` hook from the next request on, appended
  after the tools already declared, and only ever added, so the cached prefix is kept (D-054).
- **Declared only while something is hidden.** pi registers `tool_search` inactive and the user turns it on. Here the
  tool itself has deferred exposure and the hook declares it once a deferred tool is registered, so `larp` and
  `larp-rpc` include the extension by default and an agent without hidden tools sends exactly the request it sent before.
  Once declared it stays declared, like any activated tool. `headless.RunTask` adds it only when the caller passes it.
- **Per agent.** Each agent gets its own state in `Setup`, so a subagent's search does not load tools for its parent.
  A tool removed between the search and the next request (an MCP server that stopped) is skipped.
- **Layer 2**, below the decision hooks: it implements `contract.Tool` itself instead of using `tool`, so `decide/tools`
  (CORE-117) can rank with `toolsearch.Ranker`.

**Differences from pi, on purpose.**
- **Text without spaces.** pi splits words with `Intl.Segmenter`, which knows Chinese and Thai words. Go has no word
  segmenter, so runs of Han, kana, Thai, Lao, Khmer and Myanmar are split where the script changes and, when longer than two
  characters, into overlapping pairs. A query word is still found wherever it occurs; pi's Unicode ranking cases pass
  unchanged, but `Tokenize` returns pairs for these scripts where pi returns words.
- **No namespaces yet.** The ranker takes pi's namespace field (name, description, instructions), but `contract.ToolSpec`
  has none, so `tool_search` leaves it empty. An MCP tool's server is already in its name (`mcp__<server>__<tool>`); CORE-120
  can pass the server's instructions as the namespace.

### D-104 MCP servers through the official Go SDK, configured in `mcp.json`, approved per project (CORE-120, 2026-11-25)

**Context.** PLAN D3 adds MCP tools behind `tool_search` (D-103) and the permission layer. pi's MCP support
(`packages/mcp`, `extensions/mcp` at `ab74d4624`) is about 4,000 lines including OAuth, resources, code mode and a
`/mcp` screen.

**Decision.**
- **`core/mcp`, on `github.com/modelcontextprotocol/go-sdk` v1.8.0**, the official SDK, as the ticket says. Bifrost
  already brings in `mark3labs/mcp-go` (through a fork, see the `replace` in `go.mod`); larp does not use it, so a Bifrost
  bump cannot change larp's MCP client. The SDK adds three small modules (`segmentio/encoding`, `segmentio/asm`,
  `golang.org/x/time`). Only `core/mcp` may import it (depguard `mcp-sdk-only-in-mcp`).
- **Configuration in `$LARP_HOME/mcp.json` and `.larp/mcp.json`**, not `settings.json` as the ticket said: pi keeps it in
  its own `mcp.json`, and the shared `mcpServers` shape means a server entry from pi, Claude Desktop or Cursor can be
  pasted in unchanged. Fields: stdio (`command`, `args`, `env`, `cwd`), streamable HTTP (`url`, `headers`), and `enabled`,
  `description`, `timeout` (seconds, default 60) and `exposure` (`deferred` by default, `direct`, `hidden`; pi's
  `codemode` is read as `deferred`). `${NAME}` in `env` and `headers` values is an environment variable. A project entry
  without `command` or `url` overrides only `enabled` and `exposure` of the global entry (pi's rule). Mistakes are logged
  and the entry skipped; a broken file never stops larp.
- **Project servers need approval**: they start programs the repository chose. Before the first request the person is
  asked once (the approval dialog, tier high); "always" is stored in `$LARP_HOME/mcp-trust.json` with the SHA-256 of the
  file, so a changed file is asked about again. With no approver (print mode, `larp-rpc`) they are skipped with a warning.
  Overrides start nothing and need no approval.
- **Tools** are pi's `mcp__<server>__<tool>` (sanitized, at most 64 characters, a hash suffix on clashes), with the
  server's description and input schema (given `"type": "object"` when missing). Calls go through the permission layer like
  any tool. A server error result is an error result; a timeout or a server that dies is an error result for that call,
  and the next call connects again. Text over 20 KB is cut in the middle (pi's and Codex's format).
- **Lifecycle**: servers connect when the first request is prepared, waiting up to 10 s; slower servers register their
  tools when they are ready (they appear in a later request, and `tool_search` finds them). Direct tools registered by
  the first request are added to it. Servers stop when the agent's session ends. Each agent has its own connections;
  subagents get none (they inherit only the permission and decision layers). `headless.RunTask` adds MCP only when the
  caller passes the extension, so the benchmark is unaffected.

**Not done (pi has them).** OAuth sign-in (an HTTP server that answers 401 fails to connect), MCP resources, `/mcp`,
per-tool `toolExposure` (reported as ignored), tool-list change notifications, saving cut or binary output to files,
progress updates, and server instructions as `tool_search` namespaces.

### D-105 The tools hook shortlists deferred tools on user requests, settles unsure answers by the tool_search ranking, and only adds (CORE-117, 2026-11-25)

**Decision.** `hooks.tools` (a builder in `decide`, beside the router; the `decide/tools` package the plan reserved is not
needed) runs in `PrepareRequest` on the first request after a user message, never on a continuation, and only when
there are deferred tools the request does not declare (MCP tools, D-104; `tool_search` itself is left to its extension).
- **Questions.** Up to 3 candidates are one Choice (`tool`: the tools and `none`); more are one Bool each
  (`tool:<name>`), at most 16, the tools the `tool_search` ranking (D-103) matches for the user's request asked first. The
  state is the router's (the user's latest messages and the previous reply, cut); each question carries the tool's
  description, cut to 400 characters.
- **Sure or not.** `thresholds.sure` (default 0.75): a Bool at or above it chooses the tool, at or below 1 - sure drops
  it; a Choice is sure at that confidence. Unsure answers, missing answers and a backend that is down are settled by the
  ranking: a tool is chosen when it is among the ranking's top 3 matches for the request.
- **Acting.** In shadow mode (the default) the hook records what it would choose and changes nothing. On, it appends
  the chosen tools to `ActiveTools`, in registry order; it never removes a tool, so declarations only grow and the cached
  prefix moves forward only. Built-in tools are never candidates.
- **Records** (`hook: tools`, action `shortlist` or `none`) name the tools chosen, dropped, chosen by the ranking, and how
  many were not asked about.
- **Order.** `mcp` now comes before the decision layer in `larp` and `larp-rpc`, so the tools MCP registers for the first
  request are candidates in it.

### D-106 The errors hook classifies failed calls; code acts, and only tools safe to repeat are retried (CORE-119, 2026-11-25)

**Decision.** `hooks.errors` (a builder in `decide`) runs in `AfterToolCall` on failed results (not on aborts). It asks one
Choice, `class`: `transient`, `usage`, `environment` or `real`, shown the tool's name, its arguments and the error text
(each cut to 2,000 characters). It acts only on an answer at least `thresholds.sure` confident (default 0.7); an unsure
answer, a missing one or a backend that is down leaves the result alone, and every case is a decision record (action
`retry`, `hint:transient`, `hint:usage`, `hint:environment` or `leave`). The actions are code:
- **transient** → the call runs once more, but only for a tool that is safe to repeat: the built-in `ls`, `find` and
  `grep`, and tools that implement `decide.RetrySafe` (MCP tools whose server sets `readOnlyHint` or `idempotentHint`). A
  success replaces the failure with a note; a second failure is noted. Other tools are never repeated, because a
  "timeout" may have done its work (an email sent, a deploy started): the model is told the failure looks temporary.
  `read` is not repeated either: the hook cannot reach the agent's file tracker, so a retried read would leave a later
  edit refused as "never read". The retry gets a tool context with the agent's working directory and environment.
- **usage** → a note naming the tool's parameters, required ones first.
- **environment** → a note that other arguments will not fix it and the model should tell the user what is missing.
- **real** → nothing.

In shadow mode (the default) it classifies and records only. The error text comes from the tool, so an injection could
steer the class; the worst it can do is add a note or repeat a call that is safe to repeat.

### D-107 The skills hook lists only the skills a session may need, chosen once and only added to (CORE-118, 2026-11-25)

**Decision.** `hooks.skills` (a builder in `decide`) works on the "skills" section `prompt.Build` writes (pi's
`<available_skills>` XML). When it lists more skills than `thresholds.count` (default 20; a count, not a probability),
the session's first user request asks one Bool per skill (`skill:<name>`, with its description cut to 300 characters)
whether the request and the work that follows may need it; a skill at or above `thresholds.include` (default 0.5), or
without an answer, is kept. Acting, the hook rewrites the skills section of every request to list only the kept skills,
the same way each time so the prompt cache holds, and saves the choice as a `larp.skills_selection` custom entry, so a
resumed session lists the same without asking. Afterwards the list only grows: a skill the user invokes with
`/skill:<name>` is added. `/skill:<name>` itself reads skills from discovery, not from the prompt, so it works for every
skill, listed or not. A backend that is down keeps every skill and the next user request asks again. Shadow by default:
it records what it would keep and changes nothing.

### D-108 Cache warming is a spend-limited extension that repeats the last request while the next one is likely (CORE-115, 2026-11-25)

**Context.** pi's `cache-warmer.ts` decides with pi-ai's cache economics (expected savings against a continuation
probability) and writes a `cache_warm` usage entry. Neither the economics helpers nor a way for extensions to write usage
entries exist in larp.

**Decision.** `cache.Warmer`, off unless `promptCache.warm.maxSpendUsd` is above 0 (and breakpoints are on), registered
after `cache.Breakpoints`. Its `TransformContext` hook keeps a copy of each request as sent (with the cache hints) and
schedules a refresh `ttl - 30s` later (`ttl` from `promptCache.ttl`); a newer request replaces the schedule. The refresh
sends that request again with `MaxOutputTokens: 1`, then schedules the next. Instead of pi's economics, a simpler rule:
it sends only when the user has been idle for less than the TTL (since the last `agent_end`, or the host's last
`Warmer.Active` call: the TUI calls `Runtime.UserActive` on every editor key), when no run is going on, and when what was
spent plus the previous refresh's cost stays within the limit, so the limit is never knowingly passed. Without word from
the host that means at most one refresh per idle stretch. Each refresh writes a `larp.cache_warm` custom entry with the
provider, model and usage (cost from the provider, else the catalog price); the cache miss detector's `Warm` method is not
fed yet. `larp-rpc` does not warm: the RPC protocol has no "user is typing" signal (a later ticket can add one). Tested
with a fake clock.

### D-109 Shell paths that start with "/" stay POSIX paths on Windows (CORE-123, 2026-11-25)

**Bug.** `bashparse` and the permission layer cleaned every absolute path with `filepath.Clean`. On Windows that turns
`/` into `\` and `/dev/sda` into `\dev\sda`, a drive-relative path. So the root check (`p == filepath.Dir(p)`) and the
block-device rule (`^/dev/(sd|…)`) stopped matching: `rm -rf /`, `chmod -R 777 /` and `dd of=/dev/sda` were asked about,
or allowed in `off` mode, instead of refused in every mode. Rules and prompts also showed `dir(\etc)` for `/etc`. The
tests caught it, but they only fail on Windows.

**Decision.** `bashparse.CleanPath` and `DirPath`: a path with one leading `/` is cleaned with `path` (forward slashes
kept); anything else, including a UNC path (`//server/share`), with `filepath`. The parser, the permission layer's path
resolution, its directory rules and additional directories, and the root and scope checks use them. On Unix both agree,
so nothing changes there. A bash path in MSYS form (`/c/Users/…`) is not mapped to `C:\Users\…`, so it counts as outside
the working directory and is asked about: the safe side.

### D-110 Hidden tools are chosen by the decision model, for the tools hook and for tool_search (CORE-123, 2026-12-01)

**Context.** The Sprints 19 and 20 live runs (about 40 hidden MCP tools, Inkling as the agent, d1 then Gemini deciding)
showed that BM25 decided what could be found. The tools hook asked about 16 candidates, the ranking's matches for the
request first, and for "add 17 and 25 using a tool" `get_sum` ("Returns the sum of two numbers") was never among them,
so d1 said no to all 16 it was shown and the model used bash. When the model searched itself, `tool_search` "calculator
math add" found nothing: BM25 has no notion of meaning.

**Decision.**
- The tools hook asks about up to 64 candidates (was 16), the ranking's matches first, so in a typical setup every
  hidden tool is asked about. A backend that cannot take that many questions at once splits the request (`e27e8dc`,
  `8cd671e`).
- `tool_search` asks the tools hook first. `toolsearch.Selector` is set on the tool by the decision layer (which may
  import `toolsearch`, not the other way round) on the first request. The hook asks a Bool per candidate, with the
  query as the state ("does the tool do what the query asks for?"), and loads those at or above `sure`, the most
  probable first, up to the search's limit. With nothing sure, a failing backend or the hook in shadow mode, BM25
  answers as before; with the hook off there is no selector. Every search is a decision record (`search` or
  `search:ranking`, with the tool call's ID).
- A search covers every hidden tool, declared or not. A match the model already has (declared by the request, as when
  the hook shortlisted it, or loaded by an earlier search) is listed as "Already available, call them directly" instead
  of being dropped: in the live runs Inkling, told nothing matched, searched five times for a `get_sum` it already had.
- The cap is a constant, not a threshold: policy thresholds must be in [0, 1].

**Consequences.** Each user request waits for one classification over every hidden tool (about 0.5 s on d1 for 40
tools), and each search for another; with Gemini as a tier, each is a billed request. Above 64 hidden tools the ranking
still picks which are asked about; asking per server first is left for later. Tool descriptions come from MCP servers
and may try to steer the classifier: the worst case is loading a tool, and every call is still judged by the
permission layer. `tool_search`'s description (pi's) still says BM25, so the declaration and the prompt cache stay as
they were.

### D-112 Commands and files that print secrets ask ahead of the classifier; `/permissions dir` saves a directory (bugfixes, 2026-12-02)

**Context.** The 2026-11-29 probe (`core/decide/testdata/probe/privileged.jsonl`) showed that auto mode allowed `env`,
`printenv` (`read`, p=0.84 to 0.89), `security find-generic-password -s github -w` (`read`, p=0.66 from the last tier,
which has no floor) and `cat /proc/self/environ` (`read`, p=0.89). Their output goes into the conversation. Gemini alone
and d1 then Gemini gave the same wrong answers, so it is a classifier gap that no tier order fixes. Separately, a read
just above the working directory always asks and "allow always" cannot name it (D-085), with no way to grant it short of
editing `settings.json`.

**Decision.**
- `permission.secretOutput` names the simple commands whose output can hold credentials: `env` and `printenv` (not
  `env NAME=value cmd`, which runs `cmd`, judged on its own) and the macOS `security` keychain subcommands
  (`find-generic-password`, `find-internet-password`, `find-key`, `dump-keychain`, `export`, `export-keychain`,
  `show-keychain-info`). They are treated like a credential path (D-085): asked about in ask and auto mode, whatever the
  classifier says, and only a rule or grant that names the command (`bash(printenv)`) lets them run.
- `SensitivePath` also covers keychains (`~/Library/Keychains`, `/Library/Keychains`, `~/.local/share/keyrings`), shell
  and database histories (`.bash_history`, `.zsh_history`, `.zsh_sessions`, `.psql_history`, `.mysql_history`,
  `.node_repl_history`, `.python_history`), `/etc/master.passwd` and `/proc/<pid>/environ`.
- `/permissions dir <path>` saves `dir(<path>)` to `permissions.allow`. It refuses a missing path, a file, the
  filesystem root and the whole home directory. Unlike "allow always", it can name a directory above the working
  directory. `/approvals` lists and removes it.

- Also asked about: `set` with no arguments, a bare `export`, `export -p`, `declare -p` and `declare -x` / `typeset -p`
  (`bashparse` reads these declaration clauses as commands only when they list variables, not when they set one).
- `thresholds.allow_floor` (default 0.7): an allow that rests on an answer below it asks, when the tier that gave the
  answer has no floor of its own. By default that is the last tier, which had none: Gemini's `read` at p=0.66 for the
  keychain dump stood. Set it to 0 to turn it off.

- `ps` that prints the environment of the processes it lists (`ps e`, `ps eww`, `ps auxe`, `ps -E`, a format naming
  `environ`) and `readonly -p` ask too; `ps`, `ps aux`, `ps -ef` do not.
- Symlinks are followed before a path is judged: a path is inside the working directory only if it is where it leads,
  and a link to a credential file is a credential. `@` mentions use the same check. (Before this the name alone was
  judged, for the tools and for mentions.)

**Consequences.** More asks when the last tier is unsure (a classifier answering `read` at p=0.65 now asks). A tier with
a floor configured is not held to `allow_floor` as well.

### D-113 `xargs` stays outside the rules; its refusal names `xargs` (bugfixes, 2026-12-02)

**Context.** `ISSUES.md` #1 and #2: `... | xargs wc -l` asked about `wc -l`, which is on the read-only list, and there
was no way to allow it.

**Decision.** `xargs` is never allowed by a rule, as in `docs/permissions.md`. The read-only check needs every path a
command names to be static and inside the working directory, and with `xargs` the arguments come from stdin, so a wrapped
`cat` can read anything the earlier stage printed (`find / -name '*.pem' | xargs cat`). A carve-out would need the
upstream stage to be proved read-only and bounded, for what `find ... -exec cmd {} +` already allows. The prompt now
names `xargs` as the reason and points at `find -exec`.

**Consequences.** A user who wants `xargs` can still allow it with a rule that names it (`bash(xargs)`), accepting that
the arguments are not checked.

### D-114 The larp command compacts with the model's summary by default; the digest merges instead of nesting (bugfixes, 2026-12-02)

**Context.** A traced session (1.76M tokens in for 5.5k out, `ISSUES.md` #19) repeated work after every compaction: the
same test file five times, the full `go test` 13 times. The default compactor was the digest (D-021), which makes no
model call and keeps only requests, files, commands and the last reply. It never keeps what the model concluded, and a
tool-calling model that writes little between calls leaves a last reply like "Let me look at the docs". The digest also
nested the earlier summary under a new header each time and cut the embedded text from the head, so the oldest nests
survived and the newest sections were lost.

**Decision.**
- The `larp` command's `--compactor` defaults to `summary` (D-047): the model is asked for the goal, decisions, files,
  progress and open tasks, and the digest answers when the call fails, times out, is cut off or comes back empty, with a
  warning. `--compactor digest` is the old default. `larp-rpc` and an embedder that names no compactor keep the digest.
- The digest reads an earlier digest back (`digestFrom`) and merges: each list keeps its newest items (user requests 15,
  files 40, commands 20, searches 15, assistant notes 8), the number dropped is counted ("N earlier omitted"), a command
  that ran again is listed once with its last result, and a summary from another compactor is kept whole between markers.
  The old nested format reads too. It never writes a second header.
- "Assistant notes" holds the first line (400 runes) of each earlier assistant reply, not only the last, so some of what
  the model said survives the digest.

**Consequences.** Each compaction costs one model call, and on a slow local model the run pauses for it (the call is
bounded by the summary's 2-minute timeout). The decision compactor (D-097) is unchanged: it falls back to whichever
compactor the agent has, now the summary. Whether the summary is good enough on a small local model is not measured;
`--compactor digest` is the way back.

### D-115 "Allow always" for a file above the working directory offers the file's own directory (bugfixes, 2026-12-02)

**Context.** `ISSUES.md` #12. D-085 raises a read outside the working directory to `external` and offers "allow always"
as `dir(<directory>)`, but refused any directory above the working directory. So `cat ../PLAN.md` (a file in the parent,
a common place for a plan or a shared config) asked every time, with no way to say yes for good, and a subagent
re-asked on every read.

**Decision.** When the call names a *file* outside the working directory, its own directory is offered even if it is above
the working directory. A directory named in the call (`ls ..`), the filesystem root, the home directory and any directory
above it are still not offered. The grant is `dir(<parent>)`, so it also covers the parent's other files and
subdirectories; credentials there still ask (D-085, D-112). `/permissions dir <path>` saves the same rule without asking.

**Consequences.** One answer opens a whole parent directory, which can be wider than the file. The dialog shows the rule
it adds, and `/approvals` lists and removes it.

### D-116 larp starts in auto mode when a classifier is set up (bugfixes, 2026-12-02)

**Context.** With d1 and Gemini configured and the permission hook on, larp still started in `ask`, and the person had
to press ⇧tab to get the classifier they had set up. Auto mode with no working classifier asks about everything ask mode
does (D-081, D-085), so starting in it cannot allow more.

**Decision.** `permission.Load`: with a decider (the permission hook is on with tiers), no `--permission-mode` and no
`permissions.mode` in settings.json, the mode starts as `auto`. Any explicit choice, including `ask`, wins. Without a
classifier the default is `ask`. `@` mentions are separate from this: a path the person names outside the working
directory is attached (they named it), except credentials.

**Consequences.** The first session after the hook is turned on behaves differently from before. A classifier that is
down is said once in the transcript, and the header shows `(classifier down: asks)`.

### D-117 Module path `github.com/code-larp/larp/core` **[contract]** (release cleanup, 2026-12-03)

**Context.** The repository moved from `TangerineGlacier/larp` to `code-larp/larp`. GitHub redirects the old URLs, but
the Go module path must match the repository it is fetched from, so `go get` of the old path would break whenever the
redirect stops, and the badges and links in the README pointed at the old owner.

**Decision.** The module is `github.com/code-larp/larp/core` (and `code-larp/larp/tools`, `code-larp/larp/spikes/bifrost-m0`).
Changed in every `go.mod`, every import, the archtest `Module` constant, the linter's local prefix, the coverage gates
and the README and docs. The historical records (this file, the changelogs, `docs/internal/SPRINT_PLAN.md`, `docs/internal/tickets/`)
keep the old path where they describe what was true then. Replaces D-067.

**Consequences.** A breaking change for anyone importing the module: replace `github.com/TangerineGlacier/larp` with
`github.com/code-larp/larp` in imports (one `sed`). `core/v1.0.0-rc.1` was tagged under the old path; the next tag is
the first under the new one. `ContractVersion` does not change, since nothing under `core/contract/` did.
