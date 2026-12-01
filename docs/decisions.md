# Decision hooks: a guide for policy authors

The decision layer (PLAN D0 to D3) lets small classifier models make narrow decisions inside the agent loop: which
model a step goes to, whether a tool call needs a person, which hidden tools to show. Each decision is a **hook**. This
page says how to turn hooks on and tune them. The design is in `DECISIONS.md` (D-072 onwards); the hooks with their own
pages link to them below.

## Files

Two files configure the layer:

- **`settings.json`** (`$LARP_HOME`) defines the classifier **backends** under `decide.backends`: a local model, a hosted
  decision API or a chat model (`docs/permissions.md` has the types and examples).
- **`hooks.json`** (`$LARP_HOME`, and `.larp/hooks.json` in a project) is the **policy**: per hook, its mode, the backends
  to ask and the levels at which it acts. A project file can only make a policy stricter; looser values are ignored with
  a warning. `larp --show-policy` prints the policy in force.

```json
{
  "hooks": {
    "tools":  { "mode": "on", "tiers": ["local", "gemini"], "floors": [0.8], "thresholds": { "sure": 0.7 } },
    "errors": { "mode": "shadow", "tiers": ["local"], "timeout": "2s" }
  }
}
```

| Field | Meaning |
|---|---|
| `mode` | `off`, `shadow` (decide and record, change nothing; the default) or `on` |
| `tiers` | backends to ask, in order; a hook without tiers does not run |
| `floors` | `floors[i]`: an answer from tier `i` below this confidence goes to the next tier |
| `thresholds` | the hook's named levels (below); most are probabilities in [0, 1] |
| `timeout` | how long one classification may take (default `5s`); on a timeout the hook does nothing |
| `questions.<id>` | per question: `enabled` for optional questions, and `floors` that replace the hook's |
| `actions` | the permission hook only: what auto mode does with each risk tier |

**Start in shadow mode.** A shadow hook asks its questions and writes what it would have done to the session as
decision records, without acting. `larp replay <session> --policy hooks.json` replays a recorded session through the
hooks and prints the records; `scripts/plot-decisions.py` charts them. Turn a hook on when its records look right.

A backend that is down, slow or unsure never fails a run: the hook falls back to doing nothing (the table says what that
means for each) and records the error.

## The hooks

| Hook | When it runs | What it decides | Questions | Thresholds (default) | With no answer | More |
|---|---|---|---|---|---|---|
| `permission` | before a tool call, in auto mode | allow, ask or block, by risk tier | `tier` (Choice); `intent` (Bool, optional, off) | `actions` per tier | asks, as `ask` mode | `docs/permissions.md` |
| `escalate` | after a turn | move the session to the frontier tier when the work looks wrong | `ignored_failure`, `unrequested_changes`, `false_success` (Bool) | one per question (0.7) | stays | `docs/routing.md` |
| `route` | before a user request | the model tier (and thinking level) for the step | `difficulty` (Score) | `frontier` (0.75), `mid` (0.25) | stays on the run's model | `docs/routing.md` |
| `evict` | before a request | replace old tool output that is no longer relevant with a stub | Bool per item | `evict` (0.8) | keeps everything | `docs/context.md` |
| `compact` | before a compaction | keep, summarize or drop each old message | Choice per message | `summarize`, `drop` | the normal compactor | `docs/context.md` |
| `tools` | before a user request | which hidden (deferred) tools to declare | `tool` (Choice, up to 3 tools) or `tool:<name>` (Bool each, up to 16) | `sure` (0.75) | the `tool_search` ranking decides | below |
| `skills` | the session's first user request | which skills the system prompt lists | `skill:<name>` (Bool each) | `count` (20), `include` (0.5) | lists every skill | below |
| `errors` | after a failed tool call | the failure's class, and what code does about it | `class` (Choice) | `sure` (0.7) | leaves the result | below |

### tools (CORE-117, D-105)

Hidden tools (MCP tools, `docs/mcp.md`) save prompt tokens, but a small model rarely finds them with `tool_search` alone.
On each request after you write, this hook picks the hidden tools the request needs and declares them, so the model sees
them from the start. Up to three candidates are one Choice (with "none"); more are a yes/no question each, at most 64,
the ones `tool_search`'s ranking matches for your request asked first. An answer at or above `sure` chooses (a Bool at or
below `1 - sure` drops); anything less sure, and a backend that is down, is settled by the ranking's top three matches.
It only adds tools: declarations never shrink within a session, which keeps the prompt cache. Continuations are not
judged. Up to 64 hidden tools are asked about, so in a typical setup every one is (D-110).

The same hook answers `tool_search`: a search asks whether each hidden tool does what the query asks for, and loads the
sure ones, the most probable first. With nothing sure, a backend that is down, or the hook in shadow mode, the BM25
ranking answers. Each search is a record with the action `search` (or `search:ranking`) and the tool call's ID. A match the
model already has, because the hook declared it or an earlier search loaded it, is named as already available. In the tool selection eval on a local 8B model (`core/mcp/testdata/tooleval/REPORT.md`) it passed 10 of 10 tasks
with every needed tool declared, at 76% fewer input tokens than declaring all 32 tools.

### skills (CORE-118, D-107)

With more skills than `count` (a number, not a probability), the session's first request asks about each skill, and the
prompt lists only those at or above `include` (a missing answer keeps the skill). The choice is saved in the session, so
a resumed session lists the same skills. The list only grows: a skill you invoke with `/skill:<name>` is listed from then
on, and `/skill:<name>` works for every skill whether listed or not.

### errors (CORE-119, D-106)

A failed tool call is classified `transient`, `usage`, `environment` or `real`, and code acts on an answer at least `sure`:

| Class | Action |
|---|---|
| `transient` | retried once, but only tools safe to repeat: `ls`, `find`, `grep`, and MCP tools their server marks read-only or idempotent; others get a note that the failure looks temporary, because a timed-out call may already have done its work |
| `usage` | a note naming the tool's parameters, required ones first |
| `environment` | a note that other arguments will not help, and to tell you what is missing |
| `real` | nothing: the model deals with it |

The error text comes from the tool, so an injection could steer the class; at worst that adds a note or repeats a call
that is safe to repeat.

## Reading the records

Every decision is a `larp.decision` custom entry in the session (and a `decision` event): the hook, what it decided or
would have decided (`action`), whether it acted (`acted`), a one-line reason, the classifier's answers with their
probabilities, the latency and any error. `larp replay` and the plotting script read them; `docs/events.md` has the
event's fields.
