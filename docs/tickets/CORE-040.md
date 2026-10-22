# CORE-040: RPC conformance tests over a real process boundary

Labels: `core`, `area:testing`, `sprint-5`, `must-have`, `points:3`

## Description

Spawn `larp-rpc --mock` as a child process and drive it over stdio. Exported as a reusable conformance suite for the web-UI teammate's client.

## Acceptance criteria

- [ ] Covers prompt, steer mid-run, abort mid-bash, get_state, list/resume/fork/branch sessions, compact, set_model without resolver (error), shutdown
- [ ] Works on all 3 OSes (Windows line endings in pipes handled)
- [ ] Large event volume test: 10k text deltas arrive in order with no loss

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-039
- **Blocks:** CORE-048, CORE-049
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-040:`
