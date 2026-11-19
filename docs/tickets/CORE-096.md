# CORE-096: Decision wiring: the decide extension and the `decision` event

Labels: `core`, `area:decide`, `sprint-15`, `must-have`, `points:3`

## Description

Load the policy and backends once, register each enabled decision hook as an extension in `larp` and `larp-rpc`, and emit a `decision` event so UIs can show what the decision layer did (PLAN M7 note: "routed to frontier: test failure ignored, p=0.82").

## Acceptance criteria

- [ ] `decide.Setup(api, policy, backends, tiers)` in package `decide` (layer 4, CORE-089) registers the hooks whose mode is not `off`; `cmd/larp` and `cmd/larp-rpc` resolve backends and model tiers from settings and pass them in; a hook in `shadow` decides and logs but returns the zero verdict
- [ ] New event `decision` (contract 2.1.0): hook, action, acted or shadow, a one-line reason, top probability; documented in `docs/events.md`
- [ ] `teabridge` maps it to a Bubble Tea message; `larp -p --mode json` prints it
- [ ] Interactive `larp` (`core/cmd/larp/tui.go`, D-071) shows each decision: acted decisions as a dim line in the transcript (e.g. "routed to frontier: test failure ignored, p=0.82"), shadow decisions only in the status bar; a TUI test covers both
- [ ] A decision backend that is down never fails a run: the hook logs and falls back to its no-decision behaviour
- [ ] Integration test: an agent on `MockProvider` with `MockClassifier` and every hook in shadow behaves exactly as with no hooks (same events apart from `decision`, same session apart from `larp.decision` entries)

## Details

- **Sprint:** 15 (Shadow mode and the approval contract)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-092, CORE-093, CORE-094
- **Blocks:** CORE-097, CORE-102, CORE-106, CORE-107, CORE-110, CORE-111, CORE-117, CORE-118, CORE-119
- **References:** `docs/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-071), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-096:`
