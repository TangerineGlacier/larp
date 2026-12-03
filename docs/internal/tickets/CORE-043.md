# CORE-043: Summary compactor: LLM summary with digest fallback

Labels: `core`, `area:context`, `sprint-6`, `should-have`, `points:3`

## Description

Ask the provider to summarize the dropped turns; fall back to Digest on error, cancel, or over-length.

## Acceptance criteria

- [ ] Structured prompt (goal, decisions, files, open tasks); capped output
- [ ] Usage reported in a `UsageReport` tagged as compaction
- [ ] Fallback with a non-fatal `ErrorEvent`

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-042
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-043:`
