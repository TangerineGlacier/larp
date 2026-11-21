# CORE-102: Custom OpenAI-compatible providers

Labels: `core`, `area:bifrostx`, `sprint-16`, `should-have`, `points:3`

## Description

Add a provider by URL (a proxy, vLLM, LM Studio, a company gateway) without code changes.

## Acceptance criteria

- [ ] `settings.json` `providers: {name: {baseUrl, api: "openai", models: […]}}`; keys through `/login <name>`
- [ ] The provider appears in `/model` and `/login`, and resolves like a built-in one
- [ ] Tested against a fake OpenAI-compatible server

## Details

- **Sprint:** 16 (TUI controls and reach)
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** CORE-090
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-102:`
