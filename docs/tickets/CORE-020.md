# CORE-020: read tool: line numbers, offset/limit, truncation note, binary refusal, images

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:5`

## Description

Implements `read` per ARCHITECTURE §6.

## Acceptance criteria

- [ ] Output `     1\t<line>` numbering (right-aligned 6 cols); `offset` 1-based; `limit` default 2000
- [ ] Over 2000 lines or 50 KB → truncated with note: `[Showing lines X–Y of Z. Use offset=Y+1 to read more.]`
- [ ] Lines > 2000 chars cut with `… [line truncated]`
- [ ] Binary (NUL byte in first 8 KB, not an image) → isError `"x" is a binary file (N bytes); cannot display`
- [ ] png/jpeg/gif/webp (by magic bytes, not extension) → `ImageBlock` + text block with dimensions/size; > 5 MB refused; refused if model `supportsImages` is false
- [ ] Empty file → `(empty file)` note; BOM stripped from display; CRLF shown without `\r`
- [ ] Offset beyond EOF → isError stating file length
- [ ] Directory path → isError suggesting `ls`
- [ ] Records the read in FileStateTracker (full-file hash even for partial reads)
- [ ] `details`: `{path, totalLines, startLine, endLine, truncated}`

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-018, CORE-019, CORE-011
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-020:`
