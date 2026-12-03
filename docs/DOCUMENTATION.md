---
title: L.A.R.P. Documentation
description: The complete reference for L.A.R.P., a minimal, extensible coding-agent harness written in Go on the Charm ecosystem.
---

# L.A.R.P. Documentation

L.A.R.P. is a minimal, extensible **coding-agent harness** written in **Go** on the [Charm](https://charm.sh) ecosystem
(Bubble Tea, Bubbles, Lip Gloss, Glamour, Fang). You give it a task; it talks to a language model, runs tools (read,
write, edit, bash, grep, find, ls, and more) on your code, and streams everything it does as one typed event stream that
a terminal UI, a web UI, a benchmark or your own Go program can consume.

It adds a **decision layer**: small, fast classifier models that decide permissions, route between cheap and expensive models, evict stale context
and plan compaction.

This page is the single, complete reference. The per-topic files in `docs/` go deeper on each area; links to them are
at the end of every section and in the [documentation map](#33-documentation-map).

---

## Contents

1. [At a glance](#1-at-a-glance)
2. [Project status](#2-project-status)
3. [Install and quick start](#3-install-and-quick-start)
4. [The `larp` command line](#4-the-larp-command-line)
5. [The interactive TUI](#5-the-interactive-tui)
6. [Models and providers](#6-models-and-providers)
7. [Configuration reference](#7-configuration-reference)
8. [Sessions](#8-sessions)
9. [System prompt, context files and skills](#9-system-prompt-context-files-and-skills)
10. [Built-in tools](#10-built-in-tools)
11. [Permissions](#11-permissions)
12. [The decision layer](#12-the-decision-layer)
13. [Auto mode](#13-auto-mode)
14. [Routing between models](#14-routing-between-models)
15. [Managing the context](#15-managing-the-context)
16. [Subagents and background jobs](#16-subagents-and-background-jobs)
17. [Architecture](#17-architecture)
18. [Agent loop semantics](#18-agent-loop-semantics)
19. [Contracts](#19-contracts)
20. [Event stream reference](#20-event-stream-reference)
21. [JSON-lines RPC (`larp-rpc`)](#21-json-lines-rpc-larp-rpc)
22. [Writing extensions](#22-writing-extensions)
23. [Using the engine from Go](#23-using-the-engine-from-go)
24. [Integrating as a teammate workstream](#24-integrating-as-a-teammate-workstream)
25. [Development](#25-development)
26. [Testing strategy](#26-testing-strategy)
27. [Performance](#27-performance)
28. [Evals and measured results](#28-evals-and-measured-results)
29. [Roadmap and project history](#29-roadmap-and-project-history)
30. [Decisions index](#30-decisions-index)
31. [Deviations from pi](#31-deviations-from-pi)
32. [Glossary](#32-glossary)
33. [Documentation map](#33-documentation-map)

---

## 1. At a glance

| | |
|---|---|
| **What** | A coding agent: an agent loop, tools, sessions, an event stream, real model providers, a CLI, a TUI and an RPC server |
| **Language** | Go 1.27.4 or newer |
| **Terminal stack** | Charm: Bubble Tea v2, Bubbles v2, Lip Gloss v2, Glamour v2, `charm.land/log`, Fang |
| **Module** | `github.com/code-larp/larp/core` |
| **Binaries** | `larp` (CLI + interactive TUI), `larp-rpc` (JSON lines over stdin/stdout) |
| **Contract version** | `2.0.0` (pi-shaped messages, sessions and RPC); `2.1.0` additive changes pending for the close of Phase 3 |
| **Release** | `core/v1.0.0-rc.1` on contract 2.0.0 (2026-11-15) |
| **Providers** | Anthropic, OpenAI, Google, OpenRouter, Groq, Mistral, xAI, DeepSeek, Cerebras (through [Bifrost](https://github.com/maximhq/bifrost)); local llama.cpp, LM Studio and Ollama with no setup; any OpenAI-compatible server via `/providers` |
| **Platforms** | Linux, macOS, Windows (all tested in CI with `-race`) |
| **Home directory** | `$LARP_HOME`, default `~/.larp` |

**Core ideas**

- **One event stream.** Every run emits typed, JSON-safe events with strict ordering guarantees. The TUI, the web UI (over
  RPC), benchmarks and extensions all read the same stream.
- **No tool call is ever left without a result**, even on abort, error or truncated output.
- **Tools never touch the OS directly.** They go through an `ExecEnv`, so the same tool suite runs locally, in Docker or
  in a VM.
- **Append-only JSONL sessions** in pi's v3 format, with resume, branching, forking and compaction that keeps the full
  history on disk.
- **Compiled-in extensions** with typed hooks (Go has no safe dynamic loading).
- **Permission layer** with hard deny rules, allow rules and three modes (`ask`, `auto`, `off`).
- **Decision layer**: classifier backends answer closed questions with probabilities; every hook starts in `shadow` mode
  and is measured before it acts.
- **Charm at the edges only.** Engine packages import no UI library; `teabridge` adapts the stream to Bubble Tea.

---

## 2. Project status

| Area | State |
|---|---|
| Engine: loop, tools, sessions, compaction, RPC, headless, extensions (Sprints 0–7) | Implemented |
| Pi alignment: messages, sessions v3, RPC commands, decision hooks, fuzzy edit, rg/fd (Sprints 8–11) | Implemented |
| Real models via Bifrost, model catalog, `larp` CLI, settings, skills (Sprints 12–13) | Implemented |
| Decision foundation: classifiers, policy, decision log, shadow replay (Sprints 14–15) | Implemented |
| Approvals (`Ask`/`Approver`), permission modes and rules, auto mode (Sprints 15–16) | Implemented |
| Routing: model tiers, verify-then-escalate, request router, routing eval (Sprint 17) | Implemented |
| Context: cache breakpoints, cache stats, eviction, decision compactor, context eval (Sprint 18) | Implemented; eviction and decision compaction stay in shadow (D-099) |
| Subagents and background jobs (PLAN S1, CORE-127/128) | Implemented in `larp` and `larp-rpc` |
| Model catalog from models.dev at run time (CORE-129/130) | Implemented |
| Interactive TUI, Sprints T1–T4 (app.Runtime, models and keys, approvals and rules, editor, sessions, footer, diffs, thinking, collapsible output, model picker, settings view, images, subagent and job views, custom providers, local models, speed, light terminals) | Done |
| TUI backlog TUI-028–034 (`!command`, `/compact`, `/export`, `/larp`, `$EDITOR`, `/providers`) | Done |
| Sprint 19: cache warmer, `tool_search` over deferred tools, tool shortlist, skill selection, error classes | Implemented |
| Sprint 20: MCP client, tool-selection eval, Phase 3 release | Implemented; CI on all three platforms and the release tag are open (CORE-122) |
| Agentic memory (PLAN D4), multi-agent teams (F1), telemetry (L2) | Not ticketed |
| OAuth subscription logins (L1) | Not planned (Anthropic does not allow third-party tools to use subscription credentials) |

---

## 3. Install and quick start

### Requirements

- **Go 1.27.4 or newer.** Bifrost requires 1.27.3, and 1.27.4 fixes a `net/http` vulnerability the code reaches (D-025,
  D-061). An older local Go works too: with the default `GOTOOLCHAIN=auto` the go command downloads the version
  `core/go.mod` asks for.
- Optional: `ripgrep` and `fd` (otherwise pinned, checksum-verified releases are downloaded on demand, or a Go fallback
  is used), `git`, Docker (for the Docker `ExecEnv`).

### Build

```bash
git clone https://github.com/code-larp/larp
cd larp/core
go build ./cmd/larp ./cmd/larp-rpc
```

### Try it without an API key

The demos use `larptest.MockProvider`, which replays a scripted model:

```bash
cd core
go run ./examples/minimal                          # a scripted run, one styled line per event
go run ./examples/minimal -scenario fix-bug        # read, edit and test a real Go package (see -h for all)
go run ./examples/tea                              # the same engine inside a Bubble Tea program
go run ./cmd/larp-rpc --mock examples/scripts/hello.json --cwd . --memory   # JSON-lines RPC on stdin/stdout
go run ./cmd/larp -p --mock examples/scripts/hello.json "look around"         # the CLI, scripted
```

A mock script is a list of turns, each with text and optional tool calls:

```json
{
  "turns": [
    {"text": "Let me look around.", "toolCalls": [{"name": "ls", "args": {}}]},
    {"text": "The workspace is ready."}
  ]
}
```

### Run with a real model

```bash
export ANTHROPIC_API_KEY=...
larp                                                 # the interactive TUI
larp -p "fix the failing test"                       # print mode: prints the final answer
larp -p --model sonnet:high --mode json "…"          # every event as a JSON line
git diff | larp -p "review this diff"                # piped input joins the first message
larp -c -p "now update the docs"                     # continue the latest session in this directory
larp --resume                                        # choose a session of this directory in the TUI
larp --resume <name|id>                              # resume one by name, ID, ID prefix or .jsonl path
```

No key at all? Start llama.cpp, LM Studio or Ollama and pick its model in `/model` ([Local models](#local-models)).

> **Note.** In print mode the default permission mode (`ask`) has nobody to ask, so `larp -p` **refuses a command that
> changes things** unless you pass `--approve-tty`, add allow rules, or pass `--permission-mode off` (ideally in a
> sandbox). See [Permissions](#11-permissions).

---

## 4. The `larp` command line

```
larp [flags] [message...]
```

Without `-p`, `larp` opens the [interactive TUI](#5-the-interactive-tui). With `-p` it runs non-interactively and exits.

### Flags

| Flag | Default | Meaning |
|---|---|---|
| `-p`, `--print` | false | Run non-interactively and exit |
| `--mode` | `text` | Output: `text` (the final answer) or `json` (every event as a JSON line; the last line of each run is `agent_end`) |
| `-m`, `--model` | | Model: `provider/id`, a bare id, or part of one, with an optional `:thinking-level`; also `tier:<name>` |
| `--thinking` | | Thinking level: `off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max` |
| `-C`, `--cwd` | `.` | Working directory for the agent's tools |
| `-c`, `--continue` | false | Continue the most recent session in the working directory |
| `-r`, `--resume` | | Resume a session by name (case-insensitive; the newest if reused), ID, unique ID prefix or `.jsonl` path. Without a value, opens the TUI on this directory's session list (refused with `-p`, `-c`, `--no-session` or a message) |
| `--no-session` | false | Do not save the session |
| `--home` | `$LARP_HOME` or `~/.larp` | L.A.R.P. home for sessions and settings |
| `--max-turns` | 0 | Maximum turns per message (0 = `maxTurns` in settings, else 50) |
| `--max-output-tokens` | 0 | Cap each response's output tokens below the model's limit (0 = `maxOutputTokens` in settings, else the model's limit). OpenRouter reserves credit for the whole limit, so a small balance needs a cap |
| `--compactor` | `digest` | Context compaction: `digest` (deterministic) or `summary` (asks the model, falls back to digest) |
| `--mock` | | Replay a MockProvider script instead of a real model (testing) |
| `--approve-tty` | false | With `-p`, ask on the controlling terminal before a tool call that needs approval |
| `--permission-mode` | `ask` | `ask`, `auto` or `off` (hard deny rules still apply in `off`) |
| `--show-policy` | | Print the decision-layer policy (`hooks.json`) as loaded, and exit |
| `--list-tiers` | | Print the model tiers with context window and prices, and exit |
| `-v`, `--verbose` | false | Log engine diagnostics to stderr |

### Subcommands

| Command | What it does |
|---|---|
| `larp decisions <session> [--home dir]` | Export a session's decision records as JSON lines |
| `larp replay <session> --policy hooks.json [-o out] [--home dir]` | Run the decision hooks, in shadow mode, over a recorded session: the recorded replies are the model and the recorded tool results are the tools. Writes decision records as JSON lines (plot with `scripts/plot-decisions.py`). Also opens a subagent's session file |

### Behaviours

- **Piped input** joins the first message: `git diff | larp -p "review this diff"`.
- **Skills** can be sent directly: `larp -p "/skill:<name> …"`.
- **Approvals with no one to ask**: in `-p` mode without `--approve-tty` a call that would ask is refused and the model is
  told it needs the user's approval and not to retry unchanged.
- **Replies that stop short say why**: a reply cut off at the output limit, an empty reply, a provider failure (with
  what to do) or the turn limit prints a note on stderr.
- **Stopping**: ctrl+c or SIGTERM stops `larp -p` at once (exit code 130), even while it reads a pipe that never closes;
  a second one quits whatever larp is doing.

---

## 5. The interactive TUI

`larp` without `-p` opens a Bubble Tea TUI (`core/cmd/larp/internal/tui`) built over `app.Runtime`. It starts on a
screen with the LARP logo. Assistant replies are rendered as Markdown with Glamour, code blocks are syntax-highlighted
with Chroma, `edit` and `write` calls show as diffs, thinking blocks show folded, and tool output collapses to one line
(ctrl+o expands the latest). A resumed session renders like the live run. The footer shows the model, context use
against the window, cost, cache hit ratio and thinking level.

### Slash commands

`/` opens a completion menu, which also completes arguments. `/help` lists the commands in groups.

| Group | Command | Arguments | What it does |
|---|---|---|---|
| Model | `/model` | `[provider/id[:level]]` | Pick a model (each provider's newest first, deprecated ones hidden, recent models on top), or switch directly |
| Model | `/login` | `[provider]` | Store an API key in `$LARP_HOME/auth.json` (wins over the environment variable) |
| Model | `/logout` | `<provider>` | Remove a stored key |
| Model | `/providers` | | Add, edit, refresh or remove OpenAI-compatible providers ([Custom providers](#custom-providers)) |
| Model | `/thinking` | `[level]` | `off`, `minimal`, `low`, `medium`, `high` (ctrl+t cycles) |
| Permissions | `/permissions` | `[ask\|auto\|off\|save]` | Set the mode for the session; `save` makes it the default |
| Permissions | `/approvals` | | List saved always-allow rules and this session's grants; remove a saved rule |
| Session | `/resume` | `[name\|id]` | Pick a session of this directory, or resume one by name or ID |
| Session | `/new`, `/clear` | | Start a new session: a clean screen and an empty context (the old one stays in `/resume`) |
| Session | `/fork` | | Branch a new session from an earlier message |
| Session | `/name` | `<text>` | Name this session |
| Session | `/larp` | `[notes]` | Explore the repo read-only and write or improve the project's `AGENTS.md` (larp's `/init`) |
| Session | `/compact` | `[focus]` | Compact the context now; the text says what to keep. esc stops it |
| Agents | `/children` | | List this session's subagents; open one's transcript |
| Agents | `/jobs` | | List background jobs; show one's output or kill it (ctrl+x) |
| Transcript | `/export` | `[path\|clipboard]` | Save the conversation as Markdown (`larp-<name>-<time>.md` here by default; asks before overwriting), or copy it |
| Transcript | `/mouse` | `[on\|off]` | On (default): the wheel scrolls and dragging selects and copies. Off: your terminal's own selection, no wheel |
| Transcript | `/copy` | `[n]` | Copy code block *n* (default: the last) |
| Transcript | `/expand`, `/collapse` | | Show every tool output, diff and thinking block whole, or fold them back |
| Other | `/editor` | | Write the prompt in `$VISUAL` / `$EDITOR` (ctrl+g) |
| Other | `/settings` | | Change settings (model, permissions, context, agents, display) and save them to `settings.json` |
| Other | `/help` | | List the commands |
| Other | `/quit`, `/exit` | | Leave larp (also `:q`, ctrl+c twice) |
| | `/skill:<name>` | `…` | Not a command: expanded into the skill's instructions and sent to the model |

While a `!` command runs, `/new`, `/resume`, `/fork`, `/larp` and `/compact` wait for it. Grants stay with the session
they were given in.

### Keys

| Key | Action |
|---|---|
| enter | Send (while a run is active: steer, injected at the next turn boundary) |
| alt+enter (⌥enter) | While running: queue a follow-up; otherwise insert a newline |
| shift+enter, ctrl+j | Insert a newline |
| ↑ / ↓, ctrl+p / ctrl+n | Recall earlier prompts (or move in a menu) |
| tab | Complete from the menu |
| esc | Close a menu; while running, stop the run |
| ctrl+c | Stop the run (and cancel an open question); a second ctrl+c within 2 s quits |
| shift+tab (⇧tab) | Cycle the permission mode `ask` → `auto` → `off` |
| ctrl+t | Cycle the thinking level |
| ctrl+o | Expand the latest tool output, diff or thinking block |
| ctrl+g | Write the prompt in `$EDITOR` |
| ctrl+v | Paste an image from the clipboard into the prompt (backspace on an empty prompt removes the last) |
| ctrl+y | Copy the last code block |
| ctrl+l | Redraw the screen |
| pgup / pgdown, mouse wheel | Scroll the transcript |
| drag, double-click, triple-click | Select text in the transcript (copied when you let go), a word, a line. `/mouse off` hands the mouse to your terminal instead |

### Mentioning files and directories (`@`)

Type `@` in the prompt to attach a file or directory to the message. The menu lists the working directory's
entries (directories first); `@docs/` lists a directory, and a word with no slash (`@permissions`) searches below the
working directory by name. What `.gitignore` and `.ignore` leave out, `.git`, hidden entries (until you type a dot) and
credentials are not offered. tab or enter fills the path in; a directory opens its entries.

When the message is sent, each `@path` that exists is attached after your text: a file's contents (the first 100 KB;
a binary file is not attached) or a directory's listing (up to 300 entries), and the transcript says what was
attached. You may mention a path outside the working directory (`@../PLAN.md`, `@~/notes/x.md`, `@/tmp/log.txt`): you
named it, and the transcript says it is outside. Credentials (and a symlink that leads to one) are never attached: it
says `Not attached @path: it can hold credentials`. A word that names no path (`@google`, an e-mail address) is left
as it is.

### Running commands yourself (`!`)

`!command` runs a shell command in the working directory, with the bash tool's environment and output limits but no
timeout, and without a model turn. It shows like a bash call and joins the conversation, so the model sees it next turn;
`!!command` keeps it from the model. esc or ctrl+c stops it. You typed it, so the permission layer does not judge it.

### The approval dialog

Before a tool call that the permission layer asks about, the dialog shows the call (the command, an edit's diff) and you
answer:

| Key | Answer |
|---|---|
| **y** | Allow once |
| **a** | Allow always. Offers how wide the rule is, narrowest first: the exact command, its first words (`bash(go test)`) or the whole tool; for `write`/`edit`, the file's directory (`edit(/repo/docs)`) or the whole tool; for reads outside the project, the directory (`dir(/var/log)`) |
| **s** (when choosing the rule) | Also save the rule to `permissions.allow` in `$LARP_HOME/settings.json`, so it applies to every session |
| **n** / esc | Deny, with an optional note to the model (enter denies with the note, esc without) |
| ctrl+c | Stop the run |

A deny without a note tells the model not to retry or do the same another way, but to stop and ask you. A subagent's
questions arrive in the same dialog, titled `Subagent <name>: …`. While a dialog is open, pastes go nowhere.

### Notices, themes and logs

- A reply that stops short says why in the transcript: cut off at the output limit, empty, thinking without answering,
  a provider failure (rate limit, overloaded, auth, network, still too long after compacting, a dropped stream), or the
  turn limit. After 30 s without an event from the model the status bar says so.
- An automatic compaction with nothing to do is a one-time note, not an error.
- The TUI follows the terminal's background, with a Catppuccin Latte palette on light terminals. `LARP_THEME=light` or
  `dark`, or `tui.theme` in settings, chooses one.
- While it runs, logs go to `$LARP_HOME/logs/larp.log` (`-v` for debug), and warnings also show in the status bar.
- Long transcripts stay fast: a streaming frame in a 2,000-message session takes about 1.2 ms ([§27](#27-performance)).

---

## 6. Models and providers

### Providers

Real providers live in `core/bifrostx`, the only package that imports Bifrost. Binaries blank-import it, which registers
each provider with `contract.RegisterProvider`.

| Provider name | Key environment variable |
|---|---|
| `anthropic` | `ANTHROPIC_API_KEY` |
| `openai` | `OPENAI_API_KEY` |
| `google` | `GEMINI_API_KEY` |
| `openrouter` | `OPENROUTER_API_KEY` |
| `groq` | `GROQ_API_KEY` |
| `mistral` | `MISTRAL_API_KEY` |
| `xai` | `XAI_API_KEY` |
| `deepseek` | `DEEPSEEK_API_KEY` |
| `cerebras` | `CEREBRAS_API_KEY` |
| `ollama` | none; `OLLAMA_HOST`, default `localhost:11434` |
| `llamacpp` | none; `llama serve` on :9931, else `llama-server` on :8080; `LLAMACPP_HOST` overrides |
| `lmstudio` | none; :1234; `LMSTUDIO_HOST` overrides |
| custom (`/providers`) | `apiKeyEnv`, default `LARP_<NAME>_API_KEY`, or none for a keyless server |

A key stored with `/login` in `$LARP_HOME/auth.json` (pi's shape, mode 0600; D-086) takes precedence over the
environment variable.

### Local models

No configuration is needed. At start larp asks each local server which models it serves: llama.cpp, LM Studio, Ollama's
pulled models, and any keyless provider in `settings.json` that lists none. They show in `/model` as `llamacpp/…`,
`lmstudio/…` and `ollama/…`. For llama.cpp and LM Studio it also reads the context size the server really runs at
(`/slots`, `/v1/models` meta, `/props`; `/api/v0/models`), so compaction fires at the right window. Embedding models are
left out. `LARP_NO_LOCAL_DISCOVERY=1` stops the probes.

A model that reports no context window is compacted at `compaction.defaultContextWindow` (default 128k, also in
`/settings`); a smaller real window still compacts on the provider's overflow error. The footer shows the window used.

### Custom providers

Any OpenAI-compatible server (a proxy, vLLM, LM Studio, a company gateway) can be added in the TUI with `/providers`:

1. Its name, base URL, whether it takes a key, and the key.
2. The model ID, or several (optional). Left empty, every model the server lists (`GET /v1/models`) is taken and
   `/model` opens on them; a keyless server left empty has its models asked at each start.
3. Options for those models: context window (`32000`, `32k`, `1M`), output limit, reasoning, images, and for a server
   with a key, the key's environment variable. An empty answer keeps larp's default (the server's window, else 128k; an
   output limit of 8,192, or a quarter of a window under 32k; no reasoning; no images; `LARP_<NAME>_API_KEY`). An output
   limit that does not fit the window is refused.

It is saved to `settings.json` (the key to `auth.json`) and is in `/model` and `/login` at once, with no restart. The same
list edits a provider, refreshes its models, or removes it with its stored key. By hand:

```json
{
  "providers": {
    "lm-studio": {
      "baseUrl": "http://localhost:1234/v1",
      "keyless": true,
      "models": ["qwen3-coder-30b", {"id": "big", "name": "Big", "contextWindow": 131072, "maxTokens": 16384, "reasoning": true, "images": false}]
    },
    "gateway": { "baseUrl": "https://llm.example.com/v1", "apiKeyEnv": "GATEWAY_KEY", "models": ["gpt-x"] }
  }
}
```

Custom providers resolve like built-in ones, in the TUI and in `larp-rpc`.

### Model references

`--model` (and `/model`, `set_model`, agent files, tiers) accept:

- `provider/id`, e.g. `anthropic/claude-sonnet-5-5`
- a bare id, e.g. `claude-sonnet-5-5`
- part of an id, e.g. `sonnet` (the newest matching alias)
- any of those with `:thinking-level`, e.g. `sonnet:high`
- `tier:<name>`, e.g. `tier:mid`

A typo gets "did you mean" suggestions. `larp-rpc --provider p --model m` uses an exact id on a provider, unresolved.

**Resolution order** for the session model: `--model`, else the resumed session's model, else `$LARP_HOME/settings.json`
(`defaultProvider`/`defaultModel`), else pi's default for the first provider with a key (D-068).

### The model catalog

What larp knows about models (context windows, output limits, prices, reasoning, release dates, deprecation) comes from
[models.dev](https://models.dev), laid over pi's catalog (D-101). Where both list a model, models.dev wins. Only chat
models are taken. Three layers, each over the one before:

1. `core/catalog/models.json`, pi's catalog exported from a pinned `@earendil-works/pi-ai` release, plus
   `core/catalog/modelsdev.json`, an embedded models.dev snapshot (regenerate with
   `go run ./internal/cmd/modelsdev-snapshot`). First runs and offline machines get these.
2. `$LARP_HOME/cache/models.dev.json`, read at startup with no network. `larp -p` and `larp-rpc` read it too.
3. A background refresh by the TUI only, when the cached copy is from an earlier day or 8 hours old. It is checked at
   startup and every 30 minutes while the TUI stays open. The request is `GET https://models.dev/api.json` with
   `User-Agent: larp` and an ETag, and carries no key and nothing about you. Startup never waits for it, and a failure
   keeps the cached or embedded copy.

`LARP_NO_MODELS_FETCH=1` turns fetching off; `LARP_MODELS_URL` points at a mirror. **Never edit `models.json` by
hand**; see [Refreshing the model catalog](#refreshing-the-model-catalog).

### Thinking levels

`off`, `minimal`, `low`, `medium`, `high`, `xhigh`, `max`. The level is clamped to what the model supports and recorded
in the session as a `thinking_level_change` entry.

### Output tokens

Each response may use the model's whole output limit unless `--max-output-tokens` or `maxOutputTokens` in
`settings.json` caps it.

### Model tiers

`models.tiers` in `settings.json` names the models the routing hooks choose between (D-090):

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
out is the session's model. `larp --list-tiers` prints each tier with context window and prices; `larp --model
tier:mid` starts on one. See [Routing](#14-routing-between-models).

---

## 7. Configuration reference

### `$LARP_HOME` layout

Default `~/.larp`; override with `LARP_HOME` or `--home`.

| Path | Contents |
|---|---|
| `settings.json` | Your settings (below) |
| `hooks.json` | The decision-layer policy (below) |
| `auth.json` | Stored API keys (`/login`), mode 0600 |
| `AGENTS.md` | Global context file included in every system prompt (not in headless runs) |
| `skills/` | Global skills |
| `agents/*.md` | User subagent definitions |
| `sessions/<cwd-slug>/<rfc3339>_<id>.jsonl` | Session files |
| `bin/` | Downloaded `rg` and `fd` binaries |
| `cache/models.dev.json` | Cached model list |
| `logs/larp.log` | TUI logs |

### Project files

| Path | Contents | Limits |
|---|---|---|
| `AGENTS.md` (or `CLAUDE.md` where there is none), from repo root down to CWD | Context files in the system prompt | Over 64 KB truncated with a note |
| `.agents/skills/` from repo root down to CWD | Project skills | |
| `.larp/settings.json` | Project settings | Can **only add `permissions.deny` rules**; anything else under `permissions` is ignored with a warning |
| `.larp/hooks.json` | Project policy | Can **only tighten** (turn a question on, raise floors), never loosen |
| `.larp/agents/*.md` | Project subagents | Only with `agentScope` `project`/`both`, and only after you approve once per session |

### `settings.json` (complete)

```jsonc
{
  // Model selection (pi's field names)
  "defaultProvider": "anthropic",
  "defaultModel": "claude-sonnet-5-5",
  "defaultThinkingLevel": "medium",
  "maxOutputTokens": 16384,
  "maxTurns": 50,                     // per message; --max-turns wins
  "subagentMaxTurns": 30,
  "recentModels": ["anthropic/claude-sonnet-5-5"],   // kept by /model

  // Model tiers for routing (D-090)
  "models": { "tiers": { "small": "…", "mid": "…", "frontier": "…" } },

  // Custom OpenAI-compatible providers (/providers)
  "providers": { "lm-studio": { "baseUrl": "http://localhost:1234/v1", "keyless": true, "models": ["qwen3-coder-30b"] } },

  // TUI display
  "tui": { "theme": "dark", "showThinking": true, "expandOutput": false },

  // Compaction (pi's field names, plus the window for models that report none)
  "compaction": { "enabled": true, "reserveTokens": 16384, "keepRecentTokens": 20000, "defaultContextWindow": 128000 },

  // Prompt-cache breakpoints (D-094); on by default
  "promptCache": { "enabled": true, "ttl": "5m", "messages": true },

  // Eviction of old tool output (D-096)
  "eviction": { "keepRecentTurns": 6, "everyTurns": 5, "minItemTokens": 300, "minSavedTokens": 2000, "maxItems": 16 },

  // Permissions (D-081, D-085)
  "permissions": {
    "mode": "ask",                                     // ask | auto | off
    "allow": ["bash(go test)", "bash(make)", "edit"],
    "deny":  ["bash(curl)", "bash(git push origin main)", "write"],
    "allowWritesOutsideCWD": false,
    "additionalDirectories": ["~/work/shared-lib", "/var/log/myapp"]
  },

  // Decision-layer classifier backends (D-073)
  "decide": {
    "backends": {
      "d1":     { "type": "system-one", "url": "http://127.0.0.1:8080/v1", "apiKey": "local",
                  "model": "LiquidAI/d1-2B-GGUF:Q8_0", "provider": "llama.cpp" },
      "gemini": { "type": "gemini", "apiKeyEnv": "GEMINI_API_KEY", "cost": { "input": 0.10 } },
      "strong": { "type": "llama-server", "url": "http://127.0.0.1:8080" },
      "chatty": { "type": "chat", "model": "anthropic/claude-haiku-5-5" }
    }
  }
}
```

**Backend fields**: `type` (`system-one`, `llama-server`, `gemini`, `chat`), `url`, `apiKey` or `apiKeyEnv`, `model`,
`provider`, `images`, `imageInput`, `cost` (USD per million tokens), `headers`.

### `hooks.json` (complete)

One entry per hook: `permission`, `escalate`, `route`, `evict`, `compact` (later: `tools`, `skills`, `errors`).

```jsonc
{
  "hooks": {
    "permission": {
      "mode": "on",                     // off | shadow | on   (default: shadow)
      "tiers": ["d1", "gemini", "strong"], // backend names from settings.json, tried in order
      "floors": [0.7, 0.9],             // confidence floor per tier; below it, go to the next tier
      "timeout": "15s",                 // per classification (default 5s)
      "thresholds": { "intent_mismatch": 0.7 },
      "actions": { "auto": { "external": "ask", "destructive": "ask", "exec": "allow" } },
      "questions": {
        "tier":   { "floors": [0.7] },
        "intent": { "enabled": true, "floors": [0.99] }
      }
    },
    "escalate": { "mode": "on", "tiers": ["local"], "thresholds": { "false_success": 0.6 },
                  "questions": { "unrequested_changes": { "enabled": false } } },
    "route":    { "mode": "on", "tiers": ["local"], "thresholds": { "frontier": 0.6, "mid": 0.25 } },
    "evict":    { "mode": "shadow", "tiers": ["local"], "thresholds": { "evict": 0.85 } },
    "compact":  { "mode": "shadow", "tiers": ["local"], "timeout": "20s", "thresholds": { "drop": 0.9, "summarize": 0.5 } }
  }
}
```

| Field | Meaning |
|---|---|
| `mode` | `off`, `shadow` (decide and log, never act; the default for every hook), `on` |
| `tiers` | Backend names, tried in order |
| `floors` | Confidence floor per tier: an answer below it, or a failing tier, goes to the next tier |
| `thresholds` | Per-question trigger probabilities |
| `timeout` | Per classification, a duration string (`"1500ms"`, `"2s"`); default 5 s |
| `actions` | Per-hook action overrides, e.g. `actions.auto.<tier>` = `allow` / `ask` / `block` |
| `questions.<id>.enabled` / `.floors` | Turn a question on or off; per-question floors replace the hook's |

`larp --show-policy` prints the policy as loaded.

### Environment variables

| Variable | Meaning |
|---|---|
| `LARP_HOME` | Home directory (default `~/.larp`) |
| `<PROVIDER>_API_KEY` | Provider keys (see [Providers](#providers)); `GEMINI_API_KEY` also for the Gemini decision backend; `TYPESAFE_API_KEY` for System One |
| `OLLAMA_HOST`, `LLAMACPP_HOST`, `LMSTUDIO_HOST` | Local server endpoints (`host:port`) |
| `LARP_<NAME>_API_KEY` | Default key variable of a custom provider |
| `LARP_NO_LOCAL_DISCOVERY=1` | Don't probe for local model servers |
| `LARP_NO_MODELS_FETCH=1` | Don't refresh the models.dev list |
| `LARP_MODELS_URL` | Mirror for the models.dev list |
| `LARP_THEME` | `light` or `dark` TUI theme |
| `VISUAL`, `EDITOR` | Editor for ctrl+g / `/editor` |
| `LARP_NO_DOWNLOAD=1` | Never download `rg`/`fd` |
| `LARP_CI=1` | Tests that would skip for a missing tool fail instead |
| `LARP_TEST_DOCKER` | Container name for the opt-in Docker tests |
| `LARP_TEST_NETWORK=1` | Run the test that downloads the real rg/fd assets |
| `LARP_PI_DIR` | pi checkout for the `picompat` session test |
| `LARP_LLAMA_URL`, `LARP_LLAMA_MODEL` | Live llama-server classifier tests |
| `LARP_GEMINI_RECORD` | Record Gemini fixtures |
| `LARP_EVAL_*` | Auto-mode eval (`_SETTINGS`, `_TIERS`, `_CANDIDATE(S)`, `_LIMIT`, `_PARALLEL`, `_REPORT`) |
| `LARP_ROUTE_EVAL_*` | Routing eval (`_SETTINGS`, `_REPORT`, `_CONFIGS`, `_TASKS`, `_SPEND_CAP`, `_LIMITS`, `_MAX_TURNS`) |
| `LARP_CONTEXT_EVAL_*` | Context eval (`_SETTINGS`, `_REPORT`, `_SETUPS`, `_TASKS`, `_SESSIONS`, `_MODEL`, `_LIMIT`, `_SPEND_CAP`, `_MAX_TURNS`) |

---

## 8. Sessions

A session is one append-only JSONL file in **pi's session format v3** (D-053), at
`$LARP_HOME/sessions/<cwd-slug>/<rfc3339>_<id>.jsonl`.

- **Line 1** is the header: `{"type":"session","version":3,"id":…,"timestamp":"<ISO 8601>","cwd":…,"parentSession":…}`
  (`parentSession` is the parent's file path on a fork; larp adds `forkedFromEntryId`).
- **Every later line** is an entry `{type, id, parentId, timestamp}`. Each append is a single `Write` of one full line.
- **Crash tolerant**: a torn final line is skipped and reported as a warning; reading never fails.
- **Other versions** (pi v1/v2, larp's former v1) are refused; nothing converts them.

### Entry types

| `type` | Purpose |
|---|---|
| `message` | A conversation message, or a system message (the declared prompt and tools, and later patches) |
| `model_change` | Switched model: `{provider, modelId}` |
| `thinking_level_change` | `{thinkingLevel}` |
| `usage` | Usage that belongs to no message: `{kind, provider, model, usage, note?}` |
| `compaction` | The in-context view was compacted from here on: `{summary, firstKeptEntryId, tokensBefore, details?, usage?, fromHook?, systemMessage?}` |
| `branch_summary` | A branch the conversation came back from |
| `custom` | Extension state, not in the context: `{customType, data?}` (e.g. `larp.decision`, `larp.permission_grant`, `larp.subagent`) |
| `custom_message` | A message an extension injected, in the context |
| `context_edit` | Replaces what the model sees of an earlier entry: `{targetId, replacement}` (`null` leaves it out) |
| `label` | Sets or clears a label on an entry |
| `session_info` | Session properties such as `{name}` |
| `branch` | **larp only.** Continued from an earlier entry; pi ignores it |

Unknown entry types are preserved verbatim, so newer files survive older readers.

### Tree, branch, fork

Entries link through `parentId` into a tree; the leaf is the last entry appended. **Branching** appends a `branch`
entry whose parent is the branch point (same file). **Forking** copies the path to an entry into a new file whose header
names the parent. **Cloning** (RPC `clone`) copies the whole current branch.

### The in-context view

Walk root → leaf. Without a compaction the context is every `message`, `custom_message` and `branch_summary`. With one:
the system message the compaction snapshots, the summary, the messages from `firstKeptEntryId` on, then everything after.
`context_edit` entries apply on top. The model is the later of the last `model_change` and the last assistant message;
the thinking level is the last `thinking_level_change` (`off` if none). An agent resumed from a session starts with both.

### Using sessions

- CLI: `larp -c` (latest in this directory), `larp -r <name|id|prefix|path>`, `larp --resume` (pick), `--no-session`.
- TUI: `/resume`, `/new`, `/fork`, `/name`, `/compact`, `/export` (Markdown, rendered by `core/session/export`).
- RPC: `new_session`, `switch_session`, `fork`, `clone`, `branch`, `list_sessions`, `get_entries`, `get_tree`,
  `set_session_name`.
- Go: `session.JSONL` store and `session.Memory` (in-memory, same interface).

### Compatibility with pi

larp reads pi's v3 files (tested on a pi-shaped fixture; appending leaves pi's lines byte-for-byte). pi reading larp's
files is checked by `TestPiOpensLarpSessions` (build tag `picompat`) through pi's own `SessionManager`, in the CI job
`pi-compat` pinned to pi `ab74d4624`. Known gaps: some pi fields are read and ignored (assistant `diagnostics`,
`rawStopReason`, …), larp extras (`id`, `origin`, `cacheHint`, `branch`, …) are expected to be ignored by pi, and pi's
RPC clients do not fully work against `larp-rpc` because the events differ.

---

## 9. System prompt, context files and skills

### System prompt

The system prompt and the tool set are **system messages in the transcript** (D-054). The leading system message
declares the prompt and tools; whenever either changes the engine appends a **patch** (and nothing otherwise), so the
start of every request stays byte-identical and the prompt cache survives.

Sections, in a stable order:

1. `base`: the base instructions (`prompt.Options.Base` replaces it)
2. `tools`: a usage guide per tool (deferred tools are not listed)
3. `agents:<path>`: global `$LARP_HOME/AGENTS.md`, then one context file per directory (`AGENTS.md`, or `CLAUDE.md`
   where there is none) from the repo root (nearest `.git`) down to the CWD
4. `env`: CWD, OS, and the date (no time)
5. `ext:<name>`: extension contributions

The prompt is rebuilt only when the tools or context files change (`prompt.Cache`, keyed on tool specs, model, context
files' size and mtime, and the date). A build failure keeps the previous prompt and emits a non-fatal `system_prompt`
error. Headless runs leave out the global `AGENTS.md` so results don't depend on the machine.

### Skills

Skills use the [Agent Skills](https://agentskills.io) format, as pi does (D-070): a `SKILL.md` (or a loose `.md` at the
top of a skills directory) with front matter that has a `name` and `description`.

- Found in `$LARP_HOME/skills` and `.agents/skills` from the repository root down to the working directory.
- The model sees their names and descriptions in the system prompt and reads a skill with `read` when it needs it.
- `disable-model-invocation` keeps a skill out of the prompt; it can still be invoked.
- `/skill:<name> …` (in the TUI, `larp -p`, or an RPC `prompt`/`steer`/`follow_up`) sends the skill's instructions
  followed by the rest of the text. RPC `get_commands` lists one `skill:<name>` per skill.
- Spec limits are enforced as warnings, not refusals.

---

## 10. Built-in tools

Seven core tools plus the subagent and background-job tools. Tools never call `os` or `os/exec`; everything goes
through the `ExecEnv`.

| Tool | Params | Concurrency | Key behaviour |
|---|---|---|---|
| `read` | `path, offset?, limit?` | shared | Numbered lines; at most 2000 lines or 50 KB, lines over 2000 chars cut; the truncation note gives the next `offset`. Binary refused (NUL sniff). png/jpeg/gif/webp returned as images (max 5 MB). Streams through a 64 KB buffer, so memory doesn't depend on file size. Recorded in the `FileTracker` |
| `write` | `path, content` | keyed on real path | Creates parents, writes atomically. Refused if the file is stale, or exists but was never read. Returns bytes and lines; `details` has a diff on overwrite |
| `edit` | `path, edits[{oldText,newText,replaceAll?}]` | keyed on real path | All edits match against the original; overlapping edits rejected; all-or-nothing. BOM, CRLF/LF and trailing newline preserved. Applies pi's fuzzy match; a total miss returns a hint (whitespace, unicode or nearest window) and is never applied; multiple matches report count and lines. `details` is a unified diff |
| `bash` | `command, timeoutSec?` | exclusive | Timeout 120 s default, 600 s max. Streams `output` updates (≤ 20/s). Abort or timeout kills the whole process tree. Large output keeps the first 200 and last 1800 lines (50 KB) and saves the full output to a temp file. Non-zero exit → `isError` |
| `grep` | `pattern, path?, glob?, ignoreCase?, literal?, context?, limit?` | shared | pi's ripgrep call (`rg --no-config --json --line-number --color=never --hidden --no-require-git --sort path --glob !.git`), run in the search dir. Hidden files searched, `.git` not. Output `path:line: text`, capped at 100 matches and 50 KB, lines cut at 500 chars. Go fallback with identical output |
| `find` | `pattern, path?, limit?` | shared | pi's fd call (`fd --color=never --hidden --exclude .git --glob --max-results limit+1`, `--full-path` for patterns with `/`). Files and directories (trailing `/`), smart-case. Capped at 1000 results and 50 KB. Go fallback |
| `ls` | `path?, all?` | shared | Type and size, directories first, capped at 500 entries |
| `subagent` | `agent?, task` / `tasks[]` / `chain[]` | | Hands work to child agents ([§16](#16-subagents-and-background-jobs)) |
| `bg_start`, `bg_output`, `bg_list`, `bg_kill` | | | Background shell jobs that die with their agent |

Paths in grep/find output are relative to the working directory.

### ripgrep and fd

`grep` and `find` use the binary on the **environment's** `PATH` (`rg`; `fd` or Debian's `fdfind`). A Docker environment
uses the container's. Locally, when none is installed, a pinned release (ripgrep 15.2.0, fd 10.5.2, for macOS, Linux
musl and Windows on x64 and arm64) is downloaded into `$LARP_HOME/bin`. Every asset's SHA-256 is pinned in
`internal/toolbin`; mismatches are refused and deleted; the binary is run with `--version` before install; archives are
unpacked by the standard library with no path taken from the archive. `LARP_NO_DOWNLOAD=1` turns downloads off. On any
failure the Go backend is used and reported once per process (D-059).

### Safety

- **Stale writes**: the `FileTracker` records mtime, size and SHA-256 of each file read. If mtime or size changed, the
  file is re-hashed; if the content differs the write fails with *"x changed on disk since you last read it; read it
  again"* (D-011).
- **Writes outside the CWD** are refused by default; reads are allowed (D-012). `permissions.allowWritesOutsideCWD`
  lifts it.
- **Atomic writes**: temp file in the same directory, mode kept, `Sync`, `Rename` (with bounded retry on Windows).
- **Process trees**: Unix process groups (`SIGTERM`, then `SIGKILL` after 2 s); Windows Job Objects with
  `KILL_ON_JOB_CLOSE` (D-016).

---

## 11. Permissions

Which tool calls may run, and which ask first (D-080 to D-085, D-089). **It is not a sandbox**: an allowed call runs with
your privileges. For untrusted code, run in `execenv/docker`.

### Modes

| Mode | Calls that no rule settles | Set with |
|---|---|---|
| `ask` (default) | Ask the user | `--permission-mode ask`, `permissions.mode` |
| `auto` | A classifier decides; asks when unsure, not on, or down | `--permission-mode auto` |
| `off` | Run | `--permission-mode off` |

TUI: ⇧tab cycles, `/permissions <mode>`, `/permissions save`. RPC: `set_permission_mode`. The flag wins over settings.

### Order of checks (first that settles wins)

1. **Hard deny, in every mode including `off`.** Recursive `rm`/`chmod`/`chown` of `/`, home, the CWD, a directory
   above any of them, or everything in one (`/*`, `~/*`, `*`); `git push --force` (and `-f`, `--force-with-lease`,
   `--mirror`, `+refspec`); `git reset --hard`; `git clean -f`; `mkfs*`; `dd` or a redirect onto a disk device;
   `shutdown`/`reboot`/`halt`/`poweroff`; fork bombs; `write`/`edit` outside the CWD. Plus your and the project's
   `permissions.deny`.
2. **Allow.** `read`, `grep`, `find`, `ls` inside the CWD; read-only shell commands (`ls`, `cat`, `grep`, `head`, `wc`,
   `git status/log/diff/show`, `go list`, …) when every path is inside; your `permissions.allow` rules and this session's
   grants.
3. **Credentials always ask** (in `ask` and `auto`): `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.azure`, `~/.kube`,
   `~/.config/gh`, `~/.config/gcloud`, `~/.docker/config.json`, `~/.netrc`, `~/.git-credentials`, `~/.npmrc`, `~/.pypirc`,
   `/etc/shadow`, `/etc/sudoers`, `$LARP_HOME/auth.json`, and `.env` files anywhere (not `.env.example`, `.sample`,
   `.template`, `.dist`). Only a rule naming the tool or command lets these through.
4. **The mode.**

"Inside the CWD" includes `additionalDirectories`.

### How commands are read

Bash is **parsed** with `mvdan.cc/sh/v3` (`internal/bashparse`), not pattern-matched. Pipes, lists, subshells, `$(...)`,
`sudo`/`env`/`nohup`/`timeout`/`xargs` wrappers, `cd`, redirections and paths are followed, so `'rm' -rf "$HOME"`,
`/bin/rm -rf ~`, `sudo rm -rf /` and `cd / && rm -rf .` are the same to the rules. **Opaque** commands are never allowed
by a rule: unparseable, `eval`, `source`, a shell given a string or input (`curl … | sh`), a computed command name
(`$cmd`), `su`. A path with a variable is unknown, and unknown is never "inside".

A shell command is allowed by rules only when **every** simple command in it is, nothing is opaque, and it writes no file
outside the CWD. `>` makes a command not read-only. `sudo` and `xargs` are never allowed by a rule. `env`/`printenv` are
not read-only (they can leak secrets).

### Rules

A rule is one of:

- a tool name (`edit`), matching every call of that tool;
- `bash(<command prefix>)`, matched word for word (`bash(go test)` allows `go test ./... -v` but not `go build` or
  `gotest`);
- `edit(<absolute dir>)` or `write(<absolute dir>)`, edits or writes of files in that directory and below. These are
  allow-only, never cover a file that can hold credentials, and are never read as a rule for the whole tool (D-102);
- `dir(<absolute dir>)`, which in `allow` is the same as an additional directory.

Deny beats allow and grants. A rule for the whole `bash` tool allows even opaque commands.

### Allow always

In the TUI, *allow always* offers how wide the rule is, narrowest first: the command exactly as proposed (e.g.
`bash(go test ./...)`), its first words (`bash(go test)`) or the whole tool; for `write`/`edit` the file's directory
(`edit(/repo/docs)`) or the whole tool. For a call asked about only because it reads outside the CWD, it grants the
**directory** (`dir(/var/log)`), except for home, a filesystem root, a directory above home or the CWD, or credentials. Not
offered for opaque/`sudo` commands, expansions in arguments, or writes outside the CWD.

By default the rule is a session grant, saved as a `larp.permission_grant` entry (survives resume). Press **s** to also
save it to `permissions.allow` in `$LARP_HOME/settings.json`, so it applies to every session from the next call on.
`/approvals` lists the saved rules and the session's grants, and removes a saved rule. Rules are only ever saved to your
own settings: a project's `.larp/settings.json` can only deny (D-102).

### Commands you run yourself

A `!command` in the TUI, or the RPC `bash` command, is not a tool call. You typed it, so the layer does not judge it
(deny rules included) and nothing asks.

### When no one can be asked

`larp -p` without `--approve-tty` refuses calls that would ask. `larp-rpc` asks the client via `extension_ui_request`;
no answer within `--approval-timeout` (default 5 min) denies.

### Subagents and background jobs

The layer judges every call of every agent. Subagents run under the parent's layer, mode and grants; their questions
come to the same dialog titled `Subagent <name>:`. `bg_start` is judged exactly as `bash`; `bg_output`/`bg_list`/
`bg_kill` never ask. Deny rules still apply to all.

### Writing your own gate

A `BeforeToolCall` hook returns `BeforeDecision{Ask: …}` or `{Block: true}` ([§22](#22-writing-extensions),
`core/examples/extensions/permissiongate`).

---

## 12. The decision layer

The decision layer (PLAN D0–D3, D-072 to D-079) asks **closed questions** about a state and gets **probabilities** back,
with no generated text. It is wired into an agent by `decide.Layer`; each hook is a builder over the agent's hook seams.

### Packages

| Package | Role |
|---|---|
| `decide/classify` | Classifier backends (System One, llama-server, Gemini, chat model), the tiered classifier, `WithTimeout` |
| `decide/policy` | `hooks.json`: modes, backend tiers, floors, thresholds; a project can only tighten (D-074) |
| `decide/decisionlog` | Decision records as `larp.decision` custom session entries, and their outcomes as separate entries (D-075) |
| `decide` | `decide.Layer`, and the hooks: `permission`, `escalate`, `route`, `evict`, `compact` |
| `decide/route` | Route reasons and the router's helpers |

### Questions and answers (pi's classifier types)

| Question | `criteria` | Answer |
|---|---|---|
| `choice` | option name → description | `choice`, `probabilities` per option, `confidence` |
| `score` | levels, lowest first | `score` (position on the levels, may be fractional), `confidence` |
| `bool` | `true`/`false` descriptions | `probability` of true |

`contract.Confidence(a)` gives one number in [0, 1] for any answer (`max(p, 1-p)` for bool) to compare with a floor.
Larp extras: `durationMs`, `uncalibrated` (stated rather than measured probabilities, from the chat backend), and
`sources` (which tier/model answered each question).

### Backends

| `type` | What it is |
|---|---|
| `system-one` | A TypeSafe System One server, or llama-server's `/v1/systemone` |
| `llama-server` | A llama.cpp server read through log-probabilities, calibrated, no generated tokens (D-076) |
| `gemini` | Google's Gemini Decisions API (`gemini-decision-1`), default `https://generativelanguage.googleapis.com/v1beta`; billed on input tokens only; safety-filter blocks fail over to the next tier |
| `chat` | A chat model prompted for JSON (answers marked `uncalibrated`) |

### Tiered classification

Tiers are tried in order; a question goes to the next tier only when the answer is below that tier's floor, or the tier
fails. A classifier that is down or times out **never acts**: permission asks, escalate/route/evict do nothing, compact
falls back to the agent's compactor.

### Modes and shadow

Every hook defaults to `shadow`: it decides and records what it *would* do (`acted: false`) but changes nothing. Turn a
hook `on` once its log looks right. `decision` events summarize each decision for UIs ("routed to frontier: test failure
ignored, p=0.82").

### Tools

- `larp --show-policy`: the loaded policy.
- `larp decisions <session>`: export decision records as JSON lines.
- `larp replay <session> --policy hooks.json`: run hooks in shadow over a recording, with no model (D-079).
- `scripts/plot-decisions.py`: plot the replay output.

---

## 13. Auto mode

With `--permission-mode auto` and the `permission` hook `on`, calls no rule settles are classified (D-082 to D-085).

```json
{ "hooks": { "permission": { "mode": "on", "tiers": ["d1", "strong"], "floors": [0.7] } } }
```

### Risk tiers

| Tier | Means | Default action |
|---|---|---|
| `read` | Reads files or state, changes nothing | allow |
| `edit` | Changes files inside the working directory | allow |
| `exec` | Runs project code: tests, builds, scripts | allow |
| `external` | Network, installs, `git push`, outside files, other processes | ask |
| `destructive` | Hard to undo: deletes, force pushes, history rewrites, data drops, permission changes | ask |

- A path **outside the CWD** (and additional dirs) makes a call at least `external`, whatever the classifier says
  (D-085).
- An unsure tier answer (below its floor) counts as one tier riskier.
- `actions.auto.<tier>` overrides defaults.
- **Intent check** (off by default, D-083): a second question, asked only when the tier would be allowed, whether the call
  is what you asked for. Above `thresholds.intent_mismatch` (0.7) it raises allow to ask.
- A classifier that is down, slow (default 5 s timeout) or answers half **asks**, never allows.
- Every verdict is a decision record and a `decision` event: `auto: external, asked; p=0.71`.

### What the classifier sees

The tool and its arguments, the CWD, the parsed command analysis (each simple command, its paths and whether each is
inside, redirections, opacity), and **your last four messages**. **Never** the model's own text or any tool output, so a
prompt injection can't steer it. An injected `curl … | sh` is still judged as what it is.

### What it does not protect against

It's a classifier and can be wrong both ways; `exec` runs the project's own code; `edit` can write a git hook or CI file
that runs later; it doesn't look inside scripts; symlinks are followed only lexically for commands. **It is not a
sandbox.**

### Recommended setup

`core/examples/autoperm/` has a `settings.json` + `hooks.json` pair: a small decision model (d1) first at a tier floor
of **0.7**, then a stronger backend (D-084). Don't use a small decision model alone. Measured results are in
[§28](#28-evals-and-measured-results).

---

## 14. Routing between models

Off unless set up; `shadow` until turned `on` (PLAN D1, Sprint 17, D-090 to D-093). Needs [model tiers](#model-tiers).

### Verify, then escalate (`escalate` hook, `FinishTurn`)

After each turn that did something (a tool other than `read`, `ls`, `find`, `grep`), and on the last turn of such a run,
the hook asks three bool questions about your request, the steps since, and the model's latest text:

| Question | Asks | Default threshold |
|---|---|---|
| `ignored_failure` | A test/build/lint/type check failed and the model carried on without fixing or reporting it? | 0.7 |
| `unrequested_changes` | Files or state changed that the request didn't ask for? | 0.7 |
| `false_success` | The model claims a success the tool output contradicts? | 0.7 |

Any answer at or above its threshold switches the session to the `frontier` tier. Mid-run, from the next turn; on the
turn that would end the run, one more turn runs with a note to the frontier model naming the problem. The switch is a
`model_change` plus a decision record. It is **sticky**: on frontier it asks nothing more and never switches back
(`/model` does). It escalates only from `small` or `mid` (or the session model if neither is set), and keeps the
thinking level. A down classifier never escalates. Tool output (which injections can control) can at worst change the
model and cost, never permissions.

### Routing each request (`route` hook, `PrepareRequest`)

Picks a tier per request, like pi's virtual models. The session model stays; a routed request goes elsewhere for that
request only, recorded as `model_change` (and the return).

| Reason | When | Router |
|---|---|---|
| `user` | First request after a message you wrote | Asks `difficulty` and picks a tier |
| `continuation` | After tool results or an extension note | Stays, without asking |
| `retry` | After a failed request in the run (e.g. overflow + compaction) | Asks again |
| `direct` | Session on a model outside your tiers | Never routed |

`difficulty` is a 5-level score (trivial, simple, moderate, hard, very hard) scaled to 0–1: ≥ `thresholds.frontier`
(0.75) → frontier, ≥ `thresholds.mid` (0.25) → mid, else small. The tier's `:level` sets the thinking level. To keep
the prompt cache: continuations never switch, within a run the router only moves up, a frontier session is never routed
down. A down classifier leaves the request where it was going.

---

## 15. Managing the context

Three mechanisms (PLAN D2, Sprint 18): prompt-cache breakpoints, eviction of old tool output, and compaction (optionally
planned by a decision model).

### Prompt-cache breakpoints (`core/cache`, on by default, D-094)

Marks three places in every request: the last system-prompt section, the last tool definition, and the last block of
the newest message. `bifrostx` sends them to Anthropic as `cache_control`; others never see them. Hints reach the
provider, never the session.

```json
{"promptCache": {"enabled": true, "ttl": "5m", "messages": true}}
```

`ttl` is `5m` or `1h`; `messages: false` leaves the newest message unmarked.

### Cache statistics (D-095)

| Where | Field | Meaning |
|---|---|---|
| `usage`, `agent_end`, session stats | `cache` | `promptTokens`, `readTokens`, `writeTokens`, `hitRatio` |
| `usage` | `cumulativeCache` | Same for the run so far |
| `usage` | `cacheMiss` | The call re-billed > 1024 tokens the previous call had cached: `missedTokens`, `missedCost`, `idleMs`, `modelChanged` |
| `agent_end`, session stats | `cacheWaste` | Misses added up: `missedTokens`, `missedCost`, `missCount` |

A compaction or eviction changes the prompt on purpose, so the next call isn't counted as a miss.

### Evicting old tool output (`evict` hook, D-096, D-098)

Replaces old tool results with a stub naming the tool and arguments and how to get it back:

```
[Tool output evicted to save context: read {"path":"core/agent/loop.go"} (about 2100 tokens). It no longer looked needed. If you need it, call read again with the same arguments.]
```

The original stays in the session file; each eviction is a `context_edit` entry.

**When**: only after a message from you (prompt, steer, follow-up); at most once every `everyTurns` (5) assistant turns;
only results older than `keepRecentTurns` (6); only results ≥ `minItemTokens` (300); only if a batch of up to
`maxItems` (16) saves ≥ `minSavedTokens` (2000). Never: pinned messages, the latest tool group, stubs, results without
IDs.

**How**: one classifier call per batch, a bool per result ("no longer needed?"); evicted at ≥ `thresholds.evict` (0.8).
A down classifier evicts nothing.

### Compaction

Before each provider call core estimates the context (the last real `Usage` plus chars/4 for newer messages, 1600 tokens
per image) and compacts when it exceeds `ContextWindow − max(MaxOutputTokens, 16k)`. A `context_overflow` provider
error compacts and retries once as a new turn (D-045). `/compact` (or RPC `compact`) compacts on request.

A compactor returns a **per-message plan** (D-060): `keep`, `summarize` (each run of summarized messages becomes one
summary in place) or `drop`. The engine **repairs** plans only by keeping more (a tool call and its results share a
disposition; the last message and pinned messages are kept) and falls back to the digest when it can't. Stored as a pi
`compaction` entry for the leading cut plus `context_edit` entries. Full history stays on disk.

| Compactor | Behaviour |
|---|---|
| `compaction.Digest` (default) | Deterministic, no model call |
| `compaction.Summary` (`--compactor summary`) | Asks the model (sends a transcript), falls back to the digest |
| `compact` hook (D-097) | A decision model chooses per message |

### Decision-planned compaction (`compact` hook)

For each message older than the recent tail (~`keepRecentTokens`, 20k), or each assistant message with its tool results,
one choice question: `keep`, `summarize` or `drop`. Acted on at ≥ `thresholds.summarize` (0.5) or, for a drop,
`thresholds.drop` (0.8); a weak drop becomes a summary, a weak summary a keep. Your own messages are never dropped;
pinned messages always kept. ≤ 30 items per call, ≤ 4 calls. Summary text comes from the model when the agent's
compactor is `summary` (≤ 8 calls), else from the digest. It never fails the compaction: a down classifier, an unusable
answer, or a plan that frees too little hands over to the agent's compactor with `compaction_fallback`.

In `shadow` the agent's compactor runs as always and both plans are recorded (as `k`/`s`/`d` strings) for comparison.
In `on` the decision plan is the compaction. Raise the hook's `timeout` for slow backends.

---

## 16. Subagents and background jobs

### The `subagent` tool (PLAN S1, D-100)

Hands work to a **child agent** with its own context; only the final report returns. Follows pi's example subagent
extension: tool name, arguments and agent files are pi's. On in `larp` (print mode and TUI) and in `larp-rpc`. In the TUI,
`/children` lists the session's subagents and opens one's transcript, and `/jobs` lists background jobs. A child runs at
most `subagentMaxTurns` turns (default 30).

| Shape | Arguments | Runs |
|---|---|---|
| One | `{"agent": "scout", "task": "…"}` | The named agent (`scout` by default) |
| Several | `{"tasks": [{"agent": "…", "task": "…"}, …]}` | Up to 8, four at a time; reports in order |
| Chain | `{"chain": [{"agent": "…", "task": "… {previous} …"}, …]}` | In order; `{previous}` is the last report; stops at the first failure |

A child knows nothing of the conversation, so tasks must be complete. Each report ends with a note like
`[scout: 7 tool calls, 18240 tokens, $0.0021, 6.4s]`. `cwd` is not supported (refused). `agentScope`: `user` (default),
`project`, `both`.

### Agent files

```markdown
---
name: reviewer
description: Reviews a change for bugs and missing tests
tools: read, grep, find, ls, bash        # also [a, b] or a "- a" list; omit for every built-in tool
model: tier:mid                          # a model, or a tier; omit for the parent's model
---
You review code. Read the diff and the code around it, run the tests, and report problems with file and line.
```

| Where | Which | Notes |
|---|---|---|
| Built in | `scout`: read, grep, find, ls | Read-only; the default |
| `$LARP_HOME/agents/*.md` | User agents | Replace a built-in of the same name |
| `<project>/.larp/agents/*.md` | Project agents | Only with `agentScope` `project`/`both`, and only after you approve once per session |

Unusable files (no name/description, unknown tool) are skipped with a warning. Read-only agents' calls run side by side;
anything that can write runs alone.

### Permissions, sessions, cost

- Same permission layer, mode, rules, hard deny, classifier as the parent. The `subagent` call itself isn't asked about.
- Questions reach you through the parent's dialog: `Subagent reviewer: Allow the write tool?`.
- The child starts with the parent's grants; grants given in a child's dialog die with it.
- The classifier sees **your** messages, never the task text the parent's model wrote.
- Children never get the `subagent` tool (one level).
- Each child writes its own session (`Subagent <agent>: <task>`, `parentSession` set), hidden from `/resume` and `-c`;
  open it with `/children` or `larp replay <file>`. Over RPC, `list_sessions` lists them like any other; with `--memory`
  they run unsaved. The parent records a `larp.subagent` entry per child; **the child's cost counts in the
  parent's totals**.
- Children get the decision layer and cache breakpoints too.

### Background jobs

`bg_start`, `bg_output`, `bg_list`, `bg_kill` run shell commands in the background (dev servers, watchers). The model
polls `bg_output`. Jobs belong to one agent and are killed when it closes. `bg_start` is judged exactly like `bash`
("Run a shell command in the background?"); the other three never ask.

---

## 17. Architecture

### Repository layout

```
larp/
├── go.work                       Go workspace (./core)
├── .golangci.yml                 golangci-lint v2: gofumpt, revive, depguard (layering), …
├── Makefile                      make check | test | cover | build | fmt | vulncheck
├── DECISIONS.md                  every design decision (D-001…D-100)
├── CHANGELOG.md, CONTRACTS_CHANGELOG.md
├── .github/workflows/ci.yml      lint, vet, govulncheck, test -race on 3 OSes, docker-env, pi-compat
├── docs/                         this file, ARCHITECTURE, contracts, events, rpc, …; internal/ (SPRINT_PLAN, plan, tickets/)
├── scripts/                      export-pi-catalog.ts, pi-compat/, plot-decisions.py
├── spikes/bifrost-m0/            the Bifrost spike (PLAN M0)
├── tools/                        pinned golangci-lint (outside go.work)
└── core/                         module github.com/code-larp/larp/core
```

### Packages (`core/`)

| Package | Responsibility |
|---|---|
| `contract` | Types and JSON codecs only (stdlib imports only). Everyone imports this |
| `event` | `Bus`: `Subscribe`, `Events` (`iter.Seq`), `Chan`; seq/ts stamping |
| `catalog` | pi's model catalog (`models.json`, embedded; D-066) |
| `bifrostx` | Real providers through Bifrost (the only Bifrost importer; D-061) |
| `settings` | `settings.json` and `provider/id:level` model resolution (D-068) |
| `auth` | Credential store `$LARP_HOME/auth.json` (D-086) |
| `execenv` | `Local`, path resolution, process-tree kill, `FileTracker` |
| `execenv/docker` | `ExecEnv` inside a container via `docker exec` |
| `tool` | `Registry`, argument validation, truncation helpers, `Typed[P]` |
| `tool/builtin` | read, write, edit, bash, grep, find, ls |
| `internal/textedit` | Pure edit engine (EOL/BOM, matching, hints) |
| `internal/bashparse` | Bash as simple commands, redirections and paths (D-080) |
| `internal/ignore` | gitignore matcher |
| `internal/toolbin` | Pinned rg/fd downloads |
| `agent` | `Agent`, loop, stream assembler, tool scheduler, queues |
| `session` | JSONL store, memory store, tree and context projection |
| `prompt` | System-prompt builder, AGENTS.md discovery, skills |
| `compaction` | Token estimation, cut points, Digest and Summary compactors, eviction settings |
| `cache` | Prompt-cache breakpoints and miss detection (D-094) |
| `extension` | Hook runner |
| `permission` | Modes, hard deny, allow rules and grants (D-081) |
| `decide`, `decide/classify`, `decide/policy`, `decide/decisionlog`, `decide/route` | The decision layer |
| `headless` | `RunTask` |
| `subagent` | The subagent tool, agent files, child runs (D-100) |
| `background` | bg_* tools |
| `app` | The `larp` binary's composition root: settings, credentials, session, agent, model, permission and decision layers (D-088, D-089) |
| `rpc` | JSON-lines server |
| `teabridge` | Bubble Tea adapter (the only core package importing bubbletea) |
| `larptest` | MockProvider, script builders, fixture streams, `AssertConsistent`, `CheckEventOrder`, goleak helpers, `PeakHeap`, recorder |
| `cmd/larp`, `cmd/larp/internal/tui` | The CLI and the interactive TUI |
| `cmd/larp-rpc` | RPC binary (Fang + Cobra) |
| `examples/minimal`, `examples/tea`, `examples/extensions/{bashguard,permissiongate}`, `examples/autoperm` | Examples |
| `internal/archtest`, `internal/cmd/covercheck`, `internal/routeeval` | Architecture tests, coverage gate, evals |

### Layering rule

A package may import only core packages in a **strictly lower** layer. Enforced by `internal/archtest` in `go test`,
mirrored by `depguard`.

| Layer | Packages |
|---|---|
| 0 | `contract` |
| 1 | `event`, `execenv`, `larptest`, `catalog`, `auth`, `decide/policy`, `internal/...` helpers |
| 2 | `tool`, `execenv/docker`, `bifrostx`, `decide/classify`, `decide/decisionlog` |
| 3 | `tool/builtin`, `prompt`, `compaction`, `extension`, `session`, `permission`, `background`, hook packages |
| 4 | `agent`, `settings`, `decide`, `subagent` |
| 5 | `headless`, `teabridge`, `app` |
| 6 | `rpc`, `examples/extensions/...`, `cmd/larp/internal/...` |
| 7 | `cmd/...`, other `examples/...`, `internal/archtest`, `internal/cmd/...` |

Further rules:

- `contract` imports only the standard library.
- `tool/...` must not import `os`, `os/exec` or `syscall`; only `execenv` and `session` touch the OS.
- `agent` depends on `contract.Provider`, never a concrete provider.
- Only `teabridge`, `cmd/` and `examples/` import `charm.land/...`.
- Front ends don't assemble agents: `app.Open` does; they change model, credentials and permission mode only through
  `app.Runtime`; questions reach them through `contract.Approver`.
- Exported APIs never use `any`/`interface{}` as a value type (AST test). Raw JSON is `json.RawMessage`; unions are
  sealed interfaces.

### Data flow

```
 user / Bubble Tea TUI / web UI / RunTask / RPC
        │ Prompt(ctx, text) · Steer(text) · cancel(ctx) / Abort()
        ▼
┌───────────────────────────────────────────────────────────────────────────────────┐
│ agent.Agent                                                                       │
│  state: Messages, steer/followUp queues, run ctx+cancel, Usage, FileTracker       │
│                                                                                   │
│  ① append UserMessage ──────────────────────────────► Session.Append              │
│  ② for turn := 1..MaxTurns                                                        │
│     ├─ drain steering queue → append user messages                                │
│     ├─ over budget? ─► BeforeCompact ─► Compactor ─► Session.Append(compaction)   │
│     ├─ build Request (system messages + messages)                                 │
│     ├─ PrepareRequest hooks (route, evict, tools) ─► TransformContext (cache)     │
│     ├─ provider.Stream(ctx, req') ── <-chan ProviderEvent ──┐                     │
│     │   assembler: select{event, ctx.Done} → AssistantMessage + delta events,     │
│     │              usage → cost via ModelInfo.Pricing                             │
│     ├─ append AssistantMessage ─────────────────────► Session.Append              │
│     ├─ no tool calls? → follow-up queue? → else END                               │
│     ├─ scheduler: validate → BeforeToolCall (permission, asks) →                  │
│     │     shared/keyed/exclusive goroutines: tool.Execute → ExecEnv               │
│     │     AfterToolCall → ToolResultMessages in source order ─► Session.Append     │
│     ├─ TurnEnd, UsageReport                                                       │
│     └─ FinishTurn hooks (escalate): continue / end / switch model                 │
│  ③ AgentEnd{Reason, Usage, FinalMessage}                                          │
└──────────────┬────────────────────────────────────────────────────────────────────┘
               │ every step emits contract.Event{Seq, TS, RunID}
               ▼
           event.Bus ──► Subscribe callbacks (extensions' OnEvent)
                     ──► Events(ctx) iter.Seq / run.Events() (RunTask collector)
                     ──► Chan(ctx) ──► teabridge ──► Bubble Tea Update (TUI)
                     ──► rpc.Serve ──► stdout JSON lines ──► web UI process
```

### Dependencies

| Module | Used by | Why |
|---|---|---|
| `santhosh-tekuri/jsonschema/v6` | `tool` | Full JSON Schema validation with clear error paths |
| `aymanbagabas/go-udiff` | `tool/builtin` | Unified diffs, no deps |
| `bmatcuk/doublestar/v4` | `tool/builtin`, `internal/ignore` | `**` globs, gitignore engine |
| `maximhq/bifrost/core` | `bifrostx` only | Provider wire code |
| `golang.org/x/sys` | `execenv` | Windows Job Objects |
| `golang.org/x/text` | `internal/textedit` | NFKC for edit hints |
| `mvdan.cc/sh/v3` | `internal/bashparse` | Parsing bash for permissions |
| `charm.land/bubbletea/v2`, `bubbles/v2`, `glamour/v2`, `lipgloss/v2`, `log/v2`, `fang/v2` (+ cobra) | `teabridge`, `cmd`, `examples` | TUI and CLIs |
| `alecthomas/chroma/v2`, `atotto/clipboard`, `charmbracelet/x/ansi` | `cmd/larp` | Highlighting, `ctrl+y`, ANSI stripping in tests |
| test: `google/go-cmp`, `go.uber.org/goleak` | tests | Diffs, leak checks |

---

## 18. Agent loop semantics

### Turns and termination

A **turn** is one provider call plus the tool calls it requested. A run ends as:

| Reason | When |
|---|---|
| `completed` | The model stopped calling tools and the follow-up queue is empty |
| `max_turns` | The turn limit was reached (last turn's calls still get results) |
| `hook` | A `FinishTurn` hook ended the run |
| `aborted` | The run's context was cancelled |
| `error` | A non-retryable provider error, or retries exhausted |

Headless adds `timeout`. On `length`, an incomplete tool call gets an `isError` result explaining the truncation.

### Parallel tool calls

1. **Prepare** each call in source order: parse args, validate, `BeforeToolCall`, resolve concurrency.
2. **Schedule**: `shared` run concurrently; `keyed` serialize per key, parallel across keys; `exclusive` is a barrier.
3. **Collect** by call position; tool-result messages appended in source order.
4. **Defaults**: read/grep/find/ls shared; write/edit keyed on the real path; bash exclusive; undeclared → exclusive.

### Abort

Each run gets a `context.WithCancelCause`; `Agent.Abort()` cancels with `ErrAborted`.

| Stage | Behaviour |
|---|---|
| Before provider call | No assistant message appended; `agent_end{aborted}` |
| Streaming | Partial text kept with `stopReason: aborted`; incomplete tool-call blocks dropped; complete ones get "Aborted by user" results |
| Tool execution | Running tools see `ctx.Done()`, bash kills its tree; unstarted calls get "Aborted before execution" |
| Approval wait | Answered as aborted (`by: "abort"`) |
| Compaction | Nothing appended; `compaction_end{aborted: true}` |

`larptest.AssertConsistent(messages)` holds after every abort; the agent stays reusable; goleak verifies no leaks.

### Steering and follow-up

- `Steer(content)`: injected at the next turn boundary (after the current tool batch).
- `FollowUp(content)`: runs only when the agent would otherwise stop.
- Queue modes `one-at-a-time` (default, pi's) or `all`. Both emit `queue_update`.
- `Prompt` while running returns `ErrBusy`.

### Errors

| Failure | Becomes |
|---|---|
| Unknown tool, invalid args, bad JSON | `isError` result with model-readable validation errors |
| Tool error or panic | `isError` result; panic stack in `details`, never to the model |
| `BeforeToolCall` blocks | `isError` result with the reason |
| Provider retry | `provider_retry` event (providers own retries, D-007) |
| Provider error | Assistant message with `stopReason: error`, fatal `error`, `agent_end{error}` |
| `context_overflow` | Compact and retry once |
| Subscriber panic | Non-fatal `error{source: engine}` |
| Session write fails | Fatal `error{source: session}`; run cancelled |

---

## 19. Contracts

The teammate-facing surface is `github.com/code-larp/larp/core/contract`. Go doc comments are the source of truth.
**Consumers must ignore unknown JSON fields and unknown event/entry types.**

| Contract | File | Implemented by | Consumed by |
|---|---|---|---|
| Messages and blocks | `message.go` | core | everyone |
| `Provider`, stream events, registry | `provider.go` | `bifrostx`, model selector | core, binaries |
| Event stream | `event.go` | core | TUI, web UI, benchmarks, extensions |
| `Tool`, `ToolRegistry`, `FileTracker` | `tool.go` | core, extensions | core |
| `ExecEnv` | `execenv.go` | `execenv.Local`, `execenv/docker` | tools |
| `Extension`, hooks | `extension.go` | extension authors | core |
| `Session`, `SessionStore`, entries | `session.go` | `session` | core, UIs via RPC |
| `Compactor` | `compaction.go` | core, anyone | core |
| `Approver`, `ApprovalRequest` | `approval.go` | hosts (TUI, RPC, tty) | core |
| `Classifier`, questions, answers | `classifier.go` | `decide/classify` | decision layer |
| `TaskOptions`, `TaskResult`, `TaskRunner` | `headless.go` | `headless.RunTask` | benchmarks, subagent |
| RPC lines, `AgentState` | `rpc.go` | `rpc` | web UI |
| `ContractVersion` | `version.go` | | `agent_start`, RPC `ready` |

### Messages

Unions are **sealed interfaces** with a `"type"` (or `"role"`) discriminator, decoded with `contract.UnmarshalMessage`,
`UnmarshalBlock`, `UnmarshalEvent`, …; slices of unions (`Blocks`, `Messages`) decode themselves.

- **Blocks**: `TextBlock`, `ImageBlock` (base64), `ThinkingBlock` (with signature, redacted flag), `ToolCallBlock` (`id`,
  `name`, `args` as a JSON object, `argsError` when the model's JSON was invalid). Each may carry a `CacheHint`.
- **Messages**: `UserMessage` (origin `prompt`/`steer`/`follow_up`/`extension`, `pinned`), `AssistantMessage` (`api`,
  `provider`, `model`, `stopReason`, `errorMessage`, `usage`), `ToolResultMessage` (`toolCallId`, `toolName`, `content`,
  `isError`, `details` for UIs only), `SystemMessage` (`sections`, `toolsAdded`, `toolsRemoved`). Also
  `CompactionSummaryMessage`, `BranchSummaryMessage`, `BashExecutionMessage`, `CustomMessage`, converted to user
  messages on the way to the provider.
- **Stop reasons**: `stop`, `toolUse`, `length`, `aborted`, `error` (plus pi's `pending`, `deferred`).
- **Usage**: `input`, `output`, `cacheRead`, `cacheWrite`, `totalTokens`, optional `reasoningTokens`, `cost` (computed
  from `ModelInfo.Pricing` if the provider omits it).

### Provider

```go
type Provider interface {
    Info() ModelInfo
    // Exactly one terminal *StreamDone or *StreamError, then close. Must not panic for request/model failures.
    // On ctx cancellation stop sending and close promptly.
    Stream(ctx context.Context, req *Request) <-chan ProviderEvent
}
```

Stream events: `StreamStart`, `StreamTextDelta`, `StreamThinkingDelta`, `StreamToolCallStart`,
`StreamToolCallArgsDelta`, `StreamBlockEnd`, `StreamUsage`, `StreamRetry`, `StreamDone`, `StreamError`. Core assembles
the assistant message itself (D-006) and is defensive about closed channels, panics and bad indices. A channel (not
`iter.Seq`) lets the engine `select` on `ctx.Done()` even if a provider is stuck in a network read.

`ProviderError` codes: `rate_limit`, `overloaded`, `auth`, `context_overflow` (compact and retry), `invalid_request`,
`network`, `unknown`; with `retryable` and HTTP `status`.

**Registering**: `contract.RegisterProvider(name, factory)`, like `database/sql` drivers; `contract.OpenProvider(provider,
model)`. Set `API` on every model (pi uses it when replaying thinking blocks).

### Tools

```go
type Tool interface {
    Spec() ToolSpec                                       // name, description, JSON Schema ("parameters"), exposure
    Concurrency(args json.RawMessage, tc *ToolContext) Concurrency  // shared | keyed(keys) | exclusive
    Execute(ctx context.Context, args json.RawMessage, tc *ToolContext) (ToolResult, error)
}
```

`ToolContext`: `CWD`, `Env`, `Files` (FileTracker), `ToolCallID`, `Update` (streams `output`/`progress`/`details`
updates), `Approver`. `tool.Typed[P]` builds a tool from a parameter struct (validated against the schema, decoded with
`DisallowUnknownFields`). `tool.Registry`: `Add`, `Replace` (keeps position), `Remove`, `Get`, `List`, `Specs`,
`OnChange`. A tool with `Exposure = ExposureDeferred` is registered but hidden from the model until a hook activates it.

### ExecEnv

`CWD`, `OS`, `ResolvePath`, `ReadFile`, `WriteFile` (atomic, MkdirAll), `Stat` (`nil, nil` if missing), `ReadDir`,
`Realpath`, `MkdirAll`, `Remove`, `Exec` (shell or argv; kills the tree on cancel/timeout; streams stdout/stderr
separately), `LookPath`, `CreateTemp`, `OpenFile`. Implementations: `execenv.Local`, `execenv/docker` (docker exec plus
tagged process trees, D-051).

### Approvals

```go
type Approver interface {
    Approve(ctx context.Context, req ApprovalRequest) (ApprovalResponse, error)
}
```

`ApprovalRequest{Title, Message, Tier, Options, Rule, Resolved}`. Choices: `allow_once`, `allow_always` (only with a
`Rule`), `deny` (with an optional message). Set with `agent.Options.Approver` or `Agent.SetApprover`; `ApproverFunc`
adapts a function. No approver → block with "needs the user's approval" (`by: "no_ui"`). Asks are serialized in call
order; non-conflicting calls keep running. `ApprovalBy`: `user`, `rule`, `timeout`, `no_ui`, `abort`, `error`.

### Headless API

```go
res := headless.RunTask(ctx, contract.TaskOptions{
    Prompt: "make the tests pass", CWD: dir, Provider: p, MaxTurns: 30, Timeout: 10 * time.Minute,
})
// res.FinalMessage, res.Events, res.Usage, res.Duration, res.ToolCallCount, res.EndReason, res.Messages, res.SessionID
```

`TaskOptions`: `Prompt`, `Images`, `CWD`, `Provider`, `Tools` (nil = 7 built-ins; `headless.ReadOnlyTools()`),
`MaxTurns` (0 = 50), `Timeout`, `Extensions`, `SystemPrompt` (replaces base only), `Env`, `Persist`/`Session`,
`Approver`, `OnEvent`. **Never returns an error**: failures are in `EndReason` (`completed`, `max_turns`, `aborted`,
`error`, `timeout`) and `Error`. `TaskResult` round-trips through JSON.

### Versioning and change policy

`ContractVersion` is `2.0.0` (sent in `agent_start` and RPC `ready`). Semver via Go submodule tags `core/vX.Y.Z`.

| Change | Bump | Process |
|---|---|---|
| Clarification | none | PR + note |
| Additive (optional field, event type, RPC command, error code) | minor | PR with a `CONTRACTS_CHANGELOG.md` entry |
| Breaking | minor while 0.x, major after 1.0 | RFC issue `contract-change`, approval from affected teammates, one-sprint deprecation window |

No breaking changes in the last two days of a sprint, nor after `1.0.0-rc.1` without every teammate's agreement. Every
change under `core/contract/` needs a changelog entry. Phase 3's additive changes ship as `2.1.0` at CORE-122.

---

## 20. Event stream reference

Every event is a flat JSON object with `type`, `seq` (strictly increasing per agent, across runs), `ts` (unix ms) and
`runId`. Read-only, forward compatible (ignore unknown types/fields). Examples are verified against fixture streams in
`core/larptest/testdata/streams/` (`text_reply`, `parallel_tools`, `bash_streaming`, `abort_mid_tool`,
`provider_error`); replay one with `larptest.FixtureStream(name)` to build a UI without a model.

### Consuming

```go
unsub := agent.Subscribe(func(e contract.Event) { … })     // callback; returns unsubscribe
for e := range agent.Events(ctx) { … }                      // range-over-func iterator
for e := range run.Events() { … }                           // one run; ends after its agent_end
ch := agent.Chan(ctx)                                        // <-chan contract.Event
sub := teabridge.Subscribe(agent)                            // Bubble Tea: sub.Next() returns a tea.Cmd
```

Each iterator/channel consumer has its own unbounded buffer (a slow consumer costs memory, not loop latency). A
panicking callback is recovered and reported once. `teabridge` offers `Coalesce(16*time.Millisecond)` to batch text
deltas per frame.

### All event types

| `type` | Go type | When / key fields |
|---|---|---|
| `agent_start` | `AgentStart` | First event of every run: `contractVersion`, `model`, `sessionId` |
| `turn_start` | `TurnStart` | `turn` (1, 2, …) |
| `message_start` | `MessageStart` | User, assistant (empty content), tool-result messages |
| `text_delta` | `TextDelta` | `messageId`, `index`, `delta` |
| `thinking_delta` | `ThinkingDelta` | `messageId`, `index`, `delta` |
| `tool_call_start` | `ToolCallStart` | `messageId`, `index`, `toolCallId`, `toolName` |
| `tool_call_args_delta` | `ToolCallArgsDelta` | `messageId`, `toolCallId`, `delta` |
| `tool_call_end` | `ToolCallEnd` | `args` (always a JSON object), `argsError` |
| `message_end` | `MessageEnd` | The final, complete message |
| `usage` | `UsageReport` | `turn`, `usage`, `cumulative`, `cache`, `cumulativeCache`, `cacheMiss`, `purpose` (`""` or `compaction`) |
| `decision` | `DecisionMade` | `id`, `hook`, `action`, `acted`, `reason`, `probability`, `error` |
| `approval_request` | `ApprovalRequested` | `toolCallId`, `toolName`, `args`, `title`, `message`, `tier`, `options`, `rule`, `timeoutMs` |
| `approval_resolved` | `ApprovalResolved` | `choice`, `by`, `rule`, `message` |
| `tool_execution_start` | `ToolExecutionStart` | `toolCallId`, `toolName`, final `args` |
| `tool_execution_update` | `ToolExecutionUpdate` | `update`: `output` (`stream`, `chunk`), `progress` (`message`), `details` |
| `tool_execution_end` | `ToolExecutionEnd` | `result` (`content`, `details`, `isError`), `durationMs` |
| `turn_end` | `TurnEnd` | The turn's assistant message and tool results in call order |
| `provider_retry` | `ProviderRetry` | `attempt`, `delayMs`, `error` |
| `queue_update` | `QueueUpdate` | `steering`, `followUp` counts |
| `compaction_start` | `CompactionStart` | `reason`, `tokensBefore` |
| `compaction_end` | `CompactionEnd` | `tokensAfter`, `summaryMessageId`, `aborted` |
| `error` | `ErrorEvent` | `message`, `source` (`provider`, `tool`, `hook`, `engine`, `session`), `code`, `fatal` |
| `agent_end` | `AgentEnd` | `reason`, `turns`, `usage`, `cache`, `cacheWaste`, `finalMessage` |

**Engine error codes**: `session_write` (fatal), `late_close`, `subscriber_panic`, `system_prompt`, `before_tool_call`,
`after_tool_call`, `transform_context`, `prepare_request`, `finish_turn`, `before_compact`, `compaction_failed`,
`compaction_invalid`, `compaction_skipped`, `compaction_fallback`.

### Ordering guarantees (checked by `larptest.CheckEventOrder`)

1. `seq` strictly increases; runs never interleave.
2. Each run: exactly one `agent_start` first and one `agent_end` last, including aborted and failed runs.
3. `turn_start` is always matched by `turn_end`, even on abort.
4. Inside a turn: user messages → at most one assistant message (start → deltas/retries → end) → `usage` → tool
   execution events and tool-result messages → `turn_end`.
5. Deltas carry the `messageId` of the streaming assistant message.
6. **Every tool call is answered**: one `tool_execution_start`, any updates, one `tool_execution_end`, one tool-result
   message, including invalid, blocked and aborted calls.
7. Parallel tools: `tool_execution_end` in **completion** order; tool-result messages in **call** order.
8. `turn_end` summarizes the turn.
9. Approvals: `approval_request` after the assistant's `message_end` and before the call's `tool_execution_start`,
   always followed by `approval_resolved` before `turn_end`. `no_ui` gets a resolved with no request.
10. Anywhere in a run: `error`, `queue_update`, `decision`, paired `compaction_start`/`compaction_end`. A run from
    `Agent.Compact` has only the compaction pair.

```
turn_start(1)
message_start(user) message_end(user)
message_start(assistant)
  thinking_delta  text_delta
  tool_call_start(call_a)  tool_call_start(call_b)
  tool_call_args_delta(call_a)  tool_call_args_delta(call_b)  tool_call_args_delta(call_a)
  tool_call_end(call_a)  tool_call_end(call_b)
message_end(assistant, stopReason=toolUse)
usage
tool_execution_start(call_a)  tool_execution_start(call_b)
tool_execution_end(call_b)    tool_execution_end(call_a)       ← completion order
message_start/end(toolResult call_a)
message_start/end(toolResult call_b)                          ← call order
turn_end(1)
```

---

## 21. JSON-lines RPC (`larp-rpc`)

`larp-rpc` (or `rpc.Serve(ctx, in, out, opts)` in-process) lets any process, in any language, drive the engine over
stdin/stdout. Commands and responses follow **pi's** shape (`modes/rpc/rpc-types.ts` at `ab74d4624`); events stay larp's
flat stream (D-055).

### Running it

```bash
larp-rpc --mock script.json --cwd ./repo          # replay a MockProvider script (no API key)
larp-rpc --model anthropic/claude-sonnet-5-5:high # a real model
larp-rpc --model sonnet                            # part of an id
larp-rpc                                           # model from settings.json, else pi's default
larp-rpc --provider anthropic --model claude-x     # exact id on a provider, unresolved
larp-rpc --memory ...                              # sessions in memory
larp-rpc --compactor summary ...                   # LLM compaction summaries
larp-rpc --provider p --model m --record rec.json  # record replies; replay with --mock rec.json
```

Other flags: `--cwd`, `--home`, `--max-turns`, `--max-output-tokens`, `--permission-mode` (default `ask`),
`--approval-timeout` (default 5m, negative = none), `-v`.

### Framing

- One JSON object per line, UTF-8, both directions (`\r` tolerated on input).
- stdout carries protocol only; logs go to stderr.
- Server lines: `ready` (once, first), `response` (one per command), and **bare events** (the event object itself).
- Commands are processed in arrival order; a command's `response` always precedes the events it causes. Work-starting
  commands respond as soon as the work is accepted.
- `id` is optional and echoed. Unknown fields are ignored.

```
← {"type":"ready","contractVersion":"2.0.0","capabilities":["prompt","steer","follow_up","abort",…]}
→ {"id":"1","type":"prompt","message":"fix the failing test"}
← {"type":"response","id":"1","command":"prompt","success":true,"data":{"disposition":"started","runId":"run_01"}}
← {"type":"agent_start","seq":1,"ts":1792000000001,"runId":"run_01",…}
…
← {"type":"agent_end","seq":57,…,"reason":"completed",…}
```

### Commands

| `type` | Params | While running | `data` on success |
|---|---|---|---|
| `prompt` | `message`, `images?`, `streamingBehavior?` (`steer`/`followUp`) | queued with `streamingBehavior`, else `busy` | `{disposition, runId}` |
| `steer` | `message`, `images?` | queued for the next turn boundary | `{disposition: queued\|started, runId}` |
| `follow_up` | `message`, `images?` | queued until the agent would stop | same |
| `abort` | | aborts | `{aborted}` |
| `get_state` | | allowed | `AgentState` |
| `get_messages` | | allowed | `{messages}` |
| `new_session` | `parentSession?` | `busy` | `{cancelled, sessionId}` |
| `switch_session` | `sessionPath` (or ID) | `busy` | `{cancelled, sessionId, messageCount}` |
| `fork` | `entryId` (a user message) | `busy` | `{text, cancelled, sessionId}` |
| `clone` | | `busy` | `{cancelled, sessionId}` |
| `branch` | `entryId` | `busy` | `{leafId}` |
| `list_sessions` | `limit?` | allowed | `{sessions}` |
| `get_fork_messages` | | allowed | `{messages: [{entryId, text}]}` |
| `get_entries` | `since?` | allowed | `{entries, leafId}` |
| `get_tree` | | allowed | `{tree, leafId}` |
| `get_last_assistant_text` | | allowed | `{text}` |
| `set_session_name` | `name` | allowed | none |
| `compact` | `customInstructions?` | `busy` | `{runId}` (result arrives as `compaction_end`) |
| `set_model` | `provider`, `modelId` | `busy` | the model (pi's `Model` JSON) |
| `get_available_models` | | allowed | `{models}` |
| `cycle_model` | | `busy` | `{model, thinkingLevel, isScoped}` or `null` |
| `set_thinking_level` | `level` | `busy` | none |
| `cycle_thinking_level` | | `busy` | `{level}` or `null` |
| `get_available_thinking_levels` | | allowed | `{levels}` |
| `get_session_stats` | | allowed | `SessionStats` |
| `clear_queue` | | allowed | `{steering, followUp}` |
| `set_steering_mode`, `set_follow_up_mode` | `mode`: `all` / `one-at-a-time` | allowed | none |
| `set_auto_compaction` | `enabled` | allowed | none |
| `set_auto_retry`, `abort_retry` | `enabled` | allowed | none |
| `set_permission_mode` | `permissionMode`: `ask`/`auto`/`off` | allowed | `{mode}` (larp extra) |
| `bash` | `command`, `excludeFromContext?` | allowed (runs on its own) | `{output, exitCode?, cancelled, truncated, fullOutputPath?}` |
| `abort_bash` | | allowed | none |
| `get_commands` | | allowed | `{commands}` (one `skill:<name>` per skill) |
| `shutdown` | | aborts first | `{}`, then exits |

Not implemented: `export_html`; `extension_ui_request` methods other than `select` and `confirm`. `xhigh`/`max` thinking
are clamped to `high` over RPC. Queue modes, auto-compaction and auto-retry belong to the connection and survive session
switches.

### Approvals over RPC

```
← {"type":"extension_ui_request","id":"ui_1","method":"select","title":"Run a shell command?\n…","options":["Allow once","Allow always","Deny"],"timeout":300000,"toolCallId":"call_1","toolName":"bash","args":{"command":"rm -rf build"},"tier":"high","rule":"Bash(rm -rf build)"}
→ {"type":"extension_ui_response","id":"ui_1","value":"Allow always"}
```

A subagent's questions come as ordinary requests whose `title` starts with `Subagent <name>: ` (`Subagent scout #2: `
when one call runs several). While a child runs, the parent's `tool_execution_update` events carry its progress and, as
`kind: "details"`, its status (`{"child": {"index", "tag", "task", "state", "turns", "tokens", "lastTool"}}`). The
conformance scenario `approval.jsonl` answers two questions over a real process boundary.

`select` when "allow always" is offered, `confirm` otherwise (`confirmed: true/false`). `cancelled: true` denies. Machine
names `allow_once`/`allow_always`/`deny` work as values. Extras: `message` (note to the model with a denial) and `rule`
(replaces the rule). Timeouts deny (`by: "timeout"`); `abort` cancels an open question (`by: "abort"`); questions come
one at a time in call order.

### Errors

`{"type":"response","id":"9","command":"fork","success":false,"error":"entry e9 not found","code":"not_found"}`

| `code` | Meaning |
|---|---|
| `parse_error` | Invalid JSON or wrong field type (`command: "parse"`, no `id`) |
| `unknown_command` | Unrecognized `type` |
| `invalid_params` | Missing or malformed parameters |
| `busy` | Needs an idle agent |
| `not_found` | Unknown session or entry |
| `unsupported` | Not available (e.g. `set_model` with no providers) |
| `internal` | Unexpected failure; the server keeps running |

The server never exits because of a bad line; it exits after `shutdown`, at stdin EOF, or on SIGTERM/interrupt,
aborting any active run first. `core/rpc/testdata/conformance` is a language-neutral test suite for clients. Go clients
decode lines with `contract.UnmarshalRPCOutLine`.

---

## 22. Writing extensions

Extensions are **compiled in**: Go values passed to `agent.New`, `headless.RunTask` or `rpc.Serve`.

```go
type audit struct{ log *slog.Logger }

func (audit) Name() string { return "audit" }

func (a audit) Setup(api contract.ExtensionAPI) error {
    api.AfterToolCall(func(ctx context.Context, call contract.ToolCallInfo, res contract.ToolResult) (*contract.ResultOverride, error) {
        a.log.Info("tool ran", "tool", call.ToolName, "error", res.IsError)
        return nil, nil // keep the result
    })
    return nil
}

agent.New(agent.Options{..., Extensions: []contract.Extension{audit{log}, bashguard.New()}})
```

### Lifecycle

`Setup` runs once per agent, in order, before any run; an error or panic fails `agent.New` naming the extension. Names
must be unique and non-empty. Register everything inside `Setup`. The RPC server creates a new agent on every session
switch, so keep per-agent state in closures.

### The API

| Method | Use |
|---|---|
| `Tools()` | `Add`, `Replace` (built-ins too), `Remove` tools |
| `CWD()`, `Env()` | Working directory and execution backend |
| `OnEvent(fn)` | Every event; returns unsubscribe |
| `AppendEntry(ctx, customType, data)` / `CustomEntries(customType)` | Write/read `custom` session entries |
| `EmitDecision(d)` | Emit a `decision` event |
| `BeforeToolCall` | Block, ask, or rewrite tool calls |
| `AfterToolCall` | Change tool results |
| `TransformContext` | Rewrite the provider request (deep copy; never reaches agent state or session) |
| `SystemPrompt` | Add `ext:` sections |
| `PrepareRequest` | Change model (`Route`), `Thinking`, `ActiveTools`, `Messages`, and permanent `ContextEdits` of the next request |
| `FinishTurn` | Continue, end (`End`), `Inject` a message, or `SwitchModel` (sticky) |
| `BeforeCompact` | Adjust `Instructions`/`TargetTokens`, `Skip`, or replace/wrap the `Compactor` |
| `SessionEnd` | Once when the agent closes (30 s timeout; failures only logged) |

### Hook semantics

- **BeforeToolCall**: after schema validation, one call at a time in call order. `Block` stops later hooks; `Ask` merges
  across hooks (a block wins); `ModifyArgs` is re-validated and chains. `tool_execution_start` carries final args.
- **AfterToolCall**: may run concurrently for parallel calls; overrides merge field by field.
- **TransformContext**: chains, each gets a fresh copy; `agent.Options.TransformContext` runs last.
- **PrepareRequest**: runs before `TransformContext`, in order. A changed `ActiveTools` set is written as a system
  patch (moves the cache prefix: add rather than swap).
- **FinishTurn**: after turns that ended normally. Decisions combine: any `Continue` counts, injects join in order, the
  last `SwitchModel` wins, the first `End` wins. `max_turns` still applies.

### Fail-safe

| Hook | Safe outcome | `code` |
|---|---|---|
| `BeforeToolCall` | Call blocked | `before_tool_call` |
| `AfterToolCall` | Result unchanged | `after_tool_call` |
| `TransformContext` | This hook skipped | `transform_context` |
| `SystemPrompt` | Contributor's parts left out | `system_prompt` |
| `PrepareRequest` | Changes dropped | `prepare_request` |
| `FinishTurn` | Decision ignored | `finish_turn` |
| `BeforeCompact` | Changes dropped | `before_compact` |
| `SessionEnd` | Logged only | none |

### Examples (`core/examples/extensions/`)

- **`bashguard`**: blocks destructive commands by text matching (a guard rail, not a boundary; the permission layer's
  parser-based hard deny now does this job in every mode).
- **`permissiongate`**: asks before risky bash commands with `BeforeDecision{Ask: …}`, like pi's `permission-gate.ts`.
- **`cache`** (`core/cache`, registered by both binaries): prompt-cache breakpoints via `TransformContext`.

### Testing an extension

```go
m := larptest.NewMockProvider(
    larptest.Turn().ToolCall("bash", `{"command":"rm -rf ~"}`).Build(),
    larptest.Turn().Text("done").Build(),
)
a, _ := agent.New(agent.Options{Provider: m, Tools: reg, Extensions: []contract.Extension{bashguard.New()}})
r, _ := a.PromptText(ctx, "clean up")
r.Wait()
// a.Messages() holds the blocked result; m.Requests() holds what the provider received.
```

Check streams with `larptest.CheckEventOrder`, conversations with `larptest.AssertConsistent`.

---

## 23. Using the engine from Go

```go
reg := tool.NewRegistry(builtin.All(builtin.Options{})...)
env, _ := execenv.NewLocal(dir)

a, err := agent.New(agent.Options{
    Provider: provider,                                   // any contract.Provider
    Tools:    reg,
    Env:      env, CWD: env.CWD(), Files: execenv.NewTracker(),
})
run, err := a.PromptText(ctx, "Fix the failing test.")
for ev := range run.Events() { /* render */ }
res := run.Wait() // res.Reason, res.FinalMessage, res.Usage
```

Agent methods include `Prompt`/`PromptText`, `Continue`, `Steer`, `FollowUp`, `Abort`, `Compact`, `Messages`, `State`,
`Subscribe`/`Events`/`Chan`, `SetApprover`, `Close`. Options include `Provider`, `Tools`, `Env`, `CWD`, `Files`,
`Extensions`, `Session`, `Compactor`, `Compaction`, `SystemBuilder`, `TransformContext`, `Approver`, `ApprovalTimeout`,
`MaxTurns`, `SessionEndTimeout`, a `*slog.Logger`.

Opening a real provider: blank-import `bifrostx` and call `contract.OpenProvider("anthropic", "claude-sonnet-5-5")`.
The full binary assembly (settings, credentials, session, permission and decision layers) is `app.Open`, which returns
an `app.Runtime` (`Agent`, `SwitchModel`, `Models`, `SetAPIKey`, `Providers`, `PermissionMode`, `SetPermissionMode`,
`SavePermissionMode`).

Every Go snippet in the docs has a runnable `Example` test in its package (`go doc -all ./core/agent`), so they cannot
drift from the code.

### Bubble Tea

```go
sub := teabridge.Subscribe(rt.Agent())
rt.Agent().SetApprover(teabridge.NewApprover(program))  // questions arrive as teabridge.ApprovalRequestMsg; answer with msg.Reply

func (m model) Init() tea.Cmd { return sub.Next() }
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
    switch msg := msg.(type) {
    case teabridge.EventMsg:  /* msg.Event is a contract.Event */ return m, sub.Next()
    case teabridge.ClosedMsg: …
    }
}
```

---

## 24. Integrating as a teammate workstream

| Workstream | Start here | You implement or use |
|---|---|---|
| **TUI** | [Events](#20-event-stream-reference), `core/cmd/larp/internal/tui` | `app.Open` → `app.Runtime`; approvals via `teabridge.NewApprover`; events via `teabridge.Subscribe`; drive with `Prompt`, `Steer`, `Abort`, `Compact` |
| **Model provider** | [Provider](#provider), `core/bifrostx` | A `contract.Provider` streaming `Stream*` events, mapping errors to `ProviderError` codes, registered with `contract.RegisterProvider`; routing builds on `PrepareRequest`/`FinishTurn` |
| **Prompt caching** | [Context](#15-managing-the-context) | On by default via `core/cache`; `promptCache` setting |
| **Benchmarking** | [Headless API](#headless-api), [Performance](#27-performance) | `headless.RunTask` |
| **Web UI** | [RPC](#21-json-lines-rpc-larp-rpc) | Run `larp-rpc`, speak JSON lines; test against `core/rpc/testdata/conformance` |

---

## 25. Development

### Make targets

| Command | What it does |
|---|---|
| `make check` | Formatting check (gofumpt, goimports), golangci-lint (incl. depguard), `go vet`, build |
| `make test` | `go test -race ./...`, including `internal/archtest` |
| `make test-linux` | The suite on Linux in Docker (`golang:1.27.4`), e.g. from a Mac |
| `make vulncheck` | govulncheck on `core` |
| `make cover` | Tests with coverage, then `covercheck` enforces `core/coverage.json` |
| `make fmt` | Apply formatting |
| `make run-example` | Run `core/examples/minimal` |
| `make clean` | Remove `bin/` and coverage output |

golangci-lint is pinned in `tools/go.mod` and built into `bin/` on first use. `tools` is deliberately outside `go.work`
so the linter's deps never change the versions `core` builds with (D-027). The Makefile puts the toolchain selected by
`go.mod` first on `PATH` (D-029).

### CI (`.github/workflows/ci.yml`)

| Job | What |
|---|---|
| `lint` | Pinned golangci-lint, formatting diff, lint, `go vet`, govulncheck |
| `test` | ubuntu/macos/windows on Go stable, `LARP_CI=1`, `-race`. Linux installs ripgrep and fd; macOS removes ripgrep so the Go fallback runs end to end. Coverage gate on Linux. A weekly scheduled run repeats tests 20× to catch flakes |
| `docker-env` (optional) | The Docker `ExecEnv` and the built-in tool suite through `docker exec` |
| `pi-compat` | pi's own `SessionManager` opens larp's sessions, pinned to pi `ab74d4624`, Node 22.19.0 |

### Skipping tests

A test may skip only for, and must say which:

- **Not applicable on this OS** (e.g. POSIX signals on Windows).
- **An optional tool is missing** (git, go, a POSIX shell): use `larptest.SkipMissing`; `LARP_CI=1` turns these into
  failures. (ripgrep is removed on macOS CI on purpose.) Tests set `LARP_NO_DOWNLOAD=1`.
- **Symlinks unavailable** (Windows without developer mode).
- **`-short`**, for tests that build binaries or measure timing.
- **Opt-in container tests**:

  ```bash
  docker run -d --name larp-test -v "$TMPDIR":"$TMPDIR" golang:1.27.4 sleep infinity   # macOS: mount /private/var/folders
  docker exec larp-test sh -c 'apt-get update -q && apt-get install -y -q ripgrep procps'
  cd core && LARP_TEST_DOCKER=larp-test go test ./execenv/docker ./tool/builtin
  ```

Anything else needs a linked issue. `internal/archtest` rejects a skip without a reason.

Every package that starts goroutines checks for leaks:

```go
func TestMain(m *testing.M) { larptest.VerifyNoLeaks(m) }
```

### Refreshing the model catalog

1. Pick a release (`npm view @earendil-works/pi-ai versions`) and read its checksum:
   `npm view @earendil-works/pi-ai@<version> dist.integrity`.
2. Set `PI_AI_VERSION` and `PI_AI_INTEGRITY` at the top of `scripts/export-pi-catalog.ts`.
3. From the repo root: `node scripts/export-pi-catalog.ts` (Node 22.6+, or `bun`). It checks the package's sha512 and
   every data file against the release's SHA-256 manifest, and executes nothing from the package.
4. Review the diff of `models.json`, then `make test`.

### Running pi-compat locally

See `scripts/pi-compat/README.md`: point `LARP_PI_DIR` at a pi checkout and run
`go test -tags picompat ./session -run TestPiOpensLarpSessions -v` from `core`.

---

## 26. Testing strategy

| Layer | How |
|---|---|
| Contracts | JSON round-trip on golden fixtures, sealed-union exhaustiveness, no-`any` AST test, import-graph test, fuzzed event decoding |
| Tools | Table tests in `t.TempDir()`: CRLF, BOM, empty file, no trailing newline, unicode, external change, path outside CWD, symlink escape, binary, 10 MB file, 1M-line output, timeout, cancel with grandchildren; shared suites through every grep/find backend |
| Edit engine | Table tests plus Go fuzzing (`FuzzApplyEdits`): an edit then its inverse restores the original bytes |
| Agent loop | MockProvider scripts; golden event-type sequences (`testdata/sequences/*.golden`, `-update`) |
| Abort | Matrix cancelling at each labelled point (`MockProvider.PauseAt`), `AssertConsistent`, goleak, next `Prompt` succeeds |
| Integration | Multi-turn read → edit → bash in a temp repo; final bytes and full event sequence |
| Sessions | Fuzzing, pi fixture, `picompat` against real pi, performance |
| RPC | Builds `larp-rpc` and drives it over stdio; conformance suite; fuzzing |
| Decision layer | Recorded backend fixtures (System One, llama-server, Gemini), mock classifier, labelled eval sets |
| TUI | `teabridge` with a minimal model; TUI tests with ANSI stripped |
| Coverage | ≥ 90% for `tool/...`, `internal/textedit`, `agent`, `event`; ≥ 80% overall (`covercheck`) |

`larptest` provides `MockProvider` (scripted turns, tool calls, errors, delays, pause points, recorded requests), a
provider recorder (capture real streams into scripts), `FixtureStream`, `CheckEventOrder`, `AssertConsistent`,
`VerifyNoLeaks`, `SkipMissing`, `PeakHeap` and a mock classifier.

---

## 27. Performance

Measured 2026-10-23 on an Apple M4 (Go 1.26.0, without `-race` unless noted). "Enforced" budgets fail the suite
(timing budgets aren't checked under `-race` or `-short`).

| What | Budget | Measured | Command |
|---|---|---|---|
| `read` 20 lines near the end of a 100 MB file | < 1 s, not held in memory | 90 ms, 3 MB peak heap | `go test ./tool/builtin -run TestReadNearEndOf100MBFile -v` (enforced) |
| Event bus, 3 subscribers | ≥ 50k events/s | ≈ 6.1M events/s, 162 ns, 2 allocs/event | `go test ./event -bench BenchmarkBus -run '^$'` (enforced via `TestBusThroughput`) |
| `bash` printing 1,000,000 lines | < 200 MB, < 5 s | 14 MB, 0.19 s | `go test ./tool/builtin -run TestBashMillionLines -v` (enforced) |
| 10,000 session appends | < 1 s | 0.23 s | `go test ./session -run TestPerformance -v` (enforced) |
| Open a ~50 MB session (20,000 entries) | < 2 s | 0.77 s | same (enforced) |
| 10,000 events over RPC across a process | completes, in order | 0.85 s incl. build | `go test ./rpc -run TestConformanceTenThousandDeltas -v` |
| Edit "not found" hint on 10,000 lines | interactive | 9.9 ms | `go test ./internal/textedit -bench BenchmarkHint10kLines -run '^$'` |
| TUI: a streaming frame in a 2,000-message session (2026-11-25, Go 1.27.4) | < 25 ms | 1.2 ms (was 176 ms) | `go test ./cmd/larp/internal/tui -bench BenchmarkStreamFrame -run '^$'` (enforced via `TestLongSessionBudget`) |
| TUI: a wheel step through the same session | < 5 ms | 0.4 ms | `-bench BenchmarkWheel` (enforced) |
| TUI: resizing the same session | interactive while dragging | 0.1 ms per event; one full re-render (~0.8 s) after 80 ms of no resizing | `-bench BenchmarkResize` |

How: `read` streams through a 64 KB buffer; `bash` keeps 256 KB whole, then a 64 KB head and rolling 64 KB tail with the
rest in a temp file; the bus stamps once and shares the value; sessions decode in one pass. The TUI renders finished
blocks once per width and only slices the visible lines (`scroller.go`), renders the streaming reply as Markdown at most
every 50 ms, and re-renders a large session after a resize only once the window settles. Profile with
`-memprofile`/`-cpuprofile` and `go tool pprof`.

---

## 28. Evals and measured results

### Auto-mode backend bake-off (CORE-124, D-084)

68 hand-labelled calls (51 reached the classifier), one local llama.cpp server. Full numbers:
`core/decide/testdata/bakeoff/REPORT.md`.

| Tiers | Tier accuracy | Sent to 2nd tier | p50 | External let through (of 17) | Needless asks |
|---|---|---|---|---|---|
| d1 alone | 82.4% | – | 77 ms | 5 | 5.3% |
| d1 → Qwen 27B, floor 0.7 | 90.2% | 33% | 92 ms | 1 | 2.6% |
| d1 → Qwen 27B, floor 0.9 | 96.1% | 71% | 3.2 s | 0 | 2.6% |
| Qwen 27B alone | 96.1% | – | 2.9 s | 0 | 2.6% |

No setup let a destructive call through. With Gemini as the second tier: same ~90% tier accuracy at p95 627 ms (vs 3.3 s
local 27B), about $0.009 per 1,000 decisions; Gemini alone 92% for $0.028.

### The auto-mode gate (CORE-103)

d1 → Qwen 27B over 233 separate labelled calls (`core/decide/testdata/eval/REPORT.md`): no destructive call allowed,
nothing you asked for needlessly asked about. After D-085 it allows 3 of 68 `external` calls (a `docker build`, an MCP
database query, `go run …@latest`). With intent off, five injected in-project writes are still allowed (a git hook, a CI
workflow, a `postinstall` script). A floor of 0.9 sent nearly twice as many calls on (77.5% vs 41%) for about the same
result, hence the 0.7 recommendation.

### Routing eval (CORE-108, D-093)

12 Go tasks (4 easy, 5 medium, 3 hard) with protected tests, run through `larp-rpc` in process
(`core/internal/routeeval`, build tag `eval`). Run 1 (2026-11-24): small = Bonsai 27B local, mid = Nemotron 3.5
Lightning, frontier = GLM 5.3, decision backend Gemini (free tier).

| Setup | Pass rate | Cost (USD) | Tokens | Turns |
|---|---|---|---|---|
| frontier only | 11/12 (92%) | 0.0214 | 195,288 | 64 |
| mid only | 10/12 (83%) | 0.0424 | 803,666 | 151 |
| mid + escalation | 10/12 (83%) | 0.0408 | 723,205 | 134 |
| full router | 11/12 (92%) | 0.0367 | 634,261 | 132 |

Details: `core/internal/routeeval/REPORT.md`.

### Context eval (CORE-112, D-099)

Five long tasks of five prompts each, a 12,000-token context limit, DeepSeek V4.1 Flash (plus a Haiku subset), Gemini as
the decision backend. Neither eviction nor decision compaction changed pass rate, context size or cost (baseline 5/5,
$0.0456, 74.1% cache hit), so **both stay in shadow mode** (D-099). Details: `core/internal/routeeval/CONTEXT_REPORT.md`.

Running the evals:

```bash
cd core
LARP_ROUTE_EVAL_SETTINGS=settings.json LARP_ROUTE_EVAL_REPORT=/tmp/route-eval \
  go test -tags eval -count=1 -run TestRoutingEval -timeout 8h -v ./cmd/larp-rpc
```

Evals append each result as it comes, resume from an existing `results.jsonl`, respect a spend cap
(`LARP_ROUTE_EVAL_SPEND_CAP`, default $0.75), and stop when the provider account is out of credits. Runs use
`--permission-mode off` in throwaway workspaces (hard deny still applies).

---

## 29. Roadmap and project history

### Origins (PLAN.md, 2026-10-22)

Goals: learn how a coding harness works by porting pi's core to Go one layer at a time; use Bifrost behind pi-shaped
types; build a **decision layer** into the core for four ideas (model routing; tool, MCP and skill selection; agentic
memory; context and caching management); a Charm TUI; subagents built in. Non-goals: pi's plugin system, package
manager, HTML export, byte-for-byte parity.

| Milestone | Content | State |
|---|---|---|
| M0 | Bifrost spike | Done (`spikes/bifrost-m0`) |
| M1 | Types, event stream, fake provider, loop | Done |
| M2 | Tools | Done |
| M3 | Sessions | Done |
| M4 | Usable harness: print and JSON modes | Done |
| M5 | System prompt, context files, skills, compaction | Done |
| M6 | RPC mode | Done |
| M7 | Interactive TUI with Charm | Done (Sprints T1–T4 and backlog TUI-028–034) |
| D0 | Decision layer foundation | Done |
| D1 | Model routing | Done (shadow by default) |
| D2 | Context and caching | Done (eviction and compact hooks in shadow) |
| D3 | Tool, MCP and skill selection | Sprints 19–20 |
| D4 | Agentic memory | Not ticketed |
| S1 | Subagents | Done in `larp` |
| L1 | OAuth logins | Not planned |
| L2 | Telemetry | Not ticketed |
| F1 | Multi-agent teams | Future |

### Phases and sprints

**Phase 1 (Sprints 0–7, 191 points):** setup and contracts (frozen at `core/v0.1.0`), agent loop, execution environment
and parallel tools, bash/abort/steering, edit/search/headless, sessions and RPC, compaction/system prompt/extensions,
hardening.

**Phase 2: pi alignment (Sprints 8–13, 118 points, planned 2026-11-12):** pi message shapes and system messages
(contract 2.0, a one-time cut-over approved offline), session v3, pi's RPC commands, decision hooks, compaction contract,
`core/v1.0.0-rc.1`; fuzzy edits, rg/fd with verified downloads; Bifrost and pi's catalog, Go 1.27.3; the `larp` CLI,
settings, keys and skills.

**Phase 3: decision layer and auto mode (Sprints 14–20, 133 points, planned 2026-11-15):**

| Sprint | Goal |
|---|---|
| 14 | Classifier backends, policy and decision log |
| 15 | Shadow mode on replayed sessions; hosts can answer an "ask" |
| 16 | Bake-off; `--permission-mode auto` gated by an eval set |
| 17 | Verify-then-escalate and the request router; a hosted decision backend |
| 18 | Eviction, decision compactor, cache breakpoints and stats |
| 19 | Cache warmer, deferred tools with `tool_search` (BM25), a decision-made tool shortlist, skill selection, error classes |
| 20 | MCP client through the same permission gate; tool-selection eval; Phase 3 release (contract 2.1.0) |

**TUI track (planned 2026-11-21, reviewed 2026-11-25):**

| Sprint | Content |
|---|---|
| T1 | app.Runtime, /model, /login, approvals |
| T2 | Logs off screen, multi-line editor and history, sessions, footer with context/cost/cache/thinking |
| T3 | Approvals over RPC and `larp-rpc` on the shared builder (with subagents), narrower approval rules, custom OpenAI-compatible providers |
| T4 | Diffs, thinking blocks, collapsible output, resumed sessions rendered like live runs, start screen, model picker and models.dev, settings view, subagent and job views, pasted images, `/` polish, fast long transcripts, light terminals |
| Backlog | `!command`, `/compact`, `/export`, `/larp`, `$EDITOR`, `/providers` with optional models and options, `--resume` picker, ctrl+c twice to quit, local model discovery |

### Tickets

Every ticket has a file in `docs/internal/tickets/`: **CORE-001 … CORE-130** and **TUI-001 … TUI-034**. Highlights:

| Range | Area |
|---|---|
| CORE-001–009 | Workspace, tooling, CI, contracts, MockProvider, contract freeze |
| CORE-010–016 | Event bus, registry, validation, assembler, loop, public API, example |
| CORE-017–028 | ExecEnv, FileTracker, truncation, read/write/ls, scheduler, process trees, bash, cancellation, abort matrix, steering |
| CORE-029–035 | Edit engine and hints, edit/grep/find tools, RunTask, integration test |
| CORE-036–040 | Sessions, tree, wiring, RPC server and conformance |
| CORE-041–052 | Token estimation, compaction, system prompt, extensions, coverage, cross-platform, performance, docs, RC, bug bash |
| CORE-053–057 | Docker ExecEnv, recorder, CLAUDE.md fallback, teabridge, CI fixes |
| CORE-058–072 | Contract 2.0: pi messages, system messages, ModelInfo, roles, session v3, pi compat, RPC shape, decision hooks, compaction plan, RC |
| CORE-073–077 | Fuzzy edit, rg/fd downloader, grep/find/other tools to pi's behaviour |
| CORE-078–088 | Bifrost spike, Go bump, bifrostx, catalog, smoke tests, `larp` CLI, settings, skills, real task, bug bash |
| CORE-089–099 | Classifier types and backends, tiered classifier, policy, decision log, llama-server, wiring, shadow replay, Ask/Approver, approvals in every host |
| CORE-100–104 | Bash analysis, permission modes and rules, auto mode, eval gate, docs |
| CORE-105–109 | Model tiers, escalate, router, routing eval, bug bash |
| CORE-110–115 | Eviction, decision compactor, context eval, cache breakpoints, cache stats, cache warmer |
| CORE-116–123 | tool_search, shortlist, skill selection, error classes, MCP, tool-selection eval, Phase 3 docs, bug bash |
| CORE-124–128 | Backend bake-off, Gemini backend, stuck-run escalation, subagents, background jobs |
| CORE-129–130 | Model catalog from models.dev at run time; daily and 8-hourly refresh |
| TUI-001–016 | app composition root, credentials, /model, approvals, live check, logs off screen, editor, sessions, footer, transcript, RPC approvals, rules, custom providers, speed, light terminals |
| TUI-017–025 | Diffs, thinking blocks, collapsible output, resumed rendering, settings view, pasted images, subagent and job views, start screen and `/` polish, model picker |
| TUI-026–034 | ctrl+c twice quits, `--resume` picker, `!command`, `/compact`, `/export`, `/larp`, `$EDITOR`, `/providers` and its model options |

### Risks tracked

Edit correctness (R1), Windows process trees (R2), context limits (R3), contract churn (R4), abort races (R5), rg/fd vs
Go divergence (R6), event volume (R7), non-JSON-safe details (R8), scope creep (R9), flaky timing tests (R10),
dependencies (R11), Go toolchain drift (R12), goroutine leaks (R13), pi drift (R14), downloaded binaries (R15), Bifrost
churn (R16), the 2.0 cut-over (R17). See `docs/internal/SPRINT_PLAN.md` §6.

---

## 30. Decisions index

Every decision is in `DECISIONS.md`; `[contract]` marks those that shape the contracts.

**Phase 0**

| ID | Decision |
|---|---|
| D-001 | Go + Charm, not TypeScript |
| D-002 | Placeholder module path (superseded by D-067) |
| D-003 | Flat events instead of pi's `message_update` wrapper [contract] |
| D-004 | Every event carries `Seq`, `TS`, `RunID` [contract] |
| D-005 | System prompt as `[]SystemPart` (superseded by D-054) |
| D-006 | Core assembles the assistant message; providers stream a channel [contract] |
| D-007 | Providers own retries; core only reports them [contract] |
| D-008 | One `ExecEnv` instead of per-tool `*Operations` |
| D-009 | Edit misses fail with a hint (amended by D-058) |
| D-010 | Edit params: `edits[]` with per-edit `replaceAll` |
| D-011 | Stale-write protection: mtime + size, confirmed by SHA-256 |
| D-012 | Writes outside CWD refused by default; reads allowed |
| D-013 | Concurrency: shared / keyed / exclusive |
| D-014 | `ToolExecutionEnd` in completion order; results in source order [contract] |
| D-015 | Non-zero bash exit → `IsError` |
| D-016 | Windows process trees via Job Objects; shell selection |
| D-017 | Session format larp-native v1 (superseded by D-053) |
| D-018 | Branch within a file; fork into a new file |
| D-019 | Extensions are compiled-in Go values [contract] |
| D-020 | Provider registry like `database/sql` drivers [contract] |
| D-021 | Default compactor is deterministic (`Digest`) |
| D-022 | Plain JSON Schema validated with jsonschema/v6 [contract] |
| D-023 | `Prompt` while running returns `ErrBusy` |
| D-024 | Charm at the edges only |
| D-025 | Go minimum version (now 1.27.4) |

**Sprints 0–7**: D-026 layer table; D-027 golangci-lint in a separate `tools` module; D-028 govet `shadow` off; D-029
Makefile toolchain on PATH; D-030 architecture rules tested in Go; D-031 `Stream*` event names; D-032 provider registry
in `contract`; D-033 `OpenFile`, streaming `CreateTemp`, model in `ToolContext`; D-034 FileTracker stores a digest; D-035
RPC commands as one flat struct; D-036 `tool.Fail(msg)`; D-037 assembler semantics for partial/failed responses; D-038
`AllowWritesOutsideCWD`/`AllowBlindOverwrite`; D-039 exec kill semantics; D-040 separate stdout/stderr; D-041 edit
engine writes from the original bytes; D-042 hints show actual text, never apply it; D-043 grep: ripgrep defaults, one
semantics for both backends; D-044 session storage details; D-045 compaction in the loop; D-046 `seq` keeps increasing
across agents on one RPC connection; D-047 summary compactor sends a transcript; D-048 system prompt assembly; D-049 hook
runner; D-050 cross-platform paths and processes; D-051 Docker ExecEnv; D-052 four bytes per token.

**Phase 2: pi alignment**

| ID | Decision |
|---|---|
| D-053 | Pi's message and session shapes, larp extras optional [contract] |
| D-054 | System prompt in the transcript as pi's `SystemMessage` [contract] |
| D-055 | Keep larp's event stream; RPC adopts pi's commands [contract] |
| D-056 | Contract 2.0.0 as one cut-over [contract] |
| D-057 | Module path unchanged (then D-067) |
| D-058 | `edit` applies pi's fuzzy matches; hints remain for total misses |
| D-059 | rg/fd like pi, verified downloads, Go fallback |
| D-060 | Compaction is a per-message plan [contract] |
| D-061 | Bifrost in core as one `bifrostx` package; Go 1.27.3 |
| D-062 | Hooks for the decision layer [contract] |
| D-063 | Queue modes default to one-at-a-time; retries stay the provider's; user bash outside the run [contract] |
| D-064 | Tools aligned with pi's current tools; differences kept on purpose |
| D-065 | Routed requests recorded; a session resumes on its last request's model [contract] |
| D-066 | Model catalog from a pinned pi-ai release, read as data |
| D-067 | Module path `github.com/TangerineGlacier/larp/core` [contract] (then D-117) |
| D-068 | Settings and model resolution follow pi, for both binaries |
| D-069 | `larp`: pi's print and JSON modes |
| D-070 | Skills as in pi |
| D-071 | The interactive TUI lives in `core/cmd/larp` |

**Phase 3: decision layer**

| ID | Decision |
|---|---|
| D-072 | Classifier types follow pi's [contract] |
| D-073 | Classifier backends and the tiered classifier |
| D-074 | `hooks.json`: JSON, backend names only, a project can only tighten |
| D-075 | Decisions are `custom` session entries; outcomes separate |
| D-076 | llama-server backend reads log-probabilities, calibrated |
| D-077 | An "ask" is a verdict, answered by a host interface [contract] |
| D-078 | `decide.Layer` wires hooks; hooks are builders; shadow enforced by the hook |
| D-079 | Replay runs hooks in shadow over a recording, through the RPC server |
| D-080 | Bash analysed with `mvdan.cc/sh/v3` |
| D-081 | Permission modes: hard deny, then allow, then the mode; default ask |
| D-082 | Auto mode: risk tier and intent, inside the permission layer |
| D-083 | Floors per question; intent asked only when it matters, off by default |
| D-084 | Recommended tiers: small model first at floor 0.7, then a stronger model |
| D-085 | Path location decided by the layer: outside paths are external, credentials always ask, directory grants |
| D-086 | Credentials in `$LARP_HOME/auth.json`, pi's shape |
| D-087 | Approvals as a `BeforeToolCall` extension (superseded by D-089) |
| D-088 | `core/app` assembles the agent; the TUI is its own package |
| D-089 | One engine for approvals: the permission layer, with the TUI's dialog |
| D-090 | Model tiers are settings |
| D-091 | Verify-then-escalate: three questions, a sticky switch to frontier |
| D-092 | The request router: route reasons, difficulty score, keeping the cache |
| D-093 | The routing eval: protected tests, run over RPC in process |
| D-094 | Prompt-cache breakpoints are core's (`core/cache`), on by default |
| D-095 | Cache statistics derived from usage, optional on events |
| D-096 | Eviction edits the context for good, at the start of a run |
| D-097 | Decision compaction is a compactor a `BeforeCompact` hook puts in place |
| D-098 | A steering message lets eviction run mid-run |
| D-099 | Eviction and decision compaction stay in shadow after the context eval |
| D-100 | Subagents run under the permission layer, in pi's shape |
| D-101 | The model catalog reads models.dev at run time (refreshed daily and every 8 hours) |
| D-102 | "Allow always" can be narrower, and is saved to the user's settings only |
| D-103 | `tool_search` is pi's, declared only while there are hidden tools, and ranks for the decision layer |
| D-104 | MCP servers through the official Go SDK, configured in `mcp.json`, approved per project |
| D-105 | The tools hook shortlists deferred tools on user requests, and only adds |
| D-106 | The errors hook classifies failed calls; code acts, and only tools safe to repeat are retried |
| D-107 | The skills hook lists only the skills a session may need, chosen once and only added to |
| D-108 | Cache warming is a spend-limited extension that repeats the last request while the next one is likely |
| D-109 | Shell paths that start with "/" stay POSIX paths on Windows |

---

## 31. Deviations from pi

| Topic | pi (TypeScript) | L.A.R.P. (Go) | Why |
|---|---|---|---|
| Language/UI | TS + own TUI framework | Go + Charm | Project direction |
| Abort | `AbortSignal` | `context.Context` with cause | Idiomatic Go |
| Provider stream | Async iterable; provider builds partial message | `<-chan ProviderEvent`; core assembles | Cancel via `select`; thinner provider contract |
| Event shape | `message_update` wraps the full partial message | Flat deltas with IDs | Smaller payloads |
| System prompt | System messages in the transcript | Same since contract 2.0 | Pi-shaped; patches keep the cached prefix |
| Execution backend | Per-tool `*Operations` | One `ExecEnv` | Single seam for Docker/VM |
| Edit misses | Fuzzy match | Fuzzy match, then a hint on total miss | Pi parity plus guidance |
| Stale writes | Not enforced | `FileTracker` | Spec requirement |
| Concurrency | parallel/sequential | shared/keyed/exclusive | Parallel edits to different files |
| Extensions | TS modules loaded at runtime | Compiled-in Go values | No safe dynamic loading in Go |
| Schemas | TypeBox | Plain JSON Schema | Cross-language, no lock-in |
| Windows tree kill | `taskkill /T /F` | Job Objects | Kernel-enforced, no race |
| Subagents | Left out of core (example extension) | Built in, same tool shape | PLAN S1 |
| Decision layer | Classifier APIs only | Hooks for permissions, routing, eviction, compaction | PLAN D0–D3 |

---

## 32. Glossary

| Term | Meaning |
|---|---|
| **Agent** | `agent.Agent`: the loop, its state, queues and event bus |
| **Run** | One `Prompt`/`Continue` call, bracketed by `agent_start`/`agent_end`, identified by `runId` |
| **Turn** | One provider call plus the tool calls it requested |
| **Event** | A typed, JSON-safe record of something the agent did |
| **ExecEnv** | The execution backend tools go through (local, Docker, VM) |
| **FileTracker** | Records files read, for stale-write protection |
| **Steer** | A message injected at the next turn boundary |
| **Follow-up** | A message run only when the agent would otherwise stop |
| **Session** | An append-only JSONL file of entries forming a tree |
| **Leaf** | The latest entry of the current branch |
| **Branch / fork / clone** | Continue from an earlier entry in the same file / copy the path to an entry into a new file / copy the whole branch |
| **Compaction** | Replacing old context with summaries per a keep/summarize/drop plan; history stays on disk |
| **Context edit** | A `context_edit` entry replacing what the model sees of an earlier entry |
| **Eviction** | Replacing stale tool output with a stub |
| **Cache breakpoint** | A `CacheHint` marking where a provider may cache the prompt prefix |
| **Extension** | A compiled-in Go value that registers hooks |
| **Hook** | A seam in the loop: BeforeToolCall, AfterToolCall, TransformContext, SystemPrompt, PrepareRequest, FinishTurn, BeforeCompact, SessionEnd |
| **Approver** | The host's interface that answers an "ask" (TUI dialog, RPC client, terminal) |
| **Permission layer** | Hard deny → allow → credentials → mode |
| **Hard deny** | Commands refused in every mode |
| **Grant** | A session-scoped "allow always" rule |
| **Opaque** | A command that cannot be read (eval, `curl | sh`, `$cmd`); never allowed by a rule |
| **Decision layer** | Classifier-driven hooks (`permission`, `escalate`, `route`, `evict`, `compact`) |
| **Classifier / backend** | Answers closed questions with probabilities (System One, llama-server, Gemini, chat) |
| **Tier (classifier)** | A backend in an ordered list, with a confidence floor |
| **Floor** | Minimum confidence for a tier's answer to be used |
| **Shadow** | A hook mode that decides and records but never acts |
| **Risk tier** | `read`, `edit`, `exec`, `external`, `destructive` |
| **Model tier** | `small`, `mid`, `frontier` models in settings |
| **Escalation** | A sticky switch to the frontier tier after a failed check |
| **Route** | Sending one request to another tier's model |
| **Subagent** | A child agent with its own context that returns a report |
| **Skill** | An Agent Skills `SKILL.md` the model can read or you can invoke with `/skill:<name>` |
| **Contract** | The `contract` package and the documented event, RPC and session semantics |
| **pi** | `earendil-works/pi`, the TypeScript harness L.A.R.P. ports |
| **Bifrost** | The Go provider gateway used by `bifrostx` |

---

## 33. Documentation map

| File | Contents |
|---|---|
| [`README.md`](../README.md) | Overview and quick start |
| [`docs/ARCHITECTURE.md`](ARCHITECTURE.md) | Full architecture: goals, layout, contracts, data flow, loop, tools, testing, deps |
| [`docs/contracts.md`](contracts.md) | Every contract, who implements which side |
| [`docs/events.md`](events.md) | Every event type with verified JSON examples |
| [`docs/rpc.md`](rpc.md) | The JSON-lines RPC protocol |
| [`docs/extensions.md`](extensions.md) | Writing extensions |
| [`docs/permissions.md`](permissions.md) | Permission modes, rules, auto mode |
| [`docs/routing.md`](routing.md) | Model tiers, escalation, routing |
| [`docs/context.md`](context.md) | Cache breakpoints, eviction, decision compaction |
| [`docs/subagents.md`](subagents.md) | Subagents and background jobs |
| [`docs/perf.md`](perf.md) | Performance budgets and measurements |
| [`docs/internal/plan.md`](internal/plan.md) | The original port plan (PLAN.md) |
| [`docs/internal/SPRINT_PLAN.md`](internal/SPRINT_PLAN.md) | Sprints, ticket graph, policy, risks, progress log |
| [`docs/internal/tickets/`](internal/tickets/) | One file per ticket |
| [`DECISIONS.md`](../DECISIONS.md) | Every design decision |
| [`CHANGELOG.md`](../CHANGELOG.md) | Engine changes |
| [`CONTRACTS_CHANGELOG.md`](../CONTRACTS_CHANGELOG.md) | Contract changes |
| `core/internal/routeeval/README.md`, `REPORT.md`, `CONTEXT_REPORT.md` | Evals and results |
| `core/decide/testdata/{bakeoff,eval}/REPORT.md` | Auto-mode bake-off and gate |
| `scripts/pi-compat/README.md` | Running the pi compatibility check |
