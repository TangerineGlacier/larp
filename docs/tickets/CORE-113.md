# CORE-113: Cache breakpoints through bifrostx

Labels: `core`, `area:caching`, `sprint-18`, `must-have`, `points:3`

## Description

PLAN D2: place prompt-cache breakpoints after the stable prefix (system prompt, tools, pinned context) and make sure `bifrostx` sends them.

## Acceptance criteria

- [ ] `CacheHint` on blocks becomes Bifrost's cache control for Anthropic (and is ignored where unsupported)
- [ ] A `TransformContext` hook places breakpoints: after the system messages, and on the last stable message
- [ ] Test on a fake Anthropic server that the request carries the breakpoints

## Design notes

- ARCHITECTURE.md assigns prompt caching to a teammate. Agree the split with them before starting: this ticket may become theirs, or only the `bifrostx` part stays in core.

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-115
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-113:`
