# CORE-024: ExecEnv.Exec + process-tree kill (Unix process groups, Windows Job Objects)

Labels: `core`, `area:exec`, `sprint-3`, `must-have`, `points:5`

## Description

Implement `Local.Exec` (shell string or argv) with streaming output, timeout and cancellation that kill the whole tree. Unix: `Setpgid`, `SIGTERM` to the group, `SIGKILL` after 2 s. Windows: assign the child to a Job Object with `KILL_ON_JOB_CLOSE` and close it to kill.

## Acceptance criteria

- [ ] Build-tagged `proc_unix.go` / `proc_windows.go`
- [ ] Shell: Unix `$SHELL` if bash/zsh/sh else `/bin/sh -c`; Windows: Git Bash if found else `cmd.exe /d /s /c` (DECISIONS D-016)
- [ ] Grandchild test: shell spawns a background `sleep`; after cancel neither PID is alive, on all 3 OSes
- [ ] `TimedOut`/`Aborted`/`Killed` set correctly; exit code and signal reported
- [ ] Output chunks are split only on rune boundaries before reaching `OnStdout`
- [ ] Stdin is empty unless given (no hangs on interactive commands)
- [ ] `Exec` returns even if a detached grandchild holds the pipes open (`cmd.WaitDelay`)
- [ ] 200 sequential spawns leak no goroutines or handles (goleak)

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-017
- **Blocks:** CORE-025, CORE-032, CORE-053
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-024:`
