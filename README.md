# L.A.R.P.

A minimal, extensible coding agent for your terminal, written in Go on the [Charm](https://charm.sh) ecosystem.

Give `larp` a task. It talks to a model, reads and edits your code, runs commands, and shows its work as it goes. Every
change it makes passes through a permission layer that asks you first, so it never does more than you allow.

- **Interactive TUI or one-shot CLI.** Chat in the terminal, or script it with `larp -p "fix the failing test"`.
- **Bring any model.** Anthropic, OpenAI, Google, OpenRouter, Groq, Mistral, xAI, DeepSeek, Cerebras and local models
  through Ollama.
- **Safe by default.** Reads run freely. Anything that changes something asks first. Destructive commands such as
  `rm -rf ~`, force pushes and `git reset --hard` are refused in every mode.
- **Sessions you can resume, fork and branch.** Plain JSONL files that are compatible with
  [pi](https://github.com/earendil-works/pi).
- **Subagents, skills and `AGENTS.md`.** Send research to child agents, load skills in the Agent Skills format, and give
  the agent project instructions.
- **Smart model routing (optional).** Small decision models can approve routine tool calls, move hard steps to a
  stronger model, and keep long sessions small.
- **Embeddable.** Use it as a Go library, or drive it from any language over JSON lines (`larp-rpc`).

## Install

Requires **Go 1.27.4 or newer**. With the default `GOTOOLCHAIN=auto`, an older Go downloads the right version for you.

```bash
git clone https://github.com/TangerineGlacier/larp
cd larp/core
go install ./cmd/larp ./cmd/larp-rpc
```

`ripgrep` and `fd` make search faster. If they're missing, larp downloads pinned, checksum-verified releases or falls back
to a built-in Go search.

## Quick start

```bash
export ANTHROPIC_API_KEY=...        # or any supported provider's key

larp                                 # open the interactive TUI
larp -p "fix the failing test"       # run once and print the answer
larp -p --model sonnet:high "…"      # pick a model and thinking level
git diff | larp -p "review this"     # piped input joins the prompt
larp -c                              # continue the last session in this directory
```

You can also store keys from inside the TUI with `/login <provider>`. They're saved in `~/.larp/auth.json`.

### Try it without an API key

```bash
cd core
go run ./examples/minimal                              # a scripted run against a mock model
go run ./cmd/larp -p --mock examples/scripts/hello.json "look around"
```

## Using the TUI

| Key or command | What it does |
|---|---|
| enter | Send. While the agent is working, this steers it |
| ⌥enter | Queue a follow-up while the agent is working |
| esc | Abort the current run |
| ⇧tab | Cycle the permission mode: `ask` → `auto` → `off` |
| ctrl+t | Cycle the thinking level |
| ctrl+y | Copy the last code block |
| `/model` | Pick or switch models |
| `/login`, `/logout` | Manage API keys |
| `/resume`, `/new`, `/fork`, `/name` | Manage sessions |
| `/permissions [ask\|auto\|off\|save]` | Set which tool calls ask first |
| `/help` | List everything |

When the agent wants to change something, you see the command or diff. Press **y** to allow it once, **a** to always
allow it this session, or **n** to deny it, with an optional note to the model.

## Permissions

| Mode | Behaviour |
|---|---|
| `ask` (default) | Reads and read-only commands run. Everything else asks |
| `auto` | A classifier decides. Risky or uncertain calls still ask |
| `off` | Nothing asks. Hard deny rules still apply |

Set the mode with `--permission-mode`, or save it in `~/.larp/settings.json`:

```json
{
  "permissions": {
    "mode": "ask",
    "allow": ["bash(go test)", "bash(make)"],
    "deny":  ["bash(curl)"]
  }
}
```

Print mode (`-p`) has no one to ask, so it refuses changes unless you pass `--approve-tty` or allow them with rules.
Permissions decide what is allowed to run. They don't sandbox it, so run untrusted code in a container.

## Configuration

Everything lives in `~/.larp`. Set `LARP_HOME` to use a different directory.

| File | Purpose |
|---|---|
| `settings.json` | Default model, permissions, model tiers, compaction, prompt caching |
| `hooks.json` | Optional decision-model hooks (auto mode, routing, context management) |
| `AGENTS.md` | Instructions for every project |
| `skills/` | Your skills |
| `agents/` | Your subagent definitions |
| `sessions/` | Saved sessions |

In a project, `AGENTS.md` (or `CLAUDE.md`) files from the repository root down to your working directory are added to
the prompt. Skills in `.agents/skills` are picked up too.

## Embedding

From Go:

```go
a, _ := agent.New(agent.Options{Provider: provider, Tools: reg, Env: env, CWD: env.CWD(), Files: execenv.NewTracker()})
run, _ := a.PromptText(ctx, "Fix the failing test.")
for ev := range run.Events() { /* render */ }
res := run.Wait()
```

From any language, run `larp-rpc` and exchange JSON lines on stdin and stdout.

## Documentation

The full documentation, covering every command, setting, tool, event and API, is in
[`docs/DOCUMENTATION.md`](docs/DOCUMENTATION.md).

## Contributing

```bash
make check    # format, lint, vet, build
make test     # go test -race ./...
```

CI runs on Linux, macOS and Windows.
