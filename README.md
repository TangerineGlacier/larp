# L.A.R.P.

A minimal, extensible coding-agent harness, written in Go on the [Charm](https://charm.sh) ecosystem.

This repository holds the **core engine** (`core/`): the agent loop, tools, sessions, the event stream, real model
providers through Bifrost, the `larp` and `larp-rpc` binaries, and the contracts that the TUI, routing, caching,
benchmarking and web-UI workstreams build against.

- Architecture: [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)
- Sprint plan and tickets: [`docs/SPRINT_PLAN.md`](docs/SPRINT_PLAN.md), [`docs/tickets/`](docs/tickets/)
- Contracts for teammates: [`docs/contracts.md`](docs/contracts.md), [`docs/events.md`](docs/events.md),
  [`docs/rpc.md`](docs/rpc.md), [`docs/extensions.md`](docs/extensions.md)
- Performance budgets and measurements: [`docs/perf.md`](docs/perf.md)
- Decisions: [`DECISIONS.md`](DECISIONS.md)

## Quick start

```bash
cd core
go run ./examples/minimal                          # a scripted run, one styled line per event
go run ./examples/minimal -scenario fix-bug        # read, edit and test a real Go package (see -h for all)
go run ./examples/tea                              # the same engine inside a Bubble Tea program
go run ./cmd/larp-rpc --mock examples/scripts/hello.json --cwd . --memory   # JSON-lines RPC on stdin/stdout
go run ./cmd/larp -p --mock examples/scripts/hello.json "look around"         # the CLI, scripted
```

No API key is needed: the demos use `larptest.MockProvider`, which replays a scripted model. With a key, `larp` runs a
real model (PLAN M4):

```bash
export ANTHROPIC_API_KEY=...
larp -p "fix the failing test"                       # prints the final answer
larp -p --model sonnet:high --mode json "…"          # every event as a JSON line
git diff | larp -p "review this diff"                # piped input joins the first message
larp -c -p "now update the docs"                     # continue the latest session in this directory
larp --resume                                        # choose a session of this directory to resume
larp --resume <id>                                   # resume one by ID (or .jsonl path)
```

Without `-p`, `larp` opens the interactive TUI. `/model` picks a model, and `/login <provider>` stores an API key in
`$LARP_HOME/auth.json`, which takes precedence over the environment variable. Before a tool call changes anything, the
permission layer decides whether to ask ([`docs/permissions.md`](docs/permissions.md)); when it does, the TUI shows the call (the command, an
edit's `-`/`+` lines) and you answer **y** (allow once), **a** (allow always: the rule shown, such as `bash(npm test)`)
or **n** (deny, with an optional note to the model). ⇧tab or `/permissions ask|auto|off` changes the mode for the
session, and `/permissions save` makes it the default. `/larp` writes the project's `AGENTS.md`; `/resume`, `/new`, `/fork`, `/name`, `/compact` and `/export` manage sessions
(grants stay with the session they were given in), and `/thinking` (or ctrl+t) sets the thinking level. shift+enter
adds a line, ↑/↓ recall earlier prompts, and `/` opens a completion menu. esc or ctrl+c stops a run; ctrl+c twice
quits; ctrl+g writes the prompt in `$EDITOR`; `!command` runs a shell command (`!!` keeps it from the model). `/help` lists the rest.

Skills (the Agent Skills format) are found in `$LARP_HOME/skills` and `.agents/skills` from the repository root down
to the working directory; the model sees their names and descriptions and reads a skill with `read` when it needs it,
and `larp -p "/skill:<name> …"` sends one directly.

The decision layer (Phase 3, under construction) is configured in two files. `$LARP_HOME/settings.json` names the
classifier backends under `decide.backends` (a System One server or a chat model, with its URL and key), and
`$LARP_HOME/hooks.json` says, per hook, its mode (`off`, `shadow`, `on`), which backends to try and the confidence
floors; a project's `.larp/hooks.json` can only make that stricter. `larp --show-policy` prints the policy as loaded,
and `larp decisions <session>` exports a session's decision records as JSON lines. `larp replay <session> --policy
hooks.json` runs the hooks in shadow mode over a recorded session, with the recorded replies as the model and the
recorded tool results as the tools, and writes the decisions as JSON lines for `scripts/plot-decisions.py`. A backend can
also be a running `llama-server` (`"type": "llama-server"`). The first hook that acts is `permission` (auto mode,
below); the others arrive in Sprints 17 to 19 (`docs/SPRINT_PLAN.md`, D-072 to D-082).

A hook can ask the user before a tool call runs. The interactive TUI shows a dialog (allow once, allow always, deny with
a note), `larp-rpc` sends pi's `extension_ui_request` (see `docs/rpc.md`), `larp -p --approve-tty` asks on the
terminal, and with none of those the call is refused and the model is told it needs approval.

Which calls ask is the permission mode (`--permission-mode ask|auto|off`, or `permissions.mode` in `settings.json`; RPC
`set_permission_mode`). The default, `ask`, runs reads inside the working directory and read-only shell commands
(`ls`, `git status`, `grep`, ...) without asking and asks about everything else, so **`larp -p` refuses a command that
changes things unless you pass `--approve-tty` or `--permission-mode off`**. `permissions.allow` and `permissions.deny`
list rules by tool and, for bash, command prefix (`"bash(go test)"`, `"edit"`, `"bash(curl)"`); "allow always" in the
dialog adds a rule for the rest of the session. Some commands are refused in every mode, `off` included: recursive removal
of the root, home or working directory, force pushes, `git reset --hard`, disk formatting, shutdown, and writes outside
the working directory (`permissions.allowWritesOutsideCWD` lifts the last). A project's `.larp/settings.json` can add
deny rules and nothing else (D-081).

**Auto mode.** With `--permission-mode auto` and `"permission": {"mode": "on", "tiers": ["local"]}` in `hooks.json`, a
tool call that no rule settles is classified instead of asked: its risk tier (`read`, `edit`, `exec`, `external`,
`destructive`) and whether it is what you asked for. `read`, `edit` and `exec` run; `external` and `destructive` ask, as
does anything that does not look like what you asked for; a classifier that is down asks too. The policy changes the
defaults (`actions.auto.<tier>`, `thresholds.intent_mismatch`, `floors`), and the hook's `shadow` mode only logs what auto
mode would have done while `ask` acts. The classifier sees the call, the command's analysis and your last few messages,
never tool output or the model's own text (D-082).

`/settings` in the TUI changes the common settings and saves them to `$LARP_HOME/settings.json`. The TUI follows the terminal's background (a Catppuccin Latte palette on light ones); `LARP_THEME=light` or `dark`
chooses one. While the TUI runs, logs go to `$LARP_HOME/logs/larp.log` (`-v` for debug output) and warnings also show in the status
bar; print mode logs to stderr.

Local models need no setup: start llama.cpp (`llama serve -hf <model>`, or `llama-server`), LM Studio or Ollama and its
models show in `/model` as `llamacpp/…`, `lmstudio/…` and `ollama/…`, with no key. larp asks each server at start
what it serves and, for llama.cpp and LM Studio, the context size it runs at. `LLAMACPP_HOST`, `LMSTUDIO_HOST` and
`OLLAMA_HOST` (`host:port`) point at another address; `LARP_NO_LOCAL_DISCOVERY=1` stops the probes. A model that
reports no context window is compacted at `compaction.defaultContextWindow` (128k by default), so a long session
never grows without bound.

Any OpenAI-compatible server (a proxy, vLLM, LM Studio, a company gateway) can be added from the TUI with `/providers`:
its name, address and key (or none, for a local server), then the model (optional: left empty, larp takes every model
the server lists and you choose in `/model`), then options for its models (context window, output limit, reasoning,
images, the key's variable), where an empty answer keeps larp's default. It is saved and in `/model` at once, and the
same list edits, changes the models of, and removes providers. They live under `providers` in
`$LARP_HOME/settings.json`, which can also be edited by hand:
`{"providers": {"lm-studio": {"baseUrl": "http://localhost:1234/v1", "keyless": true, "models": ["qwen3-coder-30b"]}}}`.
A model is an ID or `{"id", "name", "contextWindow", "maxTokens", "reasoning", "images"}`; a provider that takes a key reads
`apiKeyEnv` (default `LARP_<NAME>_API_KEY`) or the key `/login <name>` stores. It then appears in `/model` and `/login`
and resolves like a built-in one, in the TUI and in `larp-rpc`.

The models larp knows come from [models.dev](https://models.dev) over pi's catalog (D-101): a snapshot built in, the
copy cached in `$LARP_HOME/cache`, and a background refresh by the TUI on the first use of a day and every 8 hours
after (also while it stays open). The request
carries nothing about you; `LARP_NO_MODELS_FETCH=1` turns it off and `LARP_MODELS_URL` points at a mirror.

The model is `--model` (`provider/id`, a bare id or part of one, with an optional `:thinking-level`), else the resumed
session's, else `$LARP_HOME/settings.json`, else pi's default for the first provider with a key. Each response may use
the model's whole output limit unless `--max-output-tokens` or `maxOutputTokens` in `settings.json` caps it; OpenRouter
reserves credit for the whole limit, so a small balance needs a cap. `models.tiers` in `settings.json`
names the models the routing hooks choose between (`{"small": "…", "mid": "…", "frontier": "…"}`, each a `--model`
reference); `larp --list-tiers` shows them with context window and prices, and `--model tier:mid` starts on one. The
`escalate` hook moves a session from the small or mid tier to the frontier tier when a check of its work finds a problem
and the `route` hook picks a tier for each
request by how hard the step looks (`docs/routing.md`), and evicts old tool output nobody needs any more (`docs/context.md`). Using the engine from
Go takes a provider and a prompt:

```go
a, err := agent.New(agent.Options{
    Provider: provider,                                   // any contract.Provider
    Tools:    reg,                                        // tool.NewRegistry(builtin.All(builtin.Options{})...)
    Env:      env, CWD: env.CWD(), Files: execenv.NewTracker(), // env, _ := execenv.NewLocal(dir)
})
run, err := a.PromptText(ctx, "Fix the failing test.")
for ev := range run.Events() { /* render */ }
res := run.Wait() // res.Reason, res.FinalMessage, res.Usage
```

The Go snippets in the docs have runnable counterparts as `Example` tests in each package (for example `go doc -all ./core/agent`), so they cannot drift from the code.

## Integrating with the engine

Each workstream builds against the `contract` package and the documents below. Everything is versioned by
`contract.ContractVersion` (changes: [`CONTRACTS_CHANGELOG.md`](CONTRACTS_CHANGELOG.md)).

| Workstream | Start here | You implement or use |
|---|---|---|
| **TUI** (Bubble Tea) | [`docs/events.md`](docs/events.md), `core/cmd/larp/internal/tui` | `app.Open` assembles the agent, and the TUI works only through the `app.Runtime` it returns: the model (`SwitchModel`, `Models`), keys (`SetAPIKey`, `Providers`) and the permission mode (`PermissionMode`, `SetPermissionMode`, `SavePermissionMode`). Questions come as `teabridge.ApprovalRequestMsg` once `rt.Agent().SetApprover(teabridge.NewApprover(program))` is set; answer with the message's `Reply`. Events come through `teabridge.Subscribe(rt.Agent())`: return `sub.Next()` from `Init` and after every `teabridge.EventMsg`. Drive the agent with `Prompt`, `Steer`, `Abort`, `Compact`. |
| **Model provider** | [`docs/contracts.md`](docs/contracts.md) ("Provider"), `core/bifrostx` | Real providers already ship in `core/bifrostx` (Bifrost: Anthropic, OpenAI, Google and six more; D-061), with models from `core/catalog`. Routing builds on the `PrepareRequest` and `FinishTurn` hooks (D-062, D-065). A new provider is a `contract.Provider` that streams `Stream*` events, maps errors to `ProviderError` codes (`context_overflow` makes the engine compact and retry), and registers with `contract.RegisterProvider`; test it against scripted requests from `larptest`. |
| **Prompt caching** | [`docs/extensions.md`](docs/extensions.md) | On by default: `core/cache` is an `Extension` with a `TransformContext` hook that sets `CacheHint`s, and `bifrostx` sends them to Anthropic as `cache_control`. `promptCache` in `settings.json` turns it off or sets the TTL. Hints reach the provider, never the session. |
| **Benchmarking** | [`docs/contracts.md`](docs/contracts.md) ("Headless API"), [`docs/perf.md`](docs/perf.md) | `headless.RunTask` runs one task and returns events, usage, tool-call count, duration and end reason; it never returns an error. |
| **Web UI** | [`docs/rpc.md`](docs/rpc.md) | Run `larp-rpc` and speak JSON lines; `core/rpc/testdata/conformance` is a language-neutral test suite for your client. |

## Developing

Requirements: Go 1.27.4 or newer: Bifrost requires 1.27.3, and 1.27.4 fixes a `net/http` vulnerability our code reaches (D-025, D-061). An older local Go works too: with the default `GOTOOLCHAIN=auto`, the go command
downloads the version `core/go.mod` asks for.

| Command | What it does |
|---|---|
| `make check` | Formatting check (gofumpt, goimports), golangci-lint (incl. depguard layering), `go vet`, build |
| `make test` | `go test -race ./...`, including the architecture tests in `core/internal/archtest` |
| `make vulncheck` | govulncheck on `core` (known vulnerabilities reachable from the code) |
| `make cover` | Tests with coverage, then `covercheck` enforces the thresholds in `core/coverage.json` |
| `make fmt` | Apply formatting |
| `make run-example` | Run `core/examples/minimal` |

golangci-lint is pinned in `tools/go.mod` and built into `bin/` on first use. The `tools` module is deliberately
not part of `go.work`, so the linter's dependencies never change the versions `core` is built and tested with.

### Refreshing the model catalog

`core/catalog/models.json` is pi's model catalog (context windows, limits, prices), exported from a pinned
`@earendil-works/pi-ai` release. Never edit it by hand. To refresh it:

1. Pick a release (`npm view @earendil-works/pi-ai versions`), ideally the one matching the pi commit you are
   aligning with, and read its checksum: `npm view @earendil-works/pi-ai@<version> dist.integrity`.
2. Set `PI_AI_VERSION` and `PI_AI_INTEGRITY` at the top of `scripts/export-pi-catalog.ts`.
3. From the repository root: `node scripts/export-pi-catalog.ts` (Node 22.6 or newer, or `bun`). It checks the
   package's sha512 and every data file against the release's own SHA-256 manifest, and executes nothing from the
   package.
4. Review the diff of `models.json`, then `make test`.

### Skipping tests

A test may skip only for one of these reasons, and must say which (`internal/archtest` rejects a skip without a
reason outside fuzz targets):

- **Not applicable on this OS**, e.g. POSIX signals on Windows.
- **An optional tool is missing** (git, the go command, a POSIX shell such as Git Bash on Windows). Use
  `larptest.SkipMissing`: CI sets `LARP_CI=1`, which turns these skips into failures, because CI provides every
  tool. ripgrep is the exception: CI removes it on macOS on purpose, so the Go fallback runs end to end there. Tests set `LARP_NO_DOWNLOAD=1`, so they never download ripgrep or fd (see ARCHITECTURE §6).
- **Symlinks are unavailable** (Windows without developer mode).
- **`-short`**, for tests that build binaries or measure timing.
- **Opt-in container tests**: `execenv/docker` needs a container named by `LARP_TEST_DOCKER`. To run them, and the
  whole built-in tool suite through `docker exec`:

  ```bash
  docker run -d --name larp-test -v "$TMPDIR":"$TMPDIR" golang:1.27.4 sleep infinity   # macOS: mount /private/var/folders
  docker exec larp-test sh -c 'apt-get update -q && apt-get install -y -q ripgrep procps'
  cd core && LARP_TEST_DOCKER=larp-test go test ./execenv/docker ./tool/builtin
  ```

Anything else (a known bug, a flaky test) needs a linked issue in the skip message.

Every package that starts goroutines checks for leaks in `TestMain`:

```go
func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }
```
