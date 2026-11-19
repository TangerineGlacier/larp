# CORE-110: Relevance-based eviction of old tool output

Labels: `core`, `area:context`, `sprint-18`, `must-have`, `points:5`

## Description

PLAN D2: score old tool outputs and file reads for relevance to the current step (one Bool per item, batched) and replace low scorers with a one-line stub.

## Acceptance criteria

- [ ] Runs in `PrepareRequest` on items older than the last N turns; a stub names the tool, its arguments and how to get the content back
- [ ] Each eviction is persisted as a `context_edit` entry, so resume and pi see the same view
- [ ] Never evicts above the last cache breakpoint within a run; evictions are batched to happen at most once every K turns, so the cached prefix moves rarely
- [ ] Pinned messages and the last tool group are never evicted
- [ ] Shadow by default; tests for persistence, breakpoint safety and batching

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096
- **Blocks:** CORE-112
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-110:`
