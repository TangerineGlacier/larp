# CORE-116: tool_search over deferred tools (BM25)

Labels: `core`, `area:tools`, `sprint-19`, `must-have`, `points:3`

## Description

Port pi's `tool_search`: deferred tools are not declared; the model finds them by search and activates them.

## Acceptance criteria

- [x] BM25 over name, description and parameter names of deferred tools
- [x] Calling `tool_search` adds the top results to the active set through the existing deferred-tool mechanism (D-062)
- [x] Tests for ranking and activation; the active set only grows within a run, to keep the cache

## Details

- **Sprint:** 19 (Caching and tool selection (PLAN D2, D3))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-117, CORE-120
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/extensions/tool-search/`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-116:`
