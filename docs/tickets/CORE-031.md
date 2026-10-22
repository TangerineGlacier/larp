# CORE-031: edit tool: schema, stale check, atomic write, unified diff details

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:3`

## Description

Wire the edit engine into the `edit` tool with file I/O, stale-write protection and UI details. Also back-fill the overwrite diff in `write`.

## Acceptance criteria

- [ ] Schema: `{path, edits: [{oldText, newText, replaceAll?}] (minItems 1)}`
- [ ] Missing file → isError suggesting `write`; stale file → isError asking to re-read
- [ ] Writes atomically; updates FileStateTracker
- [ ] `details`: `{path, diff (unified, 3 lines context), firstChangedLine, replacements}`; model content is a short summary, not the diff
- [ ] Concurrency `keyed` on realpath
- [ ] Edge tests: CRLF file, BOM file, empty file, no trailing newline, emoji/combining marks, file changed on disk mid-session, path outside cwd

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-029, CORE-018, CORE-021
- **Blocks:** CORE-034
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-031:`
