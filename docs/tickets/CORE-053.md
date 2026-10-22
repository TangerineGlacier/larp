# CORE-053: DockerExecEnv reference implementation (spike)

Labels: `core`, `area:exec`, `sprint-7`, `nice-to-have`, `points:3`

## Description

Prove the `ExecEnv` seam by running all tools inside a container via `docker exec`. Not shipped as stable.

## Acceptance criteria

- [ ] All tool unit suites pass against DockerExecEnv on Linux CI (optional job)
- [ ] No tool code changed to make it work (proves the abstraction)

## Details

- **Sprint:** 7 (Hardening and release candidate)
- **Estimate:** 3 points
- **Priority:** Nice-to-have
- **Depends on:** CORE-024
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-053:`
