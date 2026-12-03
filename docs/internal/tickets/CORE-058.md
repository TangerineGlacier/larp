# CORE-058: Contract 2.0: pi message and content-block shapes

Labels: `core`, `area:contract`, `sprint-8`, `must-have`, `points:5`

## Description

Reshape `contract/message.go` to pi's types (`packages/ai/src/types.ts`, `pi` at `ab74d4624` (`Builders-Lodge/pi`)). Field names and JSON tags match pi exactly. larp-only data stays as optional fields that pi ignores (D-053).

## Acceptance criteria

- [x] Roles `user`, `assistant`, `toolResult`, `system` (system shape lands in CORE-060)
- [x] Blocks: `text{text, textSignature?}`, `thinking{thinking, thinkingSignature?, redacted?}`, `image{data, mimeType}`, `toolCall{id, name, arguments, argumentsError?, thoughtSignature?, namespace?}`
- [x] User `content` decodes from a string or a block list; encoding follows pi
- [x] `StopReason` is pi's set (`stop`, `length`, `toolUse`, `error`, `aborted`, plus `pending`/`deferred` decoded)
- [x] `Usage{input, output, cacheRead, cacheWrite, cacheWrite1h?, reasoning?, totalTokens, cost{input, output, cacheRead, cacheWrite, total, totalFromProvider?}}`
- [x] Assistant: `api, provider, model, responseModel?, responseId?, thinkingLevel?, providerThinkingLevel?, usage, stopReason, errorMessage?, timestamp, durationMs?`. Tool result: `toolCallId, toolName, content, details?, isError, timestamp, durationMs?`
- [x] larp extras, all optional: message `id`, user `origin`, `cacheHint` on messages and blocks
- [x] Golden fixtures taken from pi's own message JSON decode and re-encode to the same JSON (key order aside)
- [x] Sealed unions, no-`any` and layering archtests still pass

## Status (2026-11-12, uncommitted)

Done, with one open item: the `system` role and `SystemMessage` arrive in CORE-060 (the roles criterion stays unchecked).

- `contract/message.go` is pi's JSON. Go identifiers kept their spelling (`Args`, `ArgsError`, `Signature`, `InputTokens`, …), so the
  engine compiled unchanged; the table in `CONTRACTS_CHANGELOG.md` (CORE-071) maps old to new. `Usage.TotalTokens` is now a field
  (the old method is `SumTokens`); `UsagePatch` uses the same JSON names and recomputes the total.
- Decisions: `usage` and `api` are always written for assistants (pi requires them); an all-zero usage or cost decodes to nil, so
  the nil-means-unknown rule and the round trip both hold. A plain-string `content` decodes to one text block and always encodes as
  an array.
- Evidence: all 1,446 current-shape messages in pi's two session fixtures decode, and round-trip identically (empty strings and a
  legacy `partialJson` field from an old pi excepted). The 3 `bashExecution` messages fail until CORE-062.
- Not preserved: pi fields this contract doesn't model (`diagnostics`, `rawStopReason`, `endTurn`, `deferred`, `nestedCalls`,
  tool-result `usage`) are dropped on re-encode.
- Goldens: `testdata/messages/pi_*.json` are real pi messages; the round-trip comparison ignores key order.

## Details

- **Sprint:** 8 (Unblock and pi message shapes)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** none
- **Blocks:** CORE-059, CORE-060, CORE-061
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-058:`
