# CORE-046: docs/extensions.md + example extensions (bash guard, cache-hint demo)

Labels: `core`, `area:docs`, `sprint-6`, `should-have`, `points:2`

## Description

Document the extension API and ship two example extensions as tests: one that blocks dangerous bash commands, one that marks the last system part with a cache breakpoint.

## Acceptance criteria

- [ ] `docs/extensions.md` covers every hook with an example
- [ ] `examples/extensions/bash-guard.ts` blocks `rm -rf /` patterns (test)
- [ ] `examples/extensions/cache-breakpoints.ts` sets `cacheHint` on system/tools; test asserts provider received it

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 2 points
- **Priority:** Should-have
- **Depends on:** CORE-045
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-046:`
