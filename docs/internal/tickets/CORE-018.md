# CORE-018: FileTracker: stale-write protection

Labels: `core`, `area:exec`, `sprint-2`, `must-have`, `points:3`

## Description

Track `{ModTime, Size, SHA-256}` per real path on read and write; refuse writes/edits to files that changed on disk since.

## Acceptance criteria

- [ ] `Record(path, stat, digest)`, `Check(ctx, env, path) → unchanged | stale(reason) | never_read | missing`, `Forget` (contract changed in CORE-007, D-034)
- [ ] Touch-only changes (same content) are not stale
- [ ] Keyed by realpath; symlink and target share a record; case-insensitive on Windows/macOS where the FS is
- [ ] Model-facing message names the file and says to re-read it
- [ ] Safe for concurrent use (`-race`)

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-017
- **Blocks:** CORE-020, CORE-021, CORE-031
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-018:`
