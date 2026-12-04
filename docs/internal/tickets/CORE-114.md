# CORE-114: Cache stats

Labels: `core`, `area:caching`, `sprint-18`, `should-have`, `points:3`

## Description

Port pi's `cache-stats.ts`: make cache hits visible and measurable.

## Acceptance criteria

- [x] Per-turn and per-session cache read/write tokens and hit ratio in `usage` events and RPC `get_session_stats`
- [x] `larp -p --mode json` reports them at the end
- [x] Tests on scripted usage

## Design notes (as built)

- **As built (D-095):** `contract.CacheStats` and `Usage.CacheStats()`; `cache` and `cumulativeCache` on `usage` events,
  `cache` on `agent_end` and on `SessionStats`. All optional (nil without prompt tokens). Tests:
  `TestUsageCacheStats`, `TestUsageEventsCarryCacheStats`, `TestNoUsageNoCacheStats`, `TestSessionStatsCache`,
  `TestPrintJSONReportsCacheStats`. pi's miss detection (`computeCacheWaste`: tokens that should have been read but were
  re-billed, with their cost) was ported afterwards, at the user's request, so CORE-112 gets the per-turn numbers:
  `cache.Detector` (pi's `detectMiss` and `scan`), `cache.Waste` over session entries, `cacheMiss` on `usage` events,
  `cacheWaste` on `agent_end` and `get_session_stats`. Tests: `TestDetectorCountsOnlyRealMisses`,
  `TestDetectorBoundsAMissByBothPrompts`, `TestDetectorModelChange`, `TestDetectorProvidersThatDoNotReportCaching`,
  `TestDetectorResetFailuresAndWarming`, `TestWasteOverSessionEntries`, `TestUsageEventsReportCacheMisses`,
  `TestCompactionResetsCacheMissDetection`, `TestSessionStatsCacheWaste`.

## Details

- **Sprint:** 18 (Context management (PLAN D2))
- **Estimate:** 3 points
- **Priority:** Should-have
- **Depends on:** none
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D2), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/src/core/cache-stats.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-114:`
