# CORE-086: Skills (rest of PLAN M5)

Labels: `core`, `area:prompt`, `sprint-13`, `must-have`, `points:5`

## Description

Port pi's `skills.ts`.

## Acceptance criteria

- [x] Discovery from `.agents/skills` and `$LARP_HOME/skills`; `SKILL.md` front matter parsed
- [x] Skill descriptions in a `skills` system section; the model reads a full skill with `read`
- [x] RPC `get_commands` lists skills

## Details

- **Sprint:** 13 (Usable harness and skills)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-060
- **Blocks:** none
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-086:`
