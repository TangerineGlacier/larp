# CORE-015: Agent public API: New, Prompt/Continue, State, TransformContext option, logging

Labels: `core`, `area:agent`, `sprint-1`, `must-have`, `points:3`

## Description

The `agent.Agent` surface used by every consumer, plus the single-function `TransformContext` option so caching can start early. Engine logging goes through `*slog.Logger` (Charm's `log` plugs in as the handler).

## Acceptance criteria

- [ ] `agent.New(opts Options) (*Agent, error)`; `Prompt(ctx, content) (*Run, error)` where `Run` has `ID`, `Events()`, `Wait() RunResult`
- [ ] `Prompt` while running → `ErrBusy`
- [ ] `State()` returns a deep copy: messages, running flag, pending tool call IDs, usage, model info
- [ ] `Options.TransformContext` called before each provider call with a deep copy; output sent; agent state unchanged (via `MockProvider.Requests()`)
- [ ] `CacheHint` on messages, blocks, system parts and tool specs reaches the provider untouched
- [ ] `SetProvider` between runs; `Options.Logger *slog.Logger` (default discard)
- [ ] Doc comment on every exported identifier

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-014
- **Blocks:** CORE-016, CORE-045
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-015:`
