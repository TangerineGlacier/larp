# CORE-057: Fix CI: Windows race tests, Ubuntu flake hunt, docker-env job

Labels: `core`, `area:ci`, `sprint-8`, `must-have`, `points:3`

## Description

CI first ran on 2026-10-23 and has failed on every run since: `test (windows-latest, go minimum)` fails in `Test (race)`, `test (ubuntu-latest, go stable)` fails in `Repeated test run (flake hunt)`, and the optional `docker env` job fails in `Test through docker exec`. Find each root cause and fix it.

## Acceptance criteria

- [x] Root cause of each failing job written down (Sprint 7 review update in `docs/internal/SPRINT_PLAN.md`; no rule changed)
- [ ] Push and scheduled runs green on Linux, macOS and Windows, including the flake hunt, on two consecutive runs
- [ ] `docker env` job green, or explicitly marked non-blocking with a written reason
- [x] README, `CHANGELOG.md` and the Sprint 7 review no longer say CI has never run

## Status (2026-11-12, uncommitted)

Four root causes, all fixed locally:

| Failing job | Cause | Fix |
|---|---|---|
| Windows `TestExecTimeoutKills` | `TerminateJobObject(job, 1)` makes every process exit with code 1, and `Exec` reported it | `procTree.wasKilled()`; `Exec` reports -1 for a job it terminated (as a signal death does on Unix) |
| Windows `TestExecAbortKillsWholeTree` (and, silently, the abort-matrix grandchild test) | Git Bash `$!`/`$$` are MSYS PIDs, unknown to `OpenProcess` | tests record `$(cat /proc/$!/winpid)` through `osPID` |
| Ubuntu "stable" (and Windows stable) `TestDecodeErrors/bad_block_field` | pinned `encoding/json`'s field-path wording, which changed in newer Go; deterministic, not a flake | assert the stable part of the message. Reproduced on Go 1.27.3 and fixed |
| `docker env` (three tests) | files made in the container were root-owned; `TestGrepAutoBackendAndConcurrency` asked the host for `rg` | container runs as the runner's uid (`--user`), packages installed with `-u root`; the test asks `Env.LookPath` |

Verified locally: `make check` (0 issues), `make test`, the full suite on Go 1.26.10 and 1.27.3, `GOOS=windows go vet ./...`.
Not verified: the Windows and docker fixes (no Windows host or Docker here), and the two consecutive green CI runs. `make cover`
shows `tool/builtin` at 84.9% < 90% on this machine only because no real `rg` binary is on `PATH` (the baseline gives the
same); CI installs it.

## Details

- **Sprint:** 8 (Unblock and pi message shapes)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-072
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-057:`
