# CORE-075: grep: pi's ripgrep behaviour

Labels: `core`, `area:tools`, `sprint-11`, `must-have`, `points:5`

## Description

Match pi's `core/tools/grep.ts` (D-059).

## Acceptance criteria

- [x] `rg --no-config --json --line-number --color=never --hidden` (`.git/` excluded)
- [x] Globs passed to ripgrep and matched relative to the search path (pi `6bf2ab9bb`); context lines from rg
- [x] Limits, truncation notices and tool description match pi
- [x] Go fallback follows the same rules (hidden files included); shared tests run on both backends

## Status (2026-11-12, uncommitted)

Done. `grep` now calls ripgrep as pi does: `--no-config --json --line-number --color=never --hidden`, plus larp's `--no-require-git` (`.gitignore` also outside git repositories) and `--sort path` (a deterministic order, which makes it single-threaded), `--glob !.git` (`.git/` excluded), the glob normalized as pi does (a leading `./` is dropped, also after `!`) and passed to ripgrep, `--context N` for context lines (nothing is read to produce them),
run inside the search directory with `.` so the glob is relative to the search path. Output, notices and description follow pi: `path:line: text` and `path-line- text`, no blank lines between files, "No matches found", long lines cut at 500 chars with `... [truncated]`, the output cut at 50 KB, notices in brackets (`N matches limit reached. Use limit=2N for more, or refine pattern`, `50.0KB limit reached`, `Some lines truncated to 500 chars. Use read tool to see full lines`), the limit and context caps are gone (pi has none), and the match limit has pi's rules: the last allowed match keeps its trailing context, a match inside that context is shown as context, and the notice appears only when another match proves one was cut off.
**Both backends feed one collector, so their output is identical** (the Go backend also searches hidden files, skips `.git`, and applies the glob like ripgrep: a path matching it is visited even when an ignore file excludes it, files outside a positive glob are skipped, `!` globs exclude). `GrepDetails` gained `matchLimitReached`, `bytesTruncated`, `linesTruncated`.
Kept differences (to be listed in CORE-077's decisions): paths are shown relative to the working directory (pi: relative to the search path), because the next tool call (`read`) needs them that way; `--sort path`.
Tests: the shared suite runs on both backends and I ran it with the real pinned ripgrep 15.2.0 on the PATH here (the rg half is skipped where ripgrep is absent, as before): options and globs (including `!`, `./`, and relative to `path`), pi's limit rules, the byte limit, CR/CRLF handling, `.git` exclusion, descriptions and the schema.
Not done: a golden comparison against pi's own output (pi's tests were read, not run).

## Details

- **Sprint:** 11 (Tools to pi's behaviour)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-074
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-075:`
