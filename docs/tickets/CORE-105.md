# CORE-105: Model tiers in settings

Labels: `core`, `area:routing`, `sprint-17`, `must-have`, `points:2`

## Description

Name the models the router may choose from, so routing policy talks about tiers, not model IDs.

## Acceptance criteria

- [ ] `settings.json` `models.tiers`: `small`, `mid`, `frontier`, each a `provider/id:level` reference; resolved through the existing resolver with its error messages
- [ ] `larp --list-tiers` shows them with context window and prices from the catalog
- [ ] Missing tiers fall back to the session's model with a warning
- [ ] The binaries resolve the tiers and pass them to `decide.Setup` as values; `decide/route` does not import `settings` (CORE-089 layering)

## Details

- **Sprint:** 17 (Routing (PLAN D1))
- **Estimate:** 2 points
- **Priority:** Must-have
- **Depends on:** CORE-085
- **Blocks:** CORE-106, CORE-107
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D1), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-105:`
