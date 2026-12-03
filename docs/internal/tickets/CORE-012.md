# CORE-012: Argument validation (jsonschema/v6) + tool.Typed[P] helper

Labels: `core`, `area:tools`, `sprint-1`, `must-have`, `points:3`

## Description

Validate tool args against each schema before hooks and execution, with errors written for the model. Provide `tool.Typed[P]` so tools are written against a params struct.

## Acceptance criteria

- [ ] Schemas compiled once and cached per tool
- [ ] Errors list each problem as `<json-pointer>: <reason>` (missing required, wrong type, unknown property, enum)
- [ ] `ArgsError` short-circuits: `invalid JSON in tool arguments: <detail>`
- [ ] No coercion and no silent defaults (DECISIONS D-022)
- [ ] `tool.Typed[P]` decodes validated args into `P` with `DisallowUnknownFields`
- [ ] Long values in messages previewed at ≤ 200 chars

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-011
- **Blocks:** CORE-014
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-012:`
