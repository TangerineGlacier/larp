# CORE-029: Edit engine (internal/textedit): multi-edit, replaceAll, all-or-nothing, BOM/EOL/trailing newline

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:5`

## Description

Pure function `Apply(original []byte, edits []Edit) (Result, error)` with no I/O. All matching is against the original content.

## Acceptance criteria

- [ ] BOM detected, stripped for matching, restored
- [ ] EOL detected (LF / CRLF / majority for mixed); matching in LF space; output re-encoded; unchanged lines keep their original endings in mixed files
- [ ] Trailing-newline presence preserved exactly
- [ ] 0 matches → not-found error (hint via CORE-030); > 1 without `replaceAll` → error with count and line numbers
- [ ] Overlapping edits rejected naming both indices; empty `oldText` rejected; `oldText == newText` rejected
- [ ] `replaceAll` replaces every occurrence and reports the count
- [ ] All-or-nothing
- [ ] `FuzzApplyInverse`: edit then inverse edit restores original bytes (CRLF, BOM, unicode corpora seeded)

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-019
- **Blocks:** CORE-030, CORE-031
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-029:`
