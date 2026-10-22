# CORE-012: Tool argument validation (ajv) with model-readable errors

Labels: `core`, `area:tools`, `sprint-1`, `must-have`, `points:3`

## Description

Validate tool-call args against each tool's JSON Schema before `beforeToolCall` and execution. Errors must tell the model exactly what to fix.

## Acceptance criteria

- [ ] Validators compiled once per schema and cached (WeakMap keyed by schema object)
- [ ] Error text lists each problem as `params.<path>: expected <type>, got <value-preview>`; unknown properties named; missing required named
- [ ] `argsError` from a malformed JSON stream short-circuits with `Invalid JSON in tool arguments: <detail>`
- [ ] No type coercion; defaults from schema are NOT applied silently (documented in DECISIONS)
- [ ] Tests: missing required, wrong type, extra property, nested array item error, enum mismatch, huge value preview truncated at 200 chars

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-011
- **Blocks:** CORE-014
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-012:`
