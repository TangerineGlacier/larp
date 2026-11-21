# CORE-100: Approvals over RPC, and larp-rpc on app

Labels: `core`, `area:rpc`, `sprint-16`, `must-have`, `points:5`

## Description

Let the web UI answer the same approval questions (PLAN D3's `extension_ui_request`), and stop duplicating the agent setup in `larp-rpc`.

## Acceptance criteria

- [ ] `rpc.Options` takes an approval mode; a question is sent as pi's `extension_ui_request` and answered by `extension_ui_response`; a client that never answers can abort
- [ ] `larp-rpc` builds agents through `app` (or a shared builder), keeping its flags and behaviour
- [ ] `docs/rpc.md` and the conformance suite cover the question and answer lines

## Details

- **Sprint:** 16 (TUI controls and reach)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-092
- **Blocks:** none
- **References:** `docs/SPRINT_PLAN.md`, `docs/ARCHITECTURE.md`, `DECISIONS.md` (D-071 to D-074), `docs/plan.md` (M7)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-100:`
