# CORE-076: find: pi's fd behaviour

Labels: `core`, `area:tools`, `sprint-11`, `must-have`, `points:3`

## Description

Match pi's `core/tools/find.ts` (D-059).

## Acceptance criteria

- [x] `fd --glob --color=never --hidden`, `--no-require-git` outside git repositories, `--max-results`
- [x] Leading `./` in patterns ignored; Windows path patterns work
- [x] Go fallback follows the same rules; shared tests run on both backends

## Status (2026-11-12, uncommitted)

Done. `find` is now pi's `find`: `fd --color=never --hidden --glob --max-results limit+1`, `--no-require-git` outside git repositories (found with the same enclosing-repository check as pi), `--full-path` for a pattern with a `/`, a leading `./` dropped, a relative path pattern prefixed with `**/` (fd matches the absolute path), `\` turned into `/` on Windows for the local machine
(the pinned fd 10.5.2 matches full-path globs on Windows natively; pi's minimatch workaround is for fd before 10.5.1, so a *system* fd older than that on Windows could still fail to match path patterns), and `--exclude .git`. Files and directories are listed (directories end with "/"), the limit/byte notices and "No files found matching pattern" are pi's, the limit has no maximum, and `FindDetails` has `resultLimitReached` and `bytesTruncated` instead of `total`.
**The Go backend returns the same results**: hidden files in, `.git` out, ignore files honoured (including those of parent directories outside a repository, as fd and ripgrep do), directories listed, `*` not crossing `/`, `src/**` not matching `src` itself, and fd's smart case (an all-lowercase pattern ignores case). Both validate the glob first, so a malformed one reads the same ("Invalid glob pattern"). New `BackendFd`.
Verified against the real pinned fd 10.5.2 and ripgrep 15.2.0 on this machine (macOS arm64): the shared suite (`findBackends`: both backends over the same tree) passes with them on the PATH and skips the fd half without. Kept difference: paths are shown relative to the working directory, not the search path (as for grep); results are sorted (fd's own order is arbitrary).
Not verified here: Windows path patterns (the normalization is unit-tested through the pattern preparation only) and Docker (the PATH inside a container is used as documented).

## Details

- **Sprint:** 11 (Tools to pi's behaviour)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-074
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-076:`
