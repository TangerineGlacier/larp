# CORE-121: Tool selection eval

Labels: `core`, `area:tools`, `sprint-20`, `must-have`, `points:3`

## Description

Measure D3: does the shortlist keep the right tools and save tokens?

## Acceptance criteria

- [x] With 30+ deferred tools (MCP and synthetic): recall of the tools the task needed, tokens saved, pass rate vs all tools declared (`core/mcp/tooleval_test.go`)
- [x] Results in the Sprint 20 review (run 1: `core/mcp/testdata/tooleval/REPORT.md`, local Qwen3 8B)

## Details

- **Sprint:** 20 (MCP and Phase 3 close (PLAN D3))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-117, CORE-120
- **Blocks:** CORE-122
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-121:`
