# Changelog

Changes to the L.A.R.P. core engine (`core/`). Contract changes (the `contract` package, events, RPC, session
format) are listed separately in [CONTRACTS_CHANGELOG.md](CONTRACTS_CHANGELOG.md).

## core/v1.1.0 (2026-12-04; contract 2.1.0)

The first release from `github.com/code-larp/larp`: everything since `core/v1.0.0-rc.1`, the decision layer (Phase 3),
subagents, MCP, the interactive TUI and the fixes below. Install by cloning and building (see the README).

- **Module path is `github.com/code-larp/larp/core`** (D-117), matching the repository's new home. Importers replace
  `github.com/TangerineGlacier/larp` with `github.com/code-larp/larp` in their imports.
- **Start in auto mode when a classifier is set up** (D-116): with the permission hook on and nothing choosing a mode
  (`--permission-mode`, `permissions.mode`), larp starts in `auto`, not `ask`. A classifier that cannot be opened makes
  auto mode ask, so nothing runs that `ask` would have asked about.
- **Select text with the mouse inside larp**: drag over the transcript (copied when you let go), double-click a word,
  triple-click a line; the wheel scrolls while selecting and the edges scroll a drag. `/mouse off` still hands the mouse to
  the terminal. `/clear` is `/new` under a clearer name (a clean screen and an empty context), and ctrl+l redraws the screen.
- **`@` can name a path outside the working directory** (`@../PLAN.md`, `@~/x`, `@/tmp/y`): you typed it, so it is attached
  and the transcript says it is outside. Credentials, and links that lead to them, are still never attached. (`@` had
  refused anything outside; `Runtime.MayAttach` now returns whether the path is outside.)

