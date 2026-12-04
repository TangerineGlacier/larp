# CORE-017: execenv.Local: fs primitives, atomic writes, path resolution

Labels: `core`, `area:exec`, `sprint-2`, `must-have`, `points:5`

## Description

The only package (besides `session`) allowed to touch `os`. Implements `ExecEnv` except `Exec` (CORE-024).

## Acceptance criteria

- [ ] `ResolvePath`: `~`, `~/x`, relative → CWD, `filepath.Clean`; Windows accepts `/` and `\` and drive letters
- [ ] `WriteFile{Atomic}`: `os.CreateTemp` in the same dir → write → `Sync` → `Rename`; keeps mode; temp removed on failure; Windows rename retried (5× bounded backoff)
- [ ] `WriteFile{MkdirAll}` creates parents
- [ ] `Stat` returns `(nil, nil)` on not-exist, wrapped errors otherwise (`errors.Is(err, fs.ErrPermission)` works)
- [ ] `LookPath` uses `exec.LookPath` semantics (PATHEXT on Windows)
- [ ] Interrupted-write test: original intact if the process dies before rename (simulated via fault-injection hook)

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-007
- **Blocks:** CORE-018, CORE-020, CORE-021, CORE-022, CORE-024, CORE-036, CORE-044
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-017:`
