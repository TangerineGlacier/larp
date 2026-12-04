# CORE-080: core/bifrostx: streaming adapter

Labels: `core`, `area:provider`, `sprint-12`, `must-have`, `points:5`

## Description

The only package that imports Bifrost (D-061). Registers providers through the existing registry.

## Acceptance criteria

- [x] Bifrost stream mapped to `Stream*` events: text, thinking with signatures, tool calls, usage
- [x] System messages and section updates mapped to Bifrost; mid-conversation tool changes sent natively or collapsed
- [x] depguard rule: nothing else imports Bifrost
- [x] Registered names per provider (for example `anthropic`, `openai`)

## Details

- **Sprint:** 12 (Real models through Bifrost)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-078, CORE-079, CORE-060, CORE-061
- **Blocks:** CORE-081, CORE-084
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-080:`
