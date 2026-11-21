# CORE-101: Approval rules: always allow a command or a path

Labels: `core`, `area:approval`, `sprint-16`, `should-have`, `points:3`

## Description

Answering "always" for all of `bash` is too broad; let people allow one command prefix or one directory.

## Acceptance criteria

- [ ] The dialog offers "always allow `go test …`" for bash (the command's prefix) and "always allow edits in <dir>" for files
- [ ] Rules can be saved to `settings.json` (global) or `.larp/settings.json` (project); destructive calls still ask unless the mode is `off`
- [ ] `/approvals` lists the active rules and can remove one

## Details

- **Sprint:** 16 (TUI controls and reach)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-092
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-101:`
