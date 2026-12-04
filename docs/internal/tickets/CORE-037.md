# CORE-037: Session tree: resume, branch, fork, list

Labels: `core`, `area:session`, `sprint-5`, `must-have`, `points:5`

## Description

Tree operations over ID/ParentID.

## Acceptance criteria

- [ ] `PathTo`; `BuildContext` applies the latest compaction on the path
- [ ] `BranchFrom` appends a `BranchEntry`; later appends parent to the branch point; reopen lands on the new leaf
- [ ] `Fork` creates a new file with `ParentSessionID`, `ForkedFromEntryID`, path entries (IDs preserved)
- [ ] Branching from an assistant message whose tool results are not on the path is rejected
- [ ] `List` sorted by `UpdatedAt` desc with `FirstUserText` and name; reads only head/tail of each file

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-036
- **Blocks:** CORE-038
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-037:`
