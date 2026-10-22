# CORE-018: FileStateTracker: stale-write protection

Labels: `core`, `area:exec`, `sprint-2`, `must-have`, `points:3`

## Description

Track `{mtimeMs, size, sha256}` per real path when the agent reads or writes a file; refuse writes/edits to files that changed on disk since.

## Acceptance criteria

- [ ] `recordRead(path, bytes, stat)`, `recordWrite(path, bytes, stat)`, `check(path) → ok | {stale, reason} | {neverRead}`
- [ ] mtime/size change with identical content (e.g. `touch`) is NOT stale (hash compared)
- [ ] Keyed by realpath: access via symlink and via target share one record
- [ ] Error message to model names the file and says to re-read it
- [ ] One tracker per Agent/session; `runTask` gets a fresh one

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-017
- **Blocks:** CORE-020, CORE-021, CORE-031
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-018:`
