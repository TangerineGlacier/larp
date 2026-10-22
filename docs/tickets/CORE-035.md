# CORE-035: Integration test: read → edit → bash in a temp repo with golden event sequence

Labels: `core`, `area:testing`, `sprint-4`, `must-have`, `points:3`

## Description

The flagship end-to-end test from the spec.

## Acceptance criteria

- [ ] Temp dir with `src/math.js` (bug) and a `test.js`; MockProvider script: read file, parallel read of test, edit fix, run `node test.js`, final text
- [ ] Asserts final file bytes exactly
- [ ] Asserts the full event-type sequence against `test/fixtures/sequences/read-edit-bash.txt` (seq/ts normalized)
- [ ] Asserts every event JSON round-trips
- [ ] Runs on all 3 OSes

## Details

- **Sprint:** 4 (Edit, search, and the headless API)
- **Estimate:** 3 points
- **Priority:** Must-have
- **Depends on:** CORE-034
- **Blocks:** none
- **References:** `docs/ARCHITECTURE.md`, `docs/SPRINT_PLAN.md`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `npm run check` and `npm test` green on CI (Linux, macOS, Windows)
- [ ] Public types and functions have TSDoc
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-035:`
