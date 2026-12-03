# CORE-026: Cancellation semantics across the whole loop

Labels: `core`, `area:agent`, `sprint-3`, `must-have`, `points:5`

## Description

Implement ARCHITECTURE §5.3: one `context.WithCancelCause` per run, `Agent.Abort()`, synthetic results for orphaned calls, agent reusable afterwards.

## Acceptance criteria

- [ ] `Agent.Abort()` and cancelling the caller's ctx both abort; `context.Cause` is `ErrAborted` or the caller's cause
- [ ] Mid-stream: partial text kept, incomplete calls dropped, complete calls get `Aborted by user` results
- [ ] Mid-tools: running tools see ctx.Done; unstarted get `Aborted before execution`; source order kept
- [ ] `larptest.AssertConsistent(t, messages)` passes after every abort
- [ ] Exactly one `AgentEnd{aborted}`; `Run.Wait()` returns normally
- [ ] `Prompt` works after an abort; provider receives a valid context
- [ ] Abort while idle is a no-op

## Details

- **Sprint:** 3 (Bash, abort, and steering)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-023, CORE-025
- **Blocks:** CORE-027, CORE-028, CORE-034, CORE-038
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-026:`
