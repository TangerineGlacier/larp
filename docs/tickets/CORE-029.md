# CORE-029: Edit engine: exact multi-edit, replaceAll, atomic, BOM/EOL/trailing-newline preservation

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:5`

## Description

Pure function `applyEdits(original: string, edits) → {ok, content, changes} | {ok:false, error}` with no I/O. All matching is against the original content.

## Acceptance criteria

- [ ] BOM detected, stripped for matching, restored on output
- [ ] EOL detected (LF / CRLF / majority for mixed); `oldText`/`newText` normalized to LF for matching; output re-encoded with the file's EOL; mixed files: unchanged lines keep their original ending
- [ ] Trailing newline presence preserved exactly (both directions)
- [ ] 0 matches → not-found error (hint via CORE-030); >1 match without `replaceAll` → error with count and line numbers
- [ ] Overlapping edits rejected with both edits' indices; empty `oldText` rejected
- [ ] `replaceAll: true` replaces every occurrence and reports the count
- [ ] All-or-nothing: any failing edit → no content change
- [ ] `oldText === newText` → error `no change`
- [ ] Property tests: for random files and edits, round-trip edit→inverse edit restores original bytes (CRLF, BOM, unicode)

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-019
- **Blocks:** CORE-030, CORE-031
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-029:`
