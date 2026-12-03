# CORE-008: MockProvider: scripted responses, tool calls, errors, delays, pause points

Labels: `core`, `area:testing`, `sprint-0`, `must-have`, `points:5`

## Description

A `contract.Provider` in `larptest` that replays scripted turns. Used by every engine test and by teammates building UIs without API keys. Fluent builders: `larptest.Turn().Text("hi").ToolCall("read", `{"path":"a"}`)`.

## Acceptance criteria

- [ ] `larptest.NewMockProvider(script ...TurnScript)` or `WithScriptFunc(func(req *contract.Request, call int) TurnScript)`
- [ ] Text chunked into configurable delta sizes; tool args streamed as JSON fragments; thinking with signature
- [ ] Can emit usage, retry, error (any code), max_tokens, malformed args JSON, close-without-terminal, and an out-of-range index
- [ ] Per-event delay and `PauseAt(kind, n) <-chan struct{}` + `Resume()` for deterministic abort tests (no sleeps)
- [ ] Honours ctx: stops and closes the channel promptly; goleak-clean
- [ ] `Requests()` returns deep copies of every `Request` received (to assert cache hints and context)
- [ ] `LoadScript(path)` reads JSON scripts for `larp-rpc --mock`
- [ ] ≥ 95% coverage on the mock itself

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-005
- **Blocks:** CORE-009, CORE-013, CORE-054
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-008:`