- **Fixed: `ps eww` and symlinks got past the secret checks** (D-112): `ps e`/`ps eww`/`ps auxe`/`ps -E` (they print every
  process's environment) and `readonly -p` ask like `env` does. A path is now judged by where its symlinks lead: a link in
  the project to `~/.ssh/id_rsa` is a credential, and one to a file outside the project is outside it, for the tools, shell
  commands and `@` mentions. The digest quotes the last reply it keeps, so a reply with a line like `Files read:` is not read
  back as a section.

- **`/decide` sets up the decision layer in the TUI** (ISSUES.md #6): `/decide add gemini` or `/decide add <name> <type>
  url=… model=… keyenv=…` saves a classifier backend to settings.json (checked as a start would), `/decide test [name]`
  asks it about a read, a build and an `rm -rf /` and shows each answer's tier, probability and time, `/decide
  permission <on|shadow|off> [tiers] [floors]` writes the permission hook's backends and floors to hooks.json (the
  other keys of the file stay; a bad tier or floor is refused before anything is written), and `/decide remove <name>`
  refuses a backend a hook uses. The hook policy applies from the next start. New: `decide.Probe`,
  `policy.SetUserHook`, `policy.UserHook`, `app.Runtime.SaveDecideBackend`, `RemoveDecideBackend`, `TestDecideBackend`,
  `SetHookTiers`.

- **`@path` mentions in the prompt** (ISSUES.md #4): `@` opens a menu of the working directory's files and directories
  (`.gitignore`, `.ignore`, `.git`, hidden entries and credentials left out; `@docs/` lists a directory, `@word`
  searches by name), and a mentioned path is attached to the message: a file's contents (100 KB, not a binary) or a
  directory's listing. It must pass what a `read` would: inside the working directory or an additional directory, no
  credentials; otherwise the transcript says `Not attached @path: why`. New: `permission.Layer.MayAttach`,
  `app.Runtime.MayAttach`.

- **`/mouse [on|off]` gives text selection back to the terminal** (ISSUES.md #5): the TUI captures the mouse so the wheel
  scrolls the transcript, which stops the terminal selecting text. `/mouse off` releases it (pgup and pgdn still
  scroll); `/mouse` toggles. The command's text and the notice name the modifier that selects while the mouse is on
  (Option on macOS, Shift elsewhere).

- **Auto mode says what decides, and why it asked** (ISSUES.md #7, #8): the header shows the classifier's tiers
  (`permissions: auto · d1→gemini`), or `(classifier down: asks)` / `(no classifier: asks)`; a backend that cannot be
  opened (a missing `GEMINI_API_KEY`) is said once in the transcript, at start-up or when auto mode is switched on,
  instead of only in `larp.log`. An asked call's reason names the next most probable tier
  (`auto: external, asked; p=0.75 (next: read 0.24)`). New: `app.Runtime.ClassifierStatus`, `decide.Layer.Status`.

- **Auto mode asks more about what it is unsure of, and about commands that list the environment** (ISSUES.md #18, D-112):
  `set`, `export -p`, `declare -p` and the like ask like `env` does (`bashparse` had ignored `export` and `declare`
  altogether, so they were never seen); and an allow that rests on a classifier answer under
  `thresholds.allow_floor` (default 0.7) asks, where the tier that gave it has no floor of its own.

- **"Allow always" for a read just above the working directory** (ISSUES.md #12, D-115): `cat ../PLAN.md` is now offered
  `dir(<parent>)`, so it stops asking (and a subagent stops re-asking). Naming the parent itself (`ls ..`), the home
  directory and anything above it are still not offered, and credentials still ask.

- **Compaction keeps what the model concluded** (ISSUES.md #19, D-114): `larp` now compacts with the model's summary by
  default (`--compactor summary`; it falls back to the digest with a warning when the call fails), so a long task no
  longer repeats what it had already learned (a traced session ran the same test five times, and a full run 13 times).
  `--compactor digest` keeps the old no-model-call behaviour. The digest, which is the fallback, no longer nests: each
  compaction merges the earlier digest's lists with the new items, drops the oldest (counting them as "earlier omitted"),
  lists a command once with its last result, and keeps what the assistant said along the way ("Assistant notes"), not
  only its last reply. Summaries from the old nested format read back, and lose their repeated headers. The summary compactor's own text (it starts with the same header) is kept whole, not read as a digest and dropped:
  a live run at a 10K window lost its goal this way and wandered off the task. The summary prompt asks for under 600 words,
  since one cut off at the output limit is thrown away.

- **`/export` says when a run ended at the turn limit** (ISSUES.md #20): the Markdown now ends with a "Turn limit" note,
  as the live transcript does, instead of a blank `## larp` block that looked like the model gave up. The note is added
  only while nothing has been said since the run ended.

- **A pipe that hides a failure is flagged** (ISSUES.md #21): `go test ./... | tail` printed `FAIL` and `[exit code: 0]`,
  and the compaction digest then recorded "exit 0". When a command exits 0 through a pipe and its output has a failure
  line (`--- FAIL`, `FAIL`, `panic:`, a traceback, `npm ERR!`, ...), the result adds a note, `BashDetails.PipeMasksFailure`
  is set, and the digest says "a pipe hid a failure". The exit code is unchanged: `pipefail` would turn `cmd | head`
  into a SIGPIPE failure. The bash tool's description tells the model to put `set -o pipefail;` first to see it.

- **`sed -n 'N,Mp' file` no longer asks** (ISSUES.md #3): a bare line-range print (`Np`, `N,Mp`, `N,$p`, `$p`) with `-n`
  and no other flag only reads. Any other `sed` still asks.

- **Fixed: the approval prompt for `... | xargs wc -l` blamed `wc -l`**, which is allowed (ISSUES.md #1): it now names
  `xargs`, says why no rule allows it, and points at `find ... -exec wc -l {} +`. `xargs` stays outside the rules (D-113).

- **Fixed: a long command no longer pushes the approval dialog's buttons off the screen** (ISSUES.md #10, #11): the
  call's text is cut to the rows the terminal leaves (the title, buttons and hints always show, and the transcript keeps
  three rows) and scrolls with pgup/pgdn or the wheel. A bash command over 40 lines was shown twice (in full, then as a
  dim preview); it is shown once.

- **Auto and ask mode ask about commands and files that print secrets** (D-112): `env`, `printenv`, the macOS `security`
  keychain subcommands, keychains, shell and database histories and `/proc/<pid>/environ` always ask, whatever the
  classifier says; only a rule that names the command lets them run. `/permissions dir <path>` saves a `dir(...)` rule
  so reads in that directory stop asking, in every session. The eval harness (`go test -tags eval ./decide`) compiles
  again (`candidate` renamed `evalCandidate` in `eval_test.go`), and `TestProbe` runs a labelled set through the
  classifier tiers.

- **`/providers`: the model is optional, and options follow** (TUI-034): instead of ticking models, type the model ID
  (or several); left empty, every model the server lists is taken and `/model` opens on them (a model named is switched
  to at once; a keyless server left empty has its models asked at each start). Then the options for those models: the
  context window (32000, 32k, 1M), the output limit, reasoning, images and, for a server that takes a key, the key's
  environment variable. An empty answer keeps larp's default (the server's window, else 128k; an output limit of 8,192,
  or a quarter of a small window; no reasoning, no images; `LARP_<NAME>_API_KEY`), and, when editing, each model's own
  setting. An output limit that does not fit the window is refused. New: `app.ProviderOptions`. A custom model's default
  output limit is now a quarter of its window when that is under 32k (it was always 8,192).

- **`/providers`: set up custom providers in the TUI** (TUI-033): add an OpenAI-compatible server in a few steps (its
  name, base URL, whether it takes a key and the key), then tick its models, which larp asks the server for
  (`GET /v1/models`, with the key; embedding models left out) or, if it cannot list them, type their IDs. A keyless
  (local) server can instead have every model it serves asked at each start. It is saved to `settings.json` (the key to
  `auth.json`), registered and in `/model` at once, no restart. The same list edits a provider (enter keeps its key;
  hand-written model details are kept), refreshes its models, or removes it with its stored key (not the one in use).
  Fixed on the way: a key stored for a provider added after start was not used (the key lookup was fixed at start).
  New: `app.Runtime.SaveCustomProvider`, `RemoveCustomProvider`, `ListServerModels`, `ProviderKeySource`;
  `bifrostx.CheckCustom`, `UnregisterCustom`.

- **Local models with no configuration**: `llamacpp` (llama.cpp: `llama serve` on :9931, else `llama-server` on
  :8080; `LLAMACPP_HOST` overrides) and `lmstudio` (:1234; `LMSTUDIO_HOST`) are keyless providers. At start larp asks
  each local server which models it serves (they, Ollama's pulled models, and settings.json's keyless providers that
  list none), so they show in `/model`; llama.cpp's and LM Studio's real context size is read (`/slots`, `/v1/models`
  meta, `/props`; `/api/v0/models`), so compaction fires at the window the server runs. Embedding models are left out.
  `LARP_NO_LOCAL_DISCOVERY=1` turns the probes off. Checked live against `llama serve` with Qwen3.5-0.8B: chat, tool
  calls, the 118,528-token window. The model catalog now takes models.dev's data for built-in providers only.

- **Fixed: a model that reports no context window was never compacted**: its context grew, and cost, without bound.
  It is now measured against `compaction.defaultContextWindow` (default 128k, also in `/settings`); a smaller real
  window still compacts on the provider's overflow error, as before. The footer shows that window.

- **A reply that stops short says why**: in the TUI, a reply cut off at the output limit, an empty reply, the model
  thinking without answering, a provider failure (rate limit, overloaded, auth, network, still too long after
  compacting, a dropped stream; each with what to do and the provider's message) and the turn limit each leave a line
  in the transcript; after 30 s without an event from the model (no tool running, no question open) the status bar
  says so. `larp -p` prints the same notes on stderr.

- **Fixed: ctrl+c could not stop `larp -p` while it read a pipe that never closes** (and nor could SIGTERM): it now
  exits at once with code 130. After the first ctrl+c or SIGTERM, a second one quits larp whatever it is doing. In the
  TUI, ctrl+c is unchanged: once stops the reply, twice quits.

- **An automatic compaction with nothing to do is a note, once a session**, not a red error on every message. On a
  window under 16k it says the window is the cause (larp's prompt and tools fill it) and how to give the model more.

- **Turn limits are settings**: `maxTurns` (default 50; `--max-turns` wins) and `subagentMaxTurns` (default 30) in
  settings.json and `/settings` ("Agents"); a change applies to the next message, and to the next subagent, without a
  restart. New: `Agent.SetMaxTurns`, `Agent.MaxTurns`, `subagent.Options.CurrentMaxTurns`.

- **Fixed: `--resume <name>` and `/resume <name>` did not find a named session**: both now take a session's name
  (case-insensitive; the newest if reused), its ID, or a unique ID prefix (`Runtime.FindSession`). While a `!` command
  runs, `/new`, `/resume`, `/fork`, `/larp` and `/compact` wait for it (switching lost its result). `/export ~` writes
  in the home directory.

- **Fixed: the summary compactor ignored `compaction.keepRecentTokens`** (found in TUI-029): `--compactor summary`, in
  larp and `larp-rpc`, always kept its default 20k recent tokens, so a smaller setting never took effect and short
  histories were never summarized. Both now build it with `app.NewCompactor` from the settings, as the digest is.

- **`!command` runs a shell command from the prompt** (TUI-028): in the working directory, with the bash tool's
  environment and output limits, without a model turn; it shows like a bash call (last lines while running, then a
  folded summary with the exit code; ctrl+o expands) and joins the conversation, so the model sees it next turn.
  `!!command` keeps it from the model. esc or ctrl+c stops it. Not judged by the permission layer: you typed it.
  New: `builtin.RunUserBashStream`.

- **`/larp [notes]`** (TUI-031, larp's `/init`): asks the model to explore the repository read-only and write a short,
  specific `AGENTS.md` in the working directory (or improve the `AGENTS.md` / `CLAUDE.md` there), with your notes; the
  write is asked about as usual, and the file is in the system prompt from the next message on.

- **Write the prompt in `$EDITOR`** (TUI-032): ctrl+g or `/editor` opens the prompt in `$VISUAL`, else `$EDITOR`
  (split as a shell would, so `code --wait` works), else vi / notepad; its text comes back into the prompt when the
  editor exits. A failing editor leaves the prompt as it was.

- **`/export [path|clipboard]`** (TUI-030): saves the conversation as Markdown (`larp-<name>-<time>.md` in the working
  directory, or a directory or file named; asks before overwriting), or copies it. Messages, thinking (folded),
  tool calls and results, edit and write diffs, `!` commands, a compaction's summary and usage; images as a placeholder.
  The renderer is `core/session/export`.

- **`/compact [focus]`** (TUI-029): compacts the context now, with the text as instructions for what to keep; the
  transcript says how far it shrank (or that everything is recent), esc stops it, and it waits while the agent runs.

- **The models.dev list refreshes once a day and every 8 hours** (CORE-130; D-101 amended): the cached copy is stale
  when it is from an earlier day or 8 hours old (it was an hour), so the first TUI start of a day fetches it; a TUI that
  stays open checks every 30 minutes and fetches again when it goes stale. The built-in snapshot and the cached copy
  remain the fallback, and startup still never waits for the network.

- **`larp-rpc` reads the cached models.dev copy** (CORE-129's last criterion): the model list larp's TUI caches in
  `$LARP_HOME/cache/models.dev.json` is now used by `larp-rpc` too (`app.UseCatalog`); it still never fetches.

- **`larp --resume` without a session ID** (TUI-027): opens the TUI on the list of this directory's sessions, as
  `/resume` does, and choosing one resumes it; `--resume <id>` (or `-r`, or a `.jsonl` path) resumes it directly as
  before. Without an ID it refuses print mode, `--continue`, `--no-session` and a message on the command line.

- **ctrl+c stops the run; twice quits** (TUI-026): the first ctrl+c stops the run (an open approval question is
  cancelled) and leaves larp open, saying "press ctrl+c again to quit"; a second within 2 s quits.

- **A denied call tells the model to stop and ask** (TUI-004, found by the TUI-005 re-run): a deny without a note was
  reported to the model only as "The user denied this edit call.", and a weaker model retried it, or the same change by
  another tool, again and again. It now adds "Do not retry it or do the same another way: stop and ask the user how to
  go on." A deny with a note passes the note on as before.

- **Phase 3 closes** (Sprints 19 and 20; CORE-122): contract `2.1.0` (additive; `CONTRACTS_CHANGELOG.md`),
  `docs/decisions.md` (a guide for policy authors: every hook, its questions, thresholds and fallback), and the plan's
  status.

- **MCP servers** (CORE-120, D-104, `docs/mcp.md`): larp connects to the MCP servers in `$LARP_HOME/mcp.json` and a
  project's `.larp/mcp.json` (the `mcpServers` shape pi, Claude Desktop and Cursor use; stdio and streamable HTTP)
  through the official Go MCP SDK. Their tools are `mcp__<server>__<tool>`, hidden by default and found with
  `tool_search`, and every call goes through the permission layer. A project's own servers start only after you approve
  them, and again when the file changes. A crashed or slow server is an error result for that call; servers stop with
  the session. Not yet: OAuth sign-in, resources, `/mcp`.

- **`tool_search`** (CORE-116, D-103): pi's search over hidden (deferred) tools, BM25 over names, descriptions and
  parameters; the matches are declared from the next request on. It is declared only while there are hidden tools, so
  nothing changes without MCP servers.

- **Decision hooks for tools, skills and errors** (CORE-117, CORE-118, CORE-119; D-105 to D-107): `hooks.tools`
  declares the hidden tools a request needs before the model asks (falling back to the `tool_search` ranking when
  unsure); `hooks.skills` lists only the skills a session may need when there are more than 20; `hooks.errors`
  classifies failed tool calls and retries the temporary failures of tools that are safe to repeat, or adds a hint. All
  three are shadow by default. Every policy hook now has an implementation.

- **Tool selection eval** (CORE-121, `core/mcp/testdata/tooleval/REPORT.md`): 32 tools, 10 tasks, three setups. On
  local Qwen3 8B, declaring every tool passed 9/10 at 3,701 input tokens per run; `tool_search` alone 3/10; the
  shortlist 10/10, with every needed tool declared, at 870 tokens per run.

- **Cache warming** (CORE-115, D-108, `docs/context.md`): off by default; `promptCache.warm.maxSpendUsd` keeps the
  cached prefix warm while you are idle for less than the cache's lifetime (or typing in the TUI), within the limit.

- **Fixed on Windows** (CORE-123, D-109): the hard deny rules for removing or opening up the filesystem root and for
  writing to disk devices did not match, so those commands were asked about (or allowed in `off` mode) instead of
  refused: shell paths starting with `/` were rewritten with backslashes. Several tests that could not pass on Windows
  were fixed too; `go test ./...` passes there except a session timing budget.

- **Subagents and background jobs** (CORE-127, CORE-128; D-100; `docs/subagents.md`; from the `subagents-branch`, ported
  onto the permission layer): the `subagent` tool, pi's: one agent and task, several side by side (up to 8, four at a
  time) or a chain with `{previous}`, run by child agents with their own context that return a final report and a usage
  line. Agents are Markdown files in `$LARP_HOME/agents` and `.larp/agents` (project ones need your approval once per
  session) with a read-only built-in `scout` as the default; an agent can name a tier as its model. Children run under
  the parent's permission layer (mode, rules, grants, classifier), their questions come to your dialog titled
  `Subagent <name>:`, and they never get the tool themselves. Each child writes a session of its own that names the
  parent's (left out of `/resume` and `-c`), and its cost counts in the parent's totals. `bg_start`, `bg_output`,
  `bg_list` and `bg_kill` run shell commands in the background; `bg_start` is judged as `bash` is. New:
  `ToolContext.Approver`, `TaskOptions.Approver` and `Session`, `contract.TaskRunner`, `permission.Layer.ForChild`.
  Fixed on the way: `/new` reused one tool registry, which fails once an extension adds tools. `larp-rpc` does not offer
  the tool yet.

- **TUI fixes after the TUI-track merge:** a paste goes to the open input (the `/login` key prompt, a picker's filter)
  instead of the editor behind it, and nowhere while an approval question is open; switching to `auto` without a
  classifier set up says that it asks like `ask` mode.

- **Context eval** (Sprint 18, CORE-112; `core/internal/routeeval/README.md`): the routing eval's harness runs long
  sessions: a task may have several `prompts`, sent one after another to the same `larp-rpc`, and `hidden` acceptance
  tests kept out of the workspace until the check. Five such tasks (`testdata/longtasks`), five setups (baseline,
  eviction, decision compaction, both, eager eviction), a setup's own settings merged over the shared ones, and a
  context report: context size per call, cache hit ratio and misses, compactions, evictions, cost and pass rate.
  `TestContextEval` (build tag `eval`) runs it live. Results of the first run are in
  `core/internal/routeeval/CONTEXT_REPORT.md`: neither hook changed the pass rate, context size or cost, so both stay
  in shadow mode (D-099). Both evals now append each result as it comes, resume from the `results.jsonl` they find
  (a run of some setups or tasks keeps the others), and stop starting runs once the provider account is out of credits
  instead of retrying it as a network failure.

- **Sprint 18 review fixes** (D-098): eviction's batching count starts over after a compaction (it waited until the
  old turn count was passed), and a compaction cancelled while the `compact` hook's classifier is asked is recorded as
  `aborted` instead of panicking in the decision record (caught, but the record was lost). Eviction on a steering
  message, mid-run, is now a recorded decision. Eviction checks `minSavedTokens` against the `maxItems` results one
  call asks about, not all the old ones (it could ask about a batch too small to pass), and a cache miss on a request
  sent to another model than the agent's (the route hook) is priced at that model's cache-read price from the catalog
  (it counted reading as free).

- **Decision-model compaction** (Sprint 18, CORE-111; D-097; `docs/context.md`): the `compact` decision hook lets a
  classifier plan compaction message by message: keep, summarize or drop each message or tool group older than the
  recent tail, in batched calls. Summaries come from the Summary compactor, one call per run, or the digest. The plan
  goes through the engine's usual repair; a classifier that is down, an unusable plan or one that frees too little
  falls back to the agent's compactor with a warning. Shadow by default: the agent's compactor runs as before and both
  plans are recorded side by side. For extensions: `CompactionPrep.Compactor` in a `BeforeCompact` hook, and
  `compaction.Summary.SummarizeRun`.

- **Relevance eviction** (Sprint 18, CORE-110; D-096; `docs/context.md`): the `evict` decision hook replaces old tool
  output the assistant no longer needs with a one-line stub that names the tool and its arguments. One batched
  classifier call with a yes/no question per result, at the start of a run only (never in the middle of one, so the
  cached prefix stays still), at most every 5 turns, only for results older than the last 6 turns, and only when it
  saves enough to pay for rewriting the cache. Each eviction is a `context_edit` session entry, so resume and pi see
  the same view. Shadow by default (`hooks.evict`); `eviction` in `settings.json` sets the counts. For extensions:
  `RequestState.ContextEdits` makes a `PrepareRequest` hook's edit to a tool result permanent.

- **Cache stats** (Sprint 18, CORE-114; D-095): `usage` events carry `cache` (this call) and `cumulativeCache` (the run
  so far), `agent_end` carries the run's `cache`, and `get_session_stats` the session's: prompt, read and write tokens
  and the hit ratio. `larp -p --mode json` ends each run with the `agent_end` line. Absent when no prompt tokens were
  reported, so recorded streams still round-trip. Pi's cache-miss detection is ported too (`cache.Detector`,
  `cache.Waste`): a `usage` event carries `cacheMiss` when a call billed again more than 1024 tokens the previous call
  had cached (with the cost, the idle time and whether the model changed), `agent_end` and `get_session_stats` carry
  `cacheWaste` totals.

- **Prompt-cache breakpoints** (Sprint 18, CORE-113; D-094): `larp` and `larp-rpc` now mark the stable prefix of every
  request (the system prompt, the tools and the newest message) for providers that cache prompts. The hook is
  `core/cache`, the former `cachebreak` example, moved. `promptCache` in `settings.json` turns it off, sets the TTL
  (`5m` or `1h`) or leaves the newest message unmarked. Providers that do not cache never see the hints.

- **Bug bash** (Sprint 17, CORE-109): `larp` without `-p` now refuses to start the UI when stdout is not a terminal (it
  drew into files and pipes, and on Windows took over the console, which hung CI). `maxOutputTokens` in `settings.json`
  caps each response for the TUI and `larp-rpc` as `--max-output-tokens` does; the flag wins. CORE-126 (escalate a stuck
  run) written up.
- **Routing eval** (Sprint 17, CORE-108; D-093): `core/internal/routeeval` runs twelve small Go repository tasks (with
  protected tests and reference fixes) through `larp-rpc` over the RPC protocol under four setups (frontier only, mid
  only, mid with escalation, the full router) and reports pass rate, cost, tokens, turns, escalations and routed
  requests. Free-tier providers can be put behind a rate limiter with longer retries, and runs that end in a provider
  overload are run again. `TestRoutingEval` (build tag `eval`) runs it live; see `core/internal/routeeval/README.md`.
  Run 1 results are in `core/internal/routeeval/REPORT.md`.
- **`--max-output-tokens`** (`larp`, `larp-rpc`; `app.Config.MaxOutputTokens`, `rpc.Options.MaxOutputTokens`): caps each
  response's output tokens below the model's limit. Requests used to ask for the whole limit (pi does too), and
  OpenRouter reserves credit for it, so a small balance could not use a model with a large output limit. A cap above a
  model's limit is clamped to it.
- **Request router** (Sprint 17, CORE-107; D-092): the `route` decision hook picks the tier, and the tier's thinking
  level, for each request. On a user message (and a retry after a failure) it asks how hard the step is (`difficulty`,
  five levels; `thresholds.frontier` and `thresholds.mid`); a continuation stays on the run's model, and within a run it
  only moves up, to keep the prompt cache. A session on the frontier tier (after an escalation) is never routed down; a
  model picked outside the tiers is never routed. Routes are recorded as `model_change`. Shadow by default. See
  `docs/routing.md`.
- **Verify-then-escalate** (Sprint 17, CORE-106; D-091): the `escalate` decision hook checks each turn that did work, and
  the end of a run that did, with three questions (`ignored_failure`, `unrequested_changes`, `false_success`). A flag at
  or above its threshold switches the session from the small or mid tier to the frontier tier, sticky, with a note and
  one more turn when the run would otherwise end. Recorded as `model_change` plus a decision record. Shadow by default.
  See `docs/routing.md`.
- **Model tiers** (Sprint 17, CORE-105; D-090): `models.tiers` in `settings.json` names the `small`, `mid` and `frontier`
  models the routing hooks will choose between, each a `--model` reference (`"anthropic/claude-sonnet-5-5:high"`). A
  reference that does not resolve stops `larp` and `larp-rpc` with the resolver's message. A tier left out uses the
  session's model, with a warning when a routing hook is active. `larp --list-tiers` shows the tiers with context window
  and prices; `--model tier:mid` starts on a tier's model. The resolved tiers reach the decision layer as values
  (`decide/route`), so `decide` still does not import `settings`.
- **Gemini Decisions API backend** (Sprint 17, CORE-125): `type: "gemini"` in `decide.backends` asks Google's
  `gemini-decision-1` (`POST <url>/decisions`, key in `x-goog-api-key`; `url` and `model` default to Google's). It can be
  any tier of a hook, typically the middle one between a small local model and a large one. Usage is priced on input
  tokens; a request blocked by Google's safety filters fails with the filter's code, not retried. System One and Gemini
  now share their HTTP and answer handling (`classify/hosted.go`).
- **Permission modes and rules** (Phase 3, Sprint 16, CORE-100 and CORE-101; D-080, D-081; contract additions in
  [CONTRACTS_CHANGELOG.md](CONTRACTS_CHANGELOG.md)). **Behaviour change:** tool calls that are not reads now ask first
  (`--permission-mode ask`, the default). `larp -p` has no one to ask, so those calls are refused and the model is told;
  pass `--permission-mode off` (or `permissions.mode: "off"`) for the old behaviour, ideally in a sandbox. Reads inside the
  working directory and read-only shell commands never ask. `core/permission` adds hard deny rules that apply in every
  mode (recursive removal of the root, home or working directory, force pushes, `git reset --hard`, disk formatting,
  shutdown, writes outside the working directory), `permissions.allow` and `permissions.deny` in `settings.json` (a
  project's `.larp/settings.json` can only add deny rules), "allow always" grants that survive resuming a session, and
  RPC `set_permission_mode`. Shell commands are understood through the new `core/internal/bashparse` (pipes, lists,
  subshells, `$(...)`, `sudo`/`env`/`xargs` wrappers, `cd`, redirections, paths inside or outside the working directory),
  built on `mvdan.cc/sh/v3`.
- **Auto mode** (CORE-102; D-082): with `--permission-mode auto` and the `permission` hook `on` in `hooks.json`, a call
  that no rule settles is classified: its risk tier (`read`, `edit`, `exec`, `external`, `destructive`) and whether it is
  what the user asked for. `read`, `edit` and `exec` run; `external` and `destructive` ask (`actions.auto.<tier>` changes
  that); a call that looks like something the user did not ask for is asked about; an answer the classifier is unsure of
  counts as one tier riskier; a classifier that fails asks. The classifier never sees tool output or the assistant's
  text. In `shadow` mode the hook only logs what auto mode would have done, in any permission mode.
- **Shadow mode and the approval contract** (Phase 3, Sprint 15, CORE-095 to CORE-099; D-076 to D-079; contract
  additions in [CONTRACTS_CHANGELOG.md](CONTRACTS_CHANGELOG.md)): an on-device classifier backend for `llama-server`
  (`type: "llama-server"` in `decide.backends`; answers from the log-probabilities of single-token labels); the
  decision layer is wired into `larp` and `larp-rpc` (`decide.Load`, `decide.Setup`) with a `decision` event, and a
  `larp replay <session> --policy hooks.json` command (plus `scripts/plot-decisions.py`) that runs the hooks in shadow
  over a recorded session with no model; hooks can ask the user: a new `Ask` verdict, a host `Approver`, the
  `approval_request`/`approval_resolved` events, a dialog in the interactive TUI, pi's `extension_ui_request` over RPC
  (`--approval-timeout`), and `larp -p --approve-tty`. Behaviour is unchanged until a hook is implemented
  (Sprint 16): without an approver an ask blocks the call, and nothing asks yet.
- **Decision layer foundation** (Phase 3, Sprint 14, CORE-089 to CORE-094; D-072 to D-075; contract additions in
  [CONTRACTS_CHANGELOG.md](CONTRACTS_CHANGELOG.md), contract version still 2.0.0): classifier backends in
  `core/decide/classify` (a TypeSafe System One client, a chat-model fallback that asks for JSON, and a tiered
  classifier with confidence floors), the policy file `hooks.json` in `core/decide/policy` (user and project files, a
  project can only tighten), and decision records as `larp.decision` session entries in `core/decide/decisionlog`.
  `settings.json` takes `decide.backends`; `larp --show-policy` and `larp decisions <session>` are new; `larptest`
  has `MockClassifier`. No hook uses them yet (Sprint 15), so behaviour is unchanged.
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

- **Prompt editor** (TUI-008):
  - Multi-line editing: shift+enter, or ctrl+j where the terminal cannot tell shift+enter apart. The editor grows
    to 8 rows.
  - ↑/↓ walk the session's prompts.
  - While the agent works, alt+enter queues a follow-up; the queue is shown above the editor.
  - Typing `/` opens a completion menu of the commands and skills; tab or enter accepts.
- **Sessions in the TUI** (TUI-009): `/resume [id]` (a filterable list of this directory's sessions), `/new`,
  `/fork` (branch before an earlier message, which comes back in the editor) and `/name <text>`. `app.Runtime`
  switches the agent, keeping the model, the permission mode and increasing `seq`; each session keeps its own
  permission grants (D-089), and the new agent asks through the TUI's approval dialog like the first.
- **Footer and `/thinking`** (TUI-010):
  - A line under the status bar shows context use against the window, session cost, cache reads, tokens and the
    thinking level.
  - `/thinking [level]` sets the level, and ctrl+t cycles it.
  - Retries and compaction show in the status pill.

- **TUI decoupled from the CLI** (D-088): `core/app` builds the agent (settings, credentials, session, tools,
  prompt, compaction, skills, model, and the permission and decision layers) for both print mode and the TUI. The TUI
  moved to `core/cmd/larp/internal/tui` and only renders events and forwards input through `app.Runtime`.
- **`/model` in the TUI:** a filterable picker over every provider's models. Providers with a key come first, and the
  current model is marked. Choosing a model whose provider has no key asks for one. `/model provider/id[:level]`
  switches directly, and a reference the catalog lacks (`ollama/<model>`) can be typed. The choice is saved as
  `defaultProvider`/`defaultModel`.
- **Providers and credentials** (D-086): `/login [provider]` stores an API key in `$LARP_HOME/auth.json` (pi's shape,
  0600), and `/logout <provider>` removes it. A stored key wins over the environment variable. `larp-rpc` reads the
  same file. `larp` without any key now opens the TUI with a hint instead of exiting. Reading `auth.json` always asks
  (D-085, D-089), also when `LARP_HOME` or `--home` is a relative path (both binaries now make the home absolute).
  Opening a second home in one process no longer falls back to the first home's stored keys.
- **One approval engine** (D-089, merging `main` into Phase 3): the permission layer judges every tool call; the
  short-lived `core/approval` gate (D-087), its `risky` mode, `--approve`, `approvalMode` and `/approvals reset` are
  gone. The TUI's question shows what the call will do (the command, an edit as `-`/`+` lines, the start of a written
  file) with the permission layer's choices: allow once, allow always (the rule it names), or deny with a note.
  ⇧tab cycles `ask` → `auto` → `off`; `/permissions [ask|auto|off|save]` (or `/approvals`) sets the mode or saves it
  as `permissions.mode`.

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
