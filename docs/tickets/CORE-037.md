# CORE-037: Session tree: resume, branch, fork, list

Labels: `core`, `area:session`, `sprint-5`, `must-have`, `points:5`

## Description

Tree operations over `id`/`parentId`: rebuild context along the leaf path, move the leaf to branch, copy a path into a new file to fork, list sessions with summaries.

## Acceptance criteria

- [ ] `pathTo(entryId)` returns root→entry; `buildContext()` applies the latest compaction on the path
- [ ] `branchFrom(entryId)` appends a `branch` entry; subsequent appends have `parentId` = branch point; reopening the file lands on the new leaf
- [ ] `fork(sessionId, entryId)` creates a new file with header `parentSessionId`, `forkedFromEntryId`, containing the path entries (ids preserved)
- [ ] Branching from a tool-call assistant message whose results are not on the path is rejected (would orphan calls) with a clear error; branching from the matching tool result is allowed
- [ ] `list({cwd, limit})` sorted by `updatedAt` desc, includes `firstUserText` and `name` metadata; reads only the head/tail of each file

## Details

- **Sprint:** 5 (Sessions and RPC)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-036
- **Blocks:** CORE-038
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-037:`
