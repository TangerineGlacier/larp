# CORE-042: Compaction hook + Digest compactor; full history kept on disk

Labels: `core`, `area:context`, `sprint-6`, `must-have`, `points:5`

## Description

Wire `Compactor` into the loop (threshold, `context_overflow`, manual), choose safe cut points, persist a `CompactionEntry`, ship the deterministic default.

## Acceptance criteria

- [ ] Cut points never separate a tool call and its result (fuzz/property test over random transcripts)
- [ ] `CompactionStart`/`End` events; `CompactionEntry`; all prior entries still on disk
- [ ] Context after = `[summary, kept…]` (asserted via `MockProvider.Requests()`)
- [ ] `context_overflow` → compact + retry once; second overflow → fatal
- [ ] Digest lists user requests, files read/written/edited, commands + exit codes, last assistant text; bounded
- [ ] Abort during compaction changes nothing; `nil` result → continue + warning

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-041, CORE-038
- **Blocks:** CORE-043
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-042:`
