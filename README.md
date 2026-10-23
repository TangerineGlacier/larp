# L.A.R.P.

A minimal, extensible coding-agent harness, written in Go on the [Charm](https://charm.sh) ecosystem.

This repository holds the **core engine** (`core/`): the agent loop, tools, sessions, the event stream, and the
contracts that the TUI, provider, caching, benchmarking and web-UI workstreams build against.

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
```

No API key is needed: the demos use `larptest.MockProvider`, which replays a scripted model. Using the engine from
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
| **TUI** (Bubble Tea) | [`docs/events.md`](docs/events.md), `core/examples/tea` | `teabridge.Subscribe(agent)` turns engine events into `tea.Msg`s: return `sub.Next()` from `Init` and after every `teabridge.EventMsg` in `Update`; `teabridge.Coalesce` merges text deltas to cut redraws. Drive the agent with `Prompt`, `Steer`, `FollowUp`, `Abort`, `Compact`; sessions come from `session.NewJSONL`. |
| **Model provider** | [`docs/contracts.md`](docs/contracts.md) ("Provider") | A `contract.Provider` that streams `Stream*` events, maps errors to `ProviderError` codes (`context_overflow` makes the engine compact and retry), and registers itself with `contract.RegisterProvider`. Test it against scripted requests from `larptest`. |
| **Prompt caching** | [`docs/extensions.md`](docs/extensions.md) | An `Extension` with a `TransformContext` hook that sets `CacheHint`s; `core/examples/extensions/cachebreak` is a starting point. Hints reach the provider, never the session. |
| **Benchmarking** | [`docs/contracts.md`](docs/contracts.md) ("Headless API"), [`docs/perf.md`](docs/perf.md) | `headless.RunTask` runs one task and returns events, usage, tool-call count, duration and end reason; it never returns an error. |
| **Web UI** | [`docs/rpc.md`](docs/rpc.md) | Run `larp-rpc` and speak JSON lines; `core/rpc/testdata/conformance` is a language-neutral test suite for your client. |

## Developing

Requirements: Go 1.26.10 or newer (the first 1.26 release without known vulnerabilities in the code paths L.A.R.P. uses). An older local Go works too: with the default `GOTOOLCHAIN=auto`, the go command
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

### Skipping tests

A test may skip only for one of these reasons, and must say which (`internal/archtest` rejects a skip without a
reason outside fuzz targets):

- **Not applicable on this OS**, e.g. POSIX signals on Windows.
- **An optional tool is missing** (git, the go command, a POSIX shell such as Git Bash on Windows). Use
  `larptest.SkipMissing`: CI sets `LARP_CI=1`, which turns these skips into failures, because CI provides every
  tool. ripgrep is the exception: CI removes it on macOS on purpose, so the Go fallback runs end to end there.
- **Symlinks are unavailable** (Windows without developer mode).
- **`-short`**, for tests that build binaries or measure timing.
- **Opt-in container tests**: `execenv/docker` needs a container named by `LARP_TEST_DOCKER`. To run them, and the
  whole built-in tool suite through `docker exec`:

  ```bash
  docker run -d --name larp-test -v "$TMPDIR":"$TMPDIR" golang:1.26 sleep infinity   # macOS: mount /private/var/folders
  docker exec larp-test sh -c 'apt-get update -q && apt-get install -y -q ripgrep procps'
  cd core && LARP_TEST_DOCKER=larp-test go test ./execenv/docker ./tool/builtin
  ```

Anything else (a known bug, a flaky test) needs a linked issue in the skip message.

Every package that starts goroutines checks for leaks in `TestMain`:

```go
func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }
```
