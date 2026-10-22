# CORE-017: LocalExecEnv: fs primitives, atomic writes, path resolution

Labels: `core`, `area:exec`, `sprint-2`, `must-have`, `points:5`

## Description

The only module allowed to touch `node:fs` (besides the session store). Implements `ExecEnv` except `exec`, which lands in CORE-024/025. Path resolution handles `~`, relative paths, normalization, and Windows drive letters / separators.

## Acceptance criteria

- [ ] `resolvePath`: `~` and `~/x` → home; relative → against cwd; `..` normalized; on Windows accepts `/` and `\`
- [ ] `writeFile({atomic:true})`: temp file in the same dir → fsync → rename; keeps existing file mode; temp removed on failure; Windows EPERM/EBUSY rename retried (5× bounded backoff)
- [ ] `writeFile({mkdirp:true})` creates parents
- [ ] `stat` returns `null` for ENOENT and throws typed errors for others
- [ ] `which()` searches PATH (and PATHEXT on Windows)
- [ ] Tests run on all three OSes; a crash-simulation test shows the original file is intact if the write is interrupted before rename

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-007
- **Blocks:** CORE-018, CORE-020, CORE-021, CORE-022, CORE-024, CORE-036, CORE-044
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-017:`
