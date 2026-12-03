# CORE-073: Edit: apply pi's fuzzy matches

Labels: `core`, `area:tools`, `sprint-11`, `must-have`, `points:5`

## Description

Port pi's fuzzy edit (`core/tools/edit-diff.ts`) (D-058), keeping larp's hints for total misses.

## Acceptance criteria

- [x] Exact match first; otherwise match in pi's normalized space (NFKC, trailing whitespace, quotes, dashes, special spaces) and apply
- [x] Untouched lines copied byte-for-byte from the original, including line endings (pi `d448c51e2`), BOM and trailing newline
- [x] Duplicate check runs in normalized space, as pi's does
- [x] When even the fuzzy match fails, the error carries larp's hints (D-042)
- [x] `Details` records that a fuzzy match was used, for UIs
- [x] pi's edit-diff tests ported; existing fuzz targets still pass

## Status (2026-11-12, uncommitted)

Done. `textedit.Apply` matches exactly when every edit can; if any edit cannot, every edit is matched in pi's normalized space (NFKC, trailing whitespace, curly quotes, Unicode dashes, special spaces) and the lines each edit touches are rewritten from the normalized text (pi's `widenReplacementsToLines`),
with overlapping line ranges merged and every other line, the BOM and the file's line endings kept byte for byte; new lines take the ending of the line where the match starts (as pi), and the trailing-newline state is restored. Uniqueness is judged in normalized space either way (pi's `countOccurrences`):
an oldText unique as written is refused when a lookalike exists, with a message that says so; `replaceAll` is kept as a larp extra. When even the fuzzy match misses, the error is `not_found` and the tool adds larp's hint (D-042). `Result.Fuzzy` becomes `EditDetails.fuzzyMatch` and a sentence in the result text; the tool description tells the model about it.
Tests: `internal/textedit/fuzzy_test.go` (each normalization, untouched lines and CRLF/BOM/newline, all edits in normalized space, duplicates and misses, no-change, helpers) and pi's own cases ported in `tool/builtin/edit_test.go` (trailing whitespace, fullwidth punctuation, compatibility forms, curly quotes, dashes, NBSP, prefer exact, duplicates, multi-edit, the nearby-line and
untouched-lines cases); the existing fuzz target (`FuzzApplyInverse`) was given the new uniqueness precondition and ran 9M executions clean; one older test that expected a precomposed and a decomposed "é" to be distinct now expects pi's ambiguity error. Not ported: pi's patch-applicability checks (larp's diff is its own unified diff).

## Details

- **Sprint:** 11 (Tools to pi's behaviour)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-059
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-073:`
