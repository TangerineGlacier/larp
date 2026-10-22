# CORE-003: CI: GitHub Actions on Linux, macOS, Windows

Labels: `core`, `area:infra`, `sprint-0`, `must-have`, `points:2`

## Description

One workflow running install, `npm run check`, `npm test` and coverage on ubuntu-latest, macos-latest and windows-latest with Node 22. Install ripgrep on one leg only, so both the `rg` and JS-fallback paths are exercised in CI.

## Acceptance criteria

- [ ] `.github/workflows/ci.yml` runs on push and pull_request
- [ ] Matrix: {ubuntu, macos, windows} × Node 22; all green on an empty test suite plus one smoke test
- [ ] ripgrep present on ubuntu, absent on macos leg (documented in workflow comments); Windows leg uses default runner image
- [ ] Coverage report uploaded as an artifact from the ubuntu leg
- [ ] `git config core.autocrlf false` on Windows so CRLF fixtures are byte-exact

## Details

- **Sprint:** 0 (Setup and contracts)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-002
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-003:`
