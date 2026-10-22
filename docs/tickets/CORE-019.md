# CORE-019: Truncation utilities: head, tail, head+tail, line cap

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:2`

## Description

Shared output-limiting helpers used by read, bash and grep. Byte limits are UTF-8 aware and never split a code point.

## Acceptance criteria

- [ ] `truncateHead`, `truncateTail`, `truncateHeadTail(headLines, tailLines, maxBytes)`, `truncateLine(maxChars)`
- [ ] Result reports `truncated`, kept/total lines and bytes, and the first omitted line number
- [ ] Never splits a UTF-16 surrogate pair or a UTF-8 multi-byte sequence (emoji, CJK tests)
- [ ] Handles CRLF input without counting `\r` as content
- [ ] Property test: output bytes ≤ limit for random inputs

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-001
- **Blocks:** CORE-020, CORE-025, CORE-029, CORE-032
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-019:`
