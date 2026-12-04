# CORE-072: Release candidate core/v1.0.0-rc.1 on contract 2.0.0

Labels: `core`, `area:release`, `sprint-10`, `must-have`, `points:2`

## Description

Tag the first RC (the earlier one was never tagged).

## Acceptance criteria

- [x] Module path confirmed with the project owner before tagging (D-057): `github.com/TangerineGlacier/larp/core`, matching the remote (D-067)
- [ ] `make check`, `make test`, `make cover`, `make vulncheck` green; CI green on three OSes
- [ ] `CHANGELOG.md` updated; every teammate confirms their integration builds against the tag

## Status (2026-11-21): tagged

`core/v1.0.0-rc.1` is tagged, after CI went green in `74cecd9` (CORE-057) and the changelog in `10731da`. Not
recorded: the teammates building against the tag.

## Status (2026-11-13, uncommitted): module path settled, still not tagged

The module is now `github.com/TangerineGlacier/larp/core` (D-067). `make check`, `make test` and `make vulncheck` pass locally
(vulncheck needed Go 1.27.4 and two dependency bumps, see D-025). `make cover` passes every gate except `tool/builtin`
(85.1% against 90%), the gap from this machine having no real `rg`. Still open: CI on three OSes, teammates building
against the tag, and the tag itself, which needs the work committed first. Sprints 11 and 12 are on the same tree.

## Status (2026-11-12, uncommitted): prepared, not tagged

Nothing here can be finished from this checkout: it is not a git repository, nothing is committed (as instructed), and the tag needs CI and the teammates. Done locally:
`make check` (0 issues), `make test` (`go test -race ./...`) and `govulncheck` (0 vulnerabilities reached) pass; `make cover` passes every package gate except `tool/builtin` (84.9% against 90%), the known gap that comes from this machine having no real `rg` (CI installs it; the gate was 84.9% before this work too).
`CHANGELOG.md` has the `core/v1.0.0-rc.1` entry on contract 2.0.0 (the Sprint 0–7 candidate is marked never tagged), and `CONTRACTS_CHANGELOG.md` has the 2.0.0 entry with its migration table.
**Still open, and not mine to decide or do:** (1) confirm the module path with the project owner (D-057: it is still `github.com/sreevatsansridhar/larp/core`, and the remote is TangerineGlacier/larp), before anyone tags; (2) CI green on Linux, macOS and Windows, including the new `pi-compat` job that has never run;
(3) each teammate confirms their integration builds against the tag; (4) the tag itself. Sprint 11 onward continued on the same tree meanwhile, so the tag should be cut from a commit that holds only Sprints 8–10, or the RC criteria re-read against what Sprint 11+ changed.

## Details

- **Sprint:** 10 (RPC parity, decision hooks, compaction contract, RC)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-057, CORE-071
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-072:`
