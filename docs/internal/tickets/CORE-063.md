# CORE-063: Session format v3: header and entries

Labels: `core`, `area:session`, `sprint-9`, `must-have`, `points:5`

## Description

Replace the larp v1 session format with pi's v3 (D-053). v1 support is dropped with no converter (D-053).

## Acceptance criteria

- [x] Header `{type: session, version: 3, id, timestamp (ISO), cwd, parentSession?}`
- [x] Entry base `{type, id, parentId, timestamp (ISO)}`; entries `message`, `model_change{provider, modelId}`, `thinking_level_change`, `usage`, `compaction`, `branch_summary`, `custom`, `custom_message`, `context_edit`, `label`, `session_info`, with pi's fields
- [x] larp's `branch` entry kept as a larp-only entry type
- [x] Unknown entry types preserved verbatim; files with `version` other than 3 refused with a clear error
- [x] Torn-line repair, 0600 permissions and single-write appends kept (D-044); fuzz and differential decoder tests updated

## Status (2026-11-12, uncommitted)

Done. `contract/session.go` is pi's v3: header `{type, version: 3, id, timestamp, cwd, parentSession}`, entry base `{type, id, parentId, timestamp}`, and the entries
`message`, `model_change{provider, modelId}`, `thinking_level_change`, `usage`, `compaction{summary, firstKeptEntryId, tokensBefore, details, usage, fromHook, systemMessage}`,
`branch_summary`, `custom{customType, data}`, `custom_message`, `context_edit`, `label`, `session_info`; larp's `branch` stays as a larp-only entry, and `metadata` is gone
(`session_info` carries the name). `EntryTime` is milliseconds in Go and an ISO 8601 string in the file (a number is also read). Files with any other version are refused with
an error naming pi's v1/v2 and larp's former v1; nothing is converted (D-053). Forks set `parentSession` to the parent's file path.

Context rebuilding follows pi's projection: the compaction entry becomes its system snapshot plus the summary (message id, time and size come from the entry), system entries in the kept range are
folded into the snapshot and dropped, the latest compaction wins, `custom_message` and `branch_summary` entries are in the context, and messages from pi, which carry no `id`, get their entry's.
The engine's compaction now matches: it snapshots the whole current system state, and `entryFor` also matches entry IDs.
Kept: torn-line repair, 0600 files, single-write appends, tolerant reader. Tests: round trip for every entry type (driven by the codec's own table, so a new type without a case fails), the
projection cases above on both stores, the old-version refusals, a new entry fuzz target (8M executions clean) and updated file fuzz seeds.
Left for CORE-064: applying `context_edit`, restoring the thinking level and model, tree operations. Left for CORE-065: loading real pi files.


- **Sprint:** 9 (Pi sessions and RPC shape)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-062
- **Blocks:** CORE-064
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-063:`
