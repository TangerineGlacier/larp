# CORE-011: ToolRegistry: add, replace, remove, list, toSpecs

Labels: `core`, `area:tools`, `sprint-1`, `must-have`, `points:2`

## Description

The pluggable tool registry described in ARCHITECTURE §3.4. Built-ins register through the same public API.

## Acceptance criteria

- [ ] `add` throws `DuplicateToolError` on name clash; `replace` overrides (including built-ins); `remove` returns boolean
- [ ] Tool name validated against `/^[a-zA-Z][a-zA-Z0-9_-]{0,63}$/`; schema must be an object schema
- [ ] `toSpecs()` returns `ToolSpec[]` in registration order (stable for caching); replacing keeps the original position
- [ ] `onChange` callback lets the agent know to rebuild the system prompt

## Details

- **Sprint:** 1 (Agent loop)
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-007
- **Blocks:** CORE-012, CORE-020, CORE-021, CORE-022, CORE-025, CORE-032, CORE-044
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-011:`
