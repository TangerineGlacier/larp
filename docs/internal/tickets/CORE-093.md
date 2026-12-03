# CORE-093: decide/policy: hooks.json

Labels: `core`, `area:decide`, `sprint-14`, `must-have`, `points:3`

## Description

The policy file of PLAN D0: per decision hook, its mode, backend tiers, thresholds and floors.

## Acceptance criteria

- [x] `$LARP_HOME/hooks.json` and `.larp/hooks.json` in the project; per hook: `mode` (`off`, `shadow`, `on`), `tiers` (backend names), `floors`, `thresholds`, `timeout`
- [x] `tiers` name backends defined in `settings.json` `decide.backends` (CORE-090); the policy file holds no URLs or keys. An unknown backend name is an error
- [x] Every hook defaults to `shadow`, except the permission hook, whose default is set in CORE-101
- [x] Project files may only make policy stricter than the user's file: higher floors, `shadow`/`off` instead of `on`, never looser permission rules. A looser value is ignored with a warning
- [x] Unknown keys are errors naming the file and line; the loaded policy is printed by `larp --show-policy`
- [x] Loader tests, including the project-only-tightens rule

## Design notes

- JSON, to match `settings.json` and avoid a YAML dependency (decided in planning, 2026-11-20; PLAN D0 said `hooks.yaml`). Record it in `DECISIONS.md` with the policy design.
- Split: `settings.json` says what backends exist and how to reach them (secrets live there, as API keys do today); `hooks.json` says how each hook uses them.
- **As built:** `core/decide/policy`: `Parse` (one file, strict), `Load` (defaults, user file, project file under the only-stricter rule) and `Loaded.Describe`. The hooks are `permission`, `escalate`, `route`, `evict`, `compact`, `tools`, `skills` and `errors`; each later ticket reads its own entry. `actions` (mode, then class, to allow, ask or block) is how CORE-102's tier-to-action map is written. The permission hook's default mode is the constant `policy.PermissionDefaultMode`, `shadow` for now; CORE-101 sets it. `larp --show-policy` prints the files read, the resolved policy and the warnings. See D-074.

## Details

- **Sprint:** 14 (Decision foundation: classifiers, policy, log)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** CORE-096, CORE-102
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-093:`
