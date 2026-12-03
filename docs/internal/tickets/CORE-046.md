# CORE-046: docs/extensions.md + example extensions (bash guard, cache breakpoints)

Labels: `core`, `area:docs`, `sprint-6`, `should-have`, `points:2`

## Description

Document the extension API with two compiled-in examples, each with a test.

## Acceptance criteria

- [ ] `docs/extensions.md` covers every hook
- [ ] `examples/extensions/bashguard` blocks destructive commands (test)
- [ ] `examples/extensions/cachebreak` sets `CacheHint` on system/tools; test asserts provider received it

## Details

- **Sprint:** 6 (Context: compaction, system prompt, extensions)
- **Estimate:** 2 points
- **Priority:** Should-have
- **Depends on:** CORE-045
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-046:`
