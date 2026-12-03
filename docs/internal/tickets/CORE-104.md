# CORE-104: Permission docs and examples

Labels: `core`, `area:permissions`, `sprint-16`, `should-have`, `points:2`

## Description

Document the permission system for users and teammates.

## Acceptance criteria

- [x] `docs/permissions.md`: modes, rule syntax, tiers, the no-UI rule, what auto mode does and does not protect against (it is not a sandbox; link `execenv/docker`)
- [x] `docs/extensions.md`: writing a custom gate with the Ask verdict; `examples/extensions/permissiongate` mirrors pi's `permission-gate.ts`
- [x] ARCHITECTURE.md and PLAN.md updated

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 2 points
- **Priority:** Should-have
- **Depends on:** CORE-101, CORE-102
- **Blocks:** CORE-122
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-104:`
