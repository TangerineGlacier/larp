# CORE-019: Truncation helpers: head, tail, head+tail, line cap

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:2`

## Description

Shared output limiting for read, bash, grep. Byte limits never split a UTF-8 sequence.

## Acceptance criteria

- [ ] `TruncateHead`, `TruncateTail`, `TruncateHeadTail(head, tail, maxBytes)`, `TruncateLine(maxRunes)`
- [ ] Result reports kept/total lines and bytes, and the first omitted line
- [ ] Never splits a rune (emoji, CJK, combining marks tests); `\r\n` handled
- [ ] Fuzz test: output ≤ limit and valid UTF-8 for any valid input

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-001
- **Blocks:** CORE-020, CORE-025, CORE-029, CORE-032
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-019:`
