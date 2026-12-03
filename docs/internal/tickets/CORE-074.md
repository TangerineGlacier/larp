# CORE-074: rg and fd downloader with pinned, verified binaries

Labels: `core`, `area:tools`, `sprint-11`, `must-have`, `points:3`

## Description

Get `rg` and `fd` the way pi's `utils/tools-manager.ts` does, but verified (D-059).

## Acceptance criteria

- [x] Uses a system `rg`/`fd` when present; otherwise downloads pinned versions into `$LARP_HOME/bin`
- [x] SHA-256 of every release asset pinned in source; mismatch refuses the binary
- [x] macOS, Linux and Windows on x64 and arm64
- [x] `LARP_NO_DOWNLOAD=1` disables downloads (set in tests); on any failure the Go backend is used and one warning event is emitted
- [x] Docker `ExecEnv`: uses binaries inside the container, documented how to provide them

## Status (2026-11-12, uncommitted)

Done. New `internal/toolbin`: `Manager.Ensure` returns a binary from the PATH (`rg`; `fd`/`fdfind`), then one installed earlier in `$LARP_HOME/bin`, then downloads the pinned release (ripgrep 15.2.0, fd 10.5.2) for darwin, linux (static musl) and windows on amd64 and arm64, with one retry for a server error,
a 64 MB cap, a generic `User-Agent: larp`, and no other architecture ever substituted. The SHA-256 of each of the 12 assets is pinned in source; **I verified every one by downloading the asset**, and `LARP_TEST_NETWORK=1 go test ./internal/toolbin -run TestRealDownload` downloads, verifies and runs the pinned release for the current platform
(run here on darwin/arm64). A mismatch is refused and nothing is left behind; the archive is unpacked with the standard library (tar.gz and zip, taking only a regular file with the right base name, so no archive path is ever used), the binary is run with `--version` before it is moved into place atomically, and a binary that does not run is not installed.
`LARP_NO_DOWNLOAD=1` (also `true`, `yes`) switches downloads off. In `tool/builtin`, `resolveBinary` prefers the environment's own PATH (a Docker environment uses the binaries inside its container; it is documented in ARCHITECTURE §6 how to provide them), downloads only for the local machine, and on any failure falls back to the Go backend with one progress update per tool per process.
Tests set `LARP_NO_DOWNLOAD=1` in `TestMain`. Tests: `internal/toolbin/toolbin_test.go` (download and reuse, zip on Windows, wrong checksum, offline, find order, platform without an asset, 404, retry, missing binary, symlink named rg, garbage archive, broken binary, cancellation, limits, the pinned table's consistency),
`tool/builtin/binaries_test.go` (environment PATH wins, no download for a remote environment, download for the local machine, one warning per tool). Not verified here: Windows and Linux runs of the downloaded binaries (the checksums were verified, the execution only on macOS arm64).

## Details

- **Sprint:** 11 (Tools to pi's behaviour)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-075, CORE-076
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-074:`
