# CORE-128: Background jobs (`bg_start`, `bg_output`, `bg_list`, `bg_kill`)

Labels: `core`, `area:tools`, `backlog`, `nice-to-have`, `points:3`

## Description

Tools that run shell commands in the background (a dev server, a watcher) and let the model poll their output. Written on
the `subagents-branch`; ported onto the permission layer (D-100). Meant to be its own PR, apart from CORE-127.

## Acceptance criteria

- [x] `bg_start` starts a job (at most a few at once), `bg_output` returns what it printed since the last poll, `bg_list` lists jobs, `bg_kill` stops one and its process tree; jobs belong to one agent and are killed when it closes, so a session switch starts with none
- [x] `bg_start` is analysed and judged exactly as `bash` is: hard deny rules, allow and deny rules (`bash(...)` covers it) and the mode apply; the question says it runs in the background
- [x] `bg_output`, `bg_list` and `bg_kill` never ask; a deny rule still blocks them
- [x] The TUI shows a `bg_start` command as it shows a bash one
- [x] Jobs shown in the TUI (TUI-023: `/jobs`) (a list, their state, their latest output). Follow-up: not needed to merge

## Details

- **Sprint:** backlog
- **Estimate:** 3 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-101 (permission rules)
- **Blocks:** none
- **References:** `docs/subagents.md`, `DECISIONS.md` (D-100)

## Definition of done

- [x] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [x] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [x] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-128:`
