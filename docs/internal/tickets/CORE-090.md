# CORE-090: decide/classify: System One client

Labels: `core`, `area:decide`, `sprint-14`, `must-have`, `points:5`

## Description

A Go client for the TypeSafe `/v1/systemone` wire format, so any compatible decision-model server (Jev, CLM, Quyet, Vela-compatible) can answer classifier questions.

## Acceptance criteria

- [x] Request and response match pi's `system-one-shared.ts`; base URL, API key and model from `settings.json` `decide.backends`, which names each backend (type, URL, key, model); the policy file (CORE-093) refers to backends only by name
- [x] Errors classified as in `bifrostx` (auth, rate limit, timeout, bad request); a timeout per call from policy
- [x] Cancelled through `ctx`; no goroutine leaks
- [x] Conformance tests against an `httptest` server replaying recorded pi wire fixtures

## Design notes

- **As built:** `classify.SystemOne` (`core/decide/classify/systemone.go`) implements pi's `typesafe-system-one` request and reply, with all three image forms; backends are `classify.BackendConfig` values under `decide.backends` in `settings.json` (`apiKeyEnv` can name the environment variable that holds the key), validated when settings load and opened with `classify.Open`. `classify.WithTimeout` gives any backend the policy's per-call timeout; wiring the policy's value to it is CORE-096. The conformance fixtures in `testdata/systemone/` follow the requests and replies in pi's `typesafe-system-one.test.ts`; none were recorded from a live server, because the API key is still pending. Not ported: Cloudflare's Workers AI envelope (`cloudflare-workers-ai-system-one.ts`), and pi's built-in retries (the tiered classifier moves to the next backend instead). See D-073.

## Details

- **Sprint:** 14 (Decision foundation: classifiers, policy, log)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-089
- **Blocks:** CORE-124
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D0), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/ai/src/api/system-one-shared.ts`, `typesafe-system-one.ts`, `cloudflare-workers-ai-system-one.ts`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-090:`
