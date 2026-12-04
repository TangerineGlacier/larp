# CORE-031: edit tool: schema, stale check, atomic write, unified diff details

Labels: `core`, `area:tools`, `sprint-4`, `must-have`, `points:3`

## Description

Wire the edit engine into the `edit` tool with I/O, stale-write protection and UI details (`go-udiff`). Back-fill the overwrite diff in `write`.

## Acceptance criteria

- [ ] Schema `{path, edits:[{oldText,newText,replaceAll?}] (minItems 1)}`
- [ ] Missing file → `IsError` suggesting `write`; stale → `IsError` asking to re-read
- [ ] Atomic write; FileTracker updated
- [ ] `Details`: `{path,diff,firstChangedLine,replacements}`; model content is a short summary
- [ ] Concurrency `keyed` on realpath
- [ ] Edge tests: CRLF, BOM, empty file, no trailing newline, emoji/combining marks, changed on disk mid-session, outside CWD

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-029, CORE-018, CORE-021
- **Blocks:** CORE-034
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-031:`
