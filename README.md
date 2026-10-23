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

## Developing

Requirements: Go 1.26 or newer. An older local Go works too: with the default `GOTOOLCHAIN=auto`, the go command
downloads the version `core/go.mod` asks for.

| Command | What it does |
|---|---|
| `make check` | Formatting check (gofumpt, goimports), golangci-lint (incl. depguard layering), `go vet`, build |
| `make test` | `go test -race ./...`, including the architecture tests in `core/internal/archtest` |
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

Anything else (a known bug, a flaky test) needs a linked issue in the skip message.

Every package that starts goroutines checks for leaks in `TestMain`:

```go
func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }
```
