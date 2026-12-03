# CORE-098: Contract: an "ask" verdict and the Approver

Labels: `core`, `area:permissions`, `sprint-15`, `must-have`, `points:5`

## Description

Today `BeforeToolCall` can only allow, block or rewrite. Add a third verdict, ask the user, and a host interface that answers it. This is the seam both pi-style permission gates and auto mode need.

## Acceptance criteria

- [x] `BeforeDecision.Ask *ApprovalRequest{Title, Message, Tier, Options}`; Block from any hook wins over Ask; several Asks for one call become one request
- [x] `contract.Approver` interface: `Approve(ctx, ApprovalRequest) (ApprovalResponse, error)` with responses `allow_once`, `allow_always` (with the rule to add), `deny` (with an optional message to the model); set through `agent.Options.Approver`, or on a running agent with `Agent.SetApprover` (interactive `larp` builds the agent before its TUI exists, D-071)
- [x] No Approver (headless, print mode) resolves an Ask as a block whose reason tells the model the action needs the user's approval
- [x] Asks are presented one at a time in call order when parallel tool calls ask together; other calls keep running; abort cancels a waiting ask and answers the call as aborted
- [x] Events `approval_request` and `approval_resolved` (with `by`: `user`, `rule`, `timeout`, `no_ui`); a configurable timeout resolves as deny
- [x] Contract 2.1.0 entries; abort-matrix rows for "aborted while waiting for approval"

## Design notes

- Record the design in `DECISIONS.md` (a new D-0xx): why a host interface rather than pi's `ctx.ui.confirm` inside the hook, and the no-UI rule.

- **As built:** `contract/approval.go` (`ApprovalRequest`, `ApprovalResponse`, `ApprovalChoice`, `ApprovalBy`, `Approver`, `ApproverFunc`), `BeforeDecision.Ask`, `extension.MergeAsks`, `agent/approval.go` (`Options.Approver`, `Options.ApprovalTimeout`, `Agent.SetApprover`), the two events, order rule 9 in `docs/events.md` and its check in `larptest.CheckEventOrder`, and the abort-matrix row "while waiting for approval". Additions beyond the ticket: `ApprovalRequest.Rule` (the rule "allow always" adds), `Resolved` (the hook learns the outcome), `Offers()`, and `by` values `abort` and `error`. The engine's timeout is off by default (RPC sets one). Design: D-077.

## Details

- **Sprint:** 15 (Shadow mode and the approval contract)
- **Estimate:** 5 points
- **Priority:** Must-have
- **Depends on:** CORE-069
- **Blocks:** CORE-099, CORE-101
- **References:** `docs/internal/SPRINT_PLAN.md` (Phase 3), `PLAN.md` (D3), `DECISIONS.md` (D-060 to D-070), `pi/` at `ab74d4624`, `pi/packages/coding-agent/examples/extensions/permission-gate.ts`, `pi/packages/coding-agent/src/core/extensions/types.ts` (`ctx.ui`, `hasUI`)

## Definition of done

- [ ] Every acceptance criterion has a test that proves it, named in the PR
- [ ] `make check` and `make test` (`go test -race`) green on CI (Linux, macOS, Windows)
- [ ] Every exported identifier has a Go doc comment; no goroutine leaks (goleak)
- [ ] Docs and `DECISIONS.md` updated if behaviour or a decision changed
- [ ] Commit message starts with `CORE-098:`
