# CORE-094: decide/decisionlog: decision records

Labels: `core`, `area:decide`, `sprint-14`, `must-have`, `points:3`

## Description

One record per decision (hook, backend, model, question, probabilities, action, acted or shadow, latency), stored as pi `custom` session entries so they replay with the session (PLAN D0).

## Acceptance criteria

- [x] Records are `custom` entries with `customType: "larp.decision"`; pi ignores them and still opens the session
- [x] Each record links to what it decided about: turn, tool-call ID, compaction ID or model change
- [x] Outcome fields filled later where known (the tool call failed, the user overrode an ask, the escalated turn passed tests)
- [x] `larp decisions <session>` exports the records of a session as JSONL for analysis
- [x] Round-trip test through `session` and a pi-compat load test

## Design notes

- **As built:** `core/decide/decisionlog`: `Log.Record` and `Log.Outcome` write through any `Append` (a `contract.Session`), `Read` joins decisions and outcomes, `WriteJSONL` exports them. An outcome is its own `larp.decision.outcome` entry that names the decision, because entries are never rewritten. `larp decisions <session>` takes an ID or a `.jsonl` path. The round trip goes through the JSONL store; the pi-compat test (`-tags picompat`, in `core/session/picompat_test.go`) opens a session with decision entries in pi's own `SessionManager`, and passed against the pinned pi checkout. See D-075.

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
- [ ] Commit message starts with `CORE-094:`
