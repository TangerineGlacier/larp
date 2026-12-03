# CORE-020: read tool: line numbers, offset/limit, truncation note, binary refusal, images

Labels: `core`, `area:tools`, `sprint-2`, `must-have`, `points:5`

## Description

Implements `read` per ARCHITECTURE §6.

## Acceptance criteria

- [ ] `%6d\t<line>` numbering; `offset` 1-based; `limit` default 2000
- [ ] > 2000 lines or 50 KB → note `[Showing lines X–Y of Z. Use offset=Y+1 to read more.]`
- [ ] Lines > 2000 runes cut with `… [line truncated]`
- [ ] Binary (NUL in first 8 KB, not an image) → `IsError`
- [ ] png/jpeg/gif/webp by magic bytes (`http.DetectContentType` + checks) → `ImageBlock` + size text; > 5 MB refused; refused if model lacks image support
- [ ] Empty file note; BOM stripped from display; CRLF shown without `\r`
- [ ] Offset beyond EOF, directory path → helpful `IsError`
- [ ] Records the read in FileTracker (full-file hash even for partial reads); large files streamed with `bufio.Scanner` (custom buffer) rather than loaded whole when offset is large
- [ ] `Details`: `{path,totalLines,startLine,endLine,truncated}`; concurrency `shared`

## Details

- **Sprint:** 2 (Execution environment, file tools, and parallel execution)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-017, CORE-018, CORE-019, CORE-011
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/internal/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-020:`
