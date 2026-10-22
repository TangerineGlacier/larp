# CORE-024: ExecEnv.exec + process-tree kill on POSIX and Windows

Labels: `core`, `area:exec`, `sprint-3`, `must-have`, `points:5`

## Description

Implement `LocalExecEnv.exec` (shell string or argv) with streaming stdout/stderr, timeout and abort that kill the whole process tree. POSIX: spawn detached in a new process group, `SIGTERM` the group, `SIGKILL` after 2 s grace. Windows: `taskkill /PID <pid> /T /F`.

## Acceptance criteria

- [ ] Shell on POSIX: `$SHELL` if bash/zsh/sh, else `/bin/sh`; on Windows: Git Bash if found, else `cmd.exe /d /s /c` (decision recorded)
- [ ] Test spawns a shell that spawns a grandchild `sleep`; after abort, neither PID is alive (checked via `process.kill(pid, 0)` / `tasklist`) on all 3 OSes
- [ ] Timeout sets `timedOut: true`, abort sets `aborted: true`; exit code `null` + signal name when killed
- [ ] Output decoded as UTF-8 with a streaming decoder (no split multi-byte chars across chunks)
- [ ] stdin closed immediately unless `stdin` given (prevents hangs on interactive commands)
- [ ] No zombie / handle leak: test runs 200 spawns and checks open handles
- [ ] Promise settles even if a detached grandchild keeps stdout open (close on parent exit + drain timeout)

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-017
- **Blocks:** CORE-025, CORE-032, CORE-053
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-024:`
