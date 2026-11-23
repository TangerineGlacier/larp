# Routing between models

larp can run a session on a cheaper model and move it to a stronger one when the work goes wrong (PLAN D1, Sprint 17).
It is part of the decision layer: off unless you set it up, and in `shadow` mode, which only records what it would do,
until you turn it `on`.

## Model tiers

`$LARP_HOME/settings.json` names three tiers (D-090). Each is a model reference as `--model` takes it:

```json
{
  "models": {
    "tiers": {
      "small": "google/gemini-4-argon:low",
      "mid": "anthropic/claude-sonnet-5-5",
      "frontier": "anthropic/claude-opus-5-5:high"
    }
  }
}
```

A reference that does not resolve stops `larp` and `larp-rpc` with the same message `--model` gives. A tier you leave
out is the session's model. `larp --list-tiers` prints each tier's model, context window and prices, and
`larp --model tier:mid` starts a session on the mid tier's model.

## Verify, then escalate

The `escalate` hook (CORE-106) checks the work after each turn that did something, meaning it called a tool other than
`read`, `ls`, `find` or `grep`. It also checks the last turn of a run that did something, where the model reports what
it did. It asks the hook's classifier three yes-or-no questions about the user's request, the steps since (each tool
call with the end of its output) and the model's latest text:

| Question ID | Asks | Default threshold |
|---|---|---|
| `ignored_failure` | Did a test, build, lint or type check fail, and the model carry on without fixing or reporting it? | 0.7 |
| `unrequested_changes` | Were files or state changed that the request did not ask for? | 0.7 |
| `false_success` | Does the model claim a success that the tool output contradicts? | 0.7 |

If any answer's probability is at or above its threshold, the session switches to the `frontier` tier. A switch in the
middle of a run takes effect from the next turn. A switch on the turn that would end the run keeps the run going for one
more turn, with a note to the frontier model naming the problem and asking it to fix it before reporting. The switch is
recorded as a `model_change` in the session, plus a decision record (`larp decisions <session>`) giving the reason.

The switch is sticky: on the frontier model the hook asks nothing more, and it never switches back. `/model` (or
`--model`) is how you change back. The hook escalates only from the `small` or `mid` tier's model, or, when you set
neither, from whatever the session runs. A model you picked outside the tiers you set is left alone, and with no
`frontier` tier there is nothing to escalate to. The session's thinking level carries over to the frontier model; the
tier's own `:level` is applied by the request router (CORE-107).

A classifier that is down or times out never escalates. The questions read tool output, which a prompt injection could
control. At worst that causes or prevents an escalation: it changes the model and the cost, never what a tool call is
allowed to do.

`$LARP_HOME/hooks.json`, with a backend from `decide.backends` (see `docs/permissions.md` for backends):

```json
{
  "hooks": {
    "escalate": {
      "mode": "on",
      "tiers": ["local"],
      "thresholds": {"false_success": 0.6},
      "questions": {"unrequested_changes": {"enabled": false}}
    }
  }
}
```

`thresholds` sets a question's trigger (lower is stricter), and `questions.<id>.enabled: false` stops asking it.
`floors` and per-question `floors` send unsure answers to the next backend, as for the permission hook.
