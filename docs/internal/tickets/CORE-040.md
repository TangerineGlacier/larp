# CORE-040: RPC conformance tests over a real process boundary

Labels: `core`, `area:testing`, `sprint-5`, `must-have`, `points:3`

## Description

Build `larp-rpc` in the test and drive it via `os/exec`. Publish the transcripts in `rpc/testdata/` as a language-neutral conformance suite for the web-UI client.

## Acceptance criteria

- [ ] Covers prompt, steer mid-run, abort mid-bash, get_state, list/resume/fork/branch, compact, set_model unknown, shutdown
- [ ] All 3 OSes (CRLF tolerated on input)
- [ ] 10k text deltas arrive in order with no loss

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-039
- **Blocks:** CORE-048, CORE-049
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-040:`
