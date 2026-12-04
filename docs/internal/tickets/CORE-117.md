# CORE-117: Tool shortlist (PrepareRequest)

Labels: `core`, `area:tools`, `sprint-19`, `must-have`, `points:5`

## Description

PLAN D3: pick the active tools for a step with the decision layer, falling back to BM25 when confidence is low.

## Acceptance criteria

- [x] Per-tool Bool (or one Choice for small sets) over the user's request and recent turns
- [x] Low confidence falls back to `tool_search` ranking; built-in core tools stay active
- [x] Changes are add-only within a run (RequestState notes: swapping moves the cached prefix)
- [x] Shadow by default; decision records name the tools chosen and dropped

## Details

- **Sprint:** 19 (Caching and tool selection (PLAN D2, D3))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096, CORE-116
- **Blocks:** CORE-121
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-117:`
