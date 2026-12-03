# CORE-085: Settings, API keys and model resolver

Labels: `core`, `area:cli`, `sprint-13`, `must-have`, `points:3`

## Description

Minimal port of pi's `settings-manager.ts` and `model-resolver.ts`.

## Acceptance criteria

- [x] `$LARP_HOME/settings.json`: default model, thinking level, compaction settings
- [x] API keys from environment variables per provider
- [x] `provider/id` lookup with a suggestion on typos; shared by `larp` and `larp-rpc`

## Details

- **Sprint:** 13 (Usable harness and skills)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-082
- **Blocks:** CORE-087
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-085:`
