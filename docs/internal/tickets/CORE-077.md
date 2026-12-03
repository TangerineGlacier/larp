# CORE-077: Align read, ls, write, bash and truncate with pi's current tools

Labels: `core`, `area:tools`, `sprint-11`, `should-have`, `points:3`

## Description

Compare the remaining tools with `pi` at `ab74d4624` (`Builders-Lodge/pi`) and adopt pi's limits, descriptions and notices where they don't conflict with a larp decision.

## Acceptance criteria

- [x] Differences listed in the PR; adopted ones tested
- [x] Kept differences recorded in `DECISIONS.md` with the reason

## Status (2026-11-12, uncommitted)

Done. The differences, tool by tool (pi at `ab74d4624`), and what was done about each, are in D-064: `ls`, `read` notices, `bash` `timeout`, and the descriptions were adopted and tested (`ls_test.go`, `read_test.go`, `bash_test.go`); `read` line numbers, the read-before-overwrite protection, bash's default timeout and head+tail truncation, working-directory-relative paths and BMP were kept, each with its reason. `edit`, `grep` and `find` were CORE-073, 075 and 076.
The `all` parameter of `ls` is gone, so a caller that sent it now gets a schema error.

## Details

- **Sprint:** 11 (Tools to pi's behaviour)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-059
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-077:`
