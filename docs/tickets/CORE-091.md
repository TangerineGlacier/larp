# CORE-091: /model: model picker and switching

Labels: `core`, `area:tui`, `sprint-14`, `must-have`, `points:3`

## Description

Pick and switch models from the TUI, as pi's model selector does.

## Acceptance criteria

- [x] `/model` opens a filterable list of every provider's catalog models, providers with a key first, the current one marked, with context window, price and thinking support
- [x] Choosing a model whose provider has no key asks for the key, then switches
- [x] `/model provider/id[:level]` switches directly; a reference the catalog lacks (`ollama/<model>`) can be typed
- [x] The choice is saved as `defaultProvider`/`defaultModel` (other settings fields kept); the thinking level is re-applied and clamped; refused while a run is active

## Status (2026-11-21)

Done (2026-11-21). `tui/picker.go`, `app.SwitchModel`, `settings.SaveDefaultModel`; tests `TestTUIModelPickerAndLogin`, `TestTUIModelPickerTyped`, `TestTUICommands`, `settings` `TestSaveKeepsOtherFields`.

## Details

- **Sprint:** 14 (TUI on app.Runtime: models, keys and approvals)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-089, CORE-090
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-091:`
