# CORE-100: Bash command analysis

Labels: `core`, `area:permissions`, `sprint-16`, `must-have`, `points:3`

## Description

Rules and the classifier need to know what a bash command does, not just its text. Parse it with `mvdan.cc/sh/v3/syntax` into the simple commands it runs. The package is `core/internal/bashparse` (layer 1, CORE-089), so both the permission rules and the classifier hook can use it.

## Acceptance criteria

- [x] `bashparse.Analyze(cmd) Analysis`: each simple command (name, args), plus pipes, `&&`/`||`/`;`, subshells, command substitution, `eval`/`sh -c` (flagged as opaque), redirections with their target paths, `cd` changes, env assignments, `sudo`
- [x] Paths resolved against the working directory, marked inside or outside it
- [x] A command that does not parse is `Opaque`, which every later rule treats as the riskiest case
- [x] Table tests from bashguard's cases plus tricky ones (`rm -rf $(…)`, `curl … | sh`, `> ~/.bashrc`, quoted operators)

## Design notes

- New dependency `mvdan.cc/sh/v3`: record in `DECISIONS.md` (pure Go, BSD-3, widely used by shfmt).
- **As built:** `core/internal/bashparse` (D-080; v3.14.1). `Analyze(cmd, opts...)` takes options (`WithCWD`, `WithHome`) instead of a working-directory argument, so the ticket's `Analyze(cmd)` still compiles. Also handled beyond the list: wrappers (sudo, doas, env, nohup, time, nice, timeout, xargs, ...), `find -exec`, a literal `sh -c` string (analysed, and still opaque), process substitution, here-documents. A shell given a file or its input (`curl ... | sh`) and a computed command name are opaque too. Paths are lexical (no symlinks), a path with an expansion is `Unknown` and never inside. `FuzzAnalyze` ran about 11 million inputs with no findings. Coverage 96.7% (gate 90%). The rules that use it are CORE-101.

## Details

- **Sprint:** 16 (Auto mode: permission rules and risk tiers)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-101
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-100:`
