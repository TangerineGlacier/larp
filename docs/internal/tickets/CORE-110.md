# CORE-110: Relevance-based eviction of old tool output

Labels: `core`, `area:context`, `sprint-18`, `must-have`, `points:5`

## Description

PLAN D2: score old tool outputs and file reads for relevance to the current step (one Bool per item, batched) and replace low scorers with a one-line stub.

## Acceptance criteria

- [x] Runs in `PrepareRequest` on items older than the last N turns; a stub names the tool, its arguments and how to get the content back
- [x] Each eviction is persisted as a `context_edit` entry, so resume and pi see the same view
- [x] Never evicts above the last cache breakpoint within a run; evictions are batched to happen at most once every K turns, so the cached prefix moves rarely
- [x] Pinned messages and the last tool group are never evicted
- [x] Shadow by default; tests for persistence, breakpoint safety and batching

## Design notes (as built)

- **As built (D-096):** `RequestState.ContextEdits` (the engine applies and persists them, `agent/contextedit.go`) and the
  `evict` hook (`core/decide/evict.go`, `docs/context.md`). "Never above the last breakpoint within a run" is kept by
  evicting only on the first request of a run. Tests: `TestEvictOldToolOutput`, `TestEvictShadow`,
  `TestEvictThreshold`, `TestEvictNeverMidRun` (breakpoint safety), `TestEvictIsBatched` (batching),
  `TestEvictNeverTouches` (pinned, stubs, the last tool group), `TestEvictNeedsEnoughToSave`, `TestEvictMaxItems`,
  `TestEvictClassifierFailure`, `TestEvictThroughTheAgent` (persistence: the session's `context_edit` entries and a
  rebuilt context) and, for the engine, `TestContextEditsArePermanent` and `TestContextEditsThatCannotApplyAreSkipped`.
- **Sprint 18 review (D-098):** a steering or follow-up message counts as the start of a run, so an eviction can
  happen mid-run on one; the rule that holds is "never between requests the model makes by itself". The batching count
  now starts over after a compaction (`TestEvictAfterCompaction`).
- Not measured yet: whether the classifier evicts the right things. That is CORE-112.

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-096
- **Blocks:** CORE-112
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-110:`
