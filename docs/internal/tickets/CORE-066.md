# CORE-066: RPC: pi's command and response shape

Labels: `core`, `area:rpc`, `sprint-9`, `must-have`, `points:5`

## Description

Adopt pi's command names, parameters and responses from `modes/rpc/rpc-types.ts` (`pi` at `ab74d4624` (`Builders-Lodge/pi`)). Events keep larp's shape (D-055).

## Acceptance criteria

- [x] `prompt{message, images?, streamingBehavior?}`, `steer`/`follow_up{message, images?}`, `set_model{provider, modelId}`, `new_session{parentSession?}`, `fork{entryId}` returning `{text, cancelled}`, `compact{customInstructions?}`
- [x] Responses `{type: response, id?, command, success, data?}` or `{…, success: false, error}`; larp's error `code` kept as an extra field; `id` optional
- [x] Event lines written bare, as pi does; the `ready` line kept as a larp extra
- [x] larp extras kept: `list_sessions`, `branch`, `shutdown`; `resume_session` replaced by pi's `switch_session`
- [x] Conformance suite in `core/rpc/testdata/conformance` rewritten; `docs/rpc.md` updated

## Status (2026-11-12, uncommitted)

Done, except that CI is unconfirmed. `contract/rpc.go` has pi's command parameters (`message`, `images`, `streamingBehavior`, `provider` and `modelId`, `parentSession`, `customInstructions`, `sessionPath`, `entryId`) and the response envelope
`{type, id?, command, success, data?, error?}` with `code` as a larp extra. `id` is optional and a response without one has none. A line that is not JSON gets `command: "parse"`, as in pi. Event lines are the bare event
(`RPCEventLine` marshals to the event; `UnmarshalRPCOutLine` treats any type other than `ready` and `response` as an event). `resume_session` is replaced by `switch_session` (a file path, or an ID for stores without files);
`fork` is pi's: it forks before a user message and returns its text, and forking at the first message gives an empty session that names its parent. `get_state` answers with pi's `RpcSessionState` fields the engine has so far (`thinkingLevel`, `isStreaming`, `isCompacting`,
`sessionFile`, `sessionName`, `pendingMessageCount`); `steeringMode`, `followUpMode` and `autoCompactionEnabled` come with CORE-068. `compact` takes `customInstructions`, carried through a new `CompactionInput.Instructions` to the
summary compactor (additive); `Agent.CompactWith` is the engine side.
Deviations from pi, in `docs/rpc.md`: `compact` answers when the work is accepted (the result arrives as `compaction_end`), `runId` is an extra in the prompt data, `new_session`/`switch_session`/`fork` always answer `cancelled: false`.
Tests: `core/rpc/server_test.go` (streamingBehavior, optional id, wire form, fork/switch/new_session with a file store, set_model, errors, compact instructions), the conformance files rewritten, `contract` codec tests, the summary instruction test.
The contract version is still `1.0.0`; the switch to 2.0.0 and the changelog entry are CORE-071/072.

## Details

- **Sprint:** 9 (Pi sessions and RPC shape)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-059
- **Blocks:** CORE-067, CORE-068
- **References:** `docs/internal/SPRINT_PLAN.md`, `DECISIONS.md` (D-053 to D-062), `PLAN.md`, `pi/` at `ab74d4624`

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-066:`
