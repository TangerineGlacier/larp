# CORE-071: Contract 2.0.0: docs, changelog and migration notes

Labels: `core`, `area:docs`, `sprint-10`, `must-have`, `points:3`

## Description

Close out the contract change for teammates.

## Acceptance criteria

- [x] `ContractVersion = "2.0.0"`; `CONTRACTS_CHANGELOG.md` entry with an old-to-new migration table
- [x] `contracts.md`, `events.md`, `rpc.md`, `extensions.md` and `ARCHITECTURE.md` updated; type-index test passes
- [x] Superseded decisions marked in `DECISIONS.md`

## Status (2026-11-12, uncommitted)

Done. `ContractVersion` is `2.0.0` (the stream fixtures, `ready` examples and docs carry it). `CONTRACTS_CHANGELOG.md` has the 2.0.0 entry: a migration table (old shape, new shape, ticket) for messages, system prompt, model, roles, sessions, RPC, queue modes, compaction and extensions, the additions, the behaviour changes and the known gaps.
`contracts.md`, `events.md` (the `hook` end reason), `rpc.md`, `extensions.md` (the decision-layer hooks) and `ARCHITECTURE.md` (messages, model, extensions, sessions, compaction) were brought up to date as each ticket landed and swept for stale terms here; the type-index test passes.
The superseded decisions were already marked (D-002, D-005, D-009, D-017, D-019, D-021, D-025, D-042, D-043), and D-063 records the queue-mode default, the retry stance and user bash.

## Details

- **Sprint:** 10 (RPC parity, decision hooks, compaction contract, RC)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-061, CORE-065, CORE-067, CORE-068, CORE-069, CORE-070
- **Blocks:** CORE-072
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-071:`
