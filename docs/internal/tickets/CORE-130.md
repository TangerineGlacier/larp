# CORE-130: Refresh the models.dev list daily and every 8 hours

Labels: `core`, `area:catalog`, `sprint-t4`, `should-have`, `points:1`

## Description

The TUI fetched models.dev when the cached copy was an hour old, and only at startup. Asked for on 2026-11-25: cache
the list on the first use of a day and refresh it about every 8 hours, keeping a fallback list.

## Acceptance criteria

- [x] The cached copy is stale when it is 8 hours old or from an earlier day than now (local time), so the first use of a day fetches (`TestRefreshUseAndCache`, `TestRefreshEdgeCases`)
- [x] A TUI that stays open checks every 30 minutes and fetches again once the copy is stale; a failed fetch is tried at the next check; `Close` stops it (`TestModelsRefreshedWhileOpen`)
- [x] The embedded snapshot and the cached copy stay the fallback; startup never waits; `LARP_NO_MODELS_FETCH` still turns fetching off (`TestModelsFetchedFromModelsDev`)
- [x] D-101, the README and the CHANGELOG say so

## Details

- **Sprint:** T4 (TUI enhancements)
- **Estimate:** 1 point
- **Priority:** Should-have
- **Depends on:** CORE-129
- **References:** `core/catalog/modelsdev.go` (`Stale`), `core/app/app.go` (`fetchCatalog`), `DECISIONS.md` (D-101)

## Definition of done

- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [x] Docs and `DECISIONS.md` updated
- [x] Commit message starts with `CORE-130:`
