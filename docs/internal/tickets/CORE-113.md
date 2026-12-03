# CORE-113: Cache breakpoints through bifrostx

Labels: `core`, `area:caching`, `sprint-18`, `must-have`, `points:3`

## Description

PLAN D2: place prompt-cache breakpoints after the stable prefix (system prompt, tools, pinned context) and make sure `bifrostx` sends them.

## Acceptance criteria

- [x] `CacheHint` on blocks becomes Bifrost's cache control for Anthropic (and is ignored where unsupported)
- [x] A `TransformContext` hook places breakpoints: after the system messages, and on the last stable message
- [x] Test on a fake Anthropic server that the request carries the breakpoints

## Design notes

- There is no separate caching owner: this ticket is core's, both the `bifrostx` mapping and the breakpoint placement (D-094). `bifrostx` already maps `CacheHint` to Bifrost's cache control (`cacheControl` in `request.go`); what is left is the placement hook and the test against a fake Anthropic server.

## Design notes (as built)

- **As built (D-094):** `core/cache.Breakpoints`, registered by `app.Open` and `larp-rpc`, on by default; `promptCache` in
  `settings.json` (`enabled`, `ttl`, `messages`). Tests: `TestBreakpointsReachAnthropic` (two turns against a fake
  Anthropic server: the breakpoints are on the last system block, the last tool and the newest message's last block, and
  nowhere else), `TestBreakpointsAreIgnoredWhereUnsupported` (an OpenAI-compatible request carries no `cache_control`),
  `TestPromptCacheBreakpoints` (the runtime marks them by default and not when disabled), `TestPromptCacheSettings`.
  The ticket's "last stable message" is the newest message: that is the breakpoint that moves each turn, and CORE-110's
  eviction must not edit anything above the previous turn's.

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-115
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-113:`
