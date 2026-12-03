# CORE-105: Model tiers in settings

Labels: `core`, `area:routing`, `sprint-17`, `must-have`, `points:2`

## Description

Name the models the router may choose from, so routing policy talks about tiers, not model IDs.

## Acceptance criteria

- [x] `settings.json` `models.tiers`: `small`, `mid`, `frontier`, each a `provider/id:level` reference; resolved through the existing resolver with its error messages
- [x] `larp --list-tiers` shows them with context window and prices from the catalog
- [x] Missing tiers fall back to the session's model with a warning
- [x] The binaries resolve the tiers and pass them to `decide.Setup` as values; `decide/route` does not import `settings` (CORE-089 layering)

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-085
- **Blocks:** CORE-106, CORE-107
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Tests

- `settings.json` tiers resolved with the resolver's errors: `settings/tiers_test.go` (`TestLoadModelTiers`, `TestResolveTiers`, `TestPickTier`); `core/app` `TestModelTiers`; `larp-rpc` `TestModelTiersAreResolved`
- `--list-tiers` with context window and prices: `cmd/larp` `TestListTiers`, `TestShortTokens`; `core/app` `TestModelTiers` (`ListTiers`)
- Missing tiers fall back to the session's model, with a warning: `decide/route` `TestPickFallsBackToTheSession`; `decide` `TestTiersReachTheLayer` (warned only with a routing hook active)
- Tiers passed as values, `decide/route` not importing `settings`: `decide` `TestTiersReachTheLayer`, `core/app` `TestModelTiers` (the layer's warnings show it got them); the layering rule is archtest's
- `--model tier:<name>` (the Sprint 17 demo): `TestPickTier`, `core/app` `TestModelFlagNamesATier`

## Definition of done

- [x] Every acceptance criterion has a test that proves it, named in the PR
- [x] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [x] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [x] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [x] Commit message starts with `CORE-105:`
