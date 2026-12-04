# CORE-030: Edit not-found hints: whitespace/indent, unicode, nearest window

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:3`

## Description

When `oldText` is not found, explain why so the model can fix it in one retry. Never applies a fuzzy match.

## Acceptance criteria

- [ ] Whitespace-insensitive match (trailing spaces, tabs vs spaces, indent) → hint naming the mismatch and line range
- [ ] NFKC/smart quotes/dashes/NBSP match (`golang.org/x/text/unicode/norm`) → hint naming the differing characters
- [ ] Otherwise nearest window by line similarity ≥ 0.6 → line range + ±3-line excerpt
- [ ] Bounded cost: < 50 ms on a 10k-line file (benchmark); > 1 MB files get the whitespace hint only
- [ ] No candidate → `oldText not found in <path>; re-read the file`

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-029
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-030:`
