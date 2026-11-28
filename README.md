<div align="center">

<a href="https://github.com/TangerineGlacier/larp">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset=".github/assets/banner-dark.svg">
    <source media="(prefers-color-scheme: light)" srcset=".github/assets/banner-light.svg">
    <img alt="LARP: a coding agent for your terminal" src=".github/assets/banner-dark.svg" width="860">
  </picture>
</a>

### A minimal, extensible coding agent for your terminal, written in Go on the [Charm](https://charm.sh) ecosystem.

<a href="https://github.com/TangerineGlacier/larp/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/TangerineGlacier/larp/ci.yml?branch=main&style=for-the-badge&label=CI&logo=githubactions&logoColor=CDD6F4&labelColor=1E1E2E&color=A6E3A1"></a>
<a href="core/go.mod"><img alt="Go version" src="https://img.shields.io/github/go-mod/go-version/TangerineGlacier/larp?filename=core%2Fgo.mod&style=for-the-badge&logo=go&logoColor=CDD6F4&labelColor=1E1E2E&color=74C7EC"></a>
<a href="https://charm.sh"><img alt="Built with Charm" src="https://img.shields.io/badge/built_with-Charm-F5C2E7?style=for-the-badge&labelColor=1E1E2E"></a>
<a href="https://github.com/catppuccin/catppuccin"><img alt="Catppuccin" src="https://img.shields.io/badge/theme-Catppuccin-CBA6F7?style=for-the-badge&labelColor=1E1E2E"></a>
<br>
<img alt="Platforms" src="https://img.shields.io/badge/linux_·_macOS_·_windows-B4BEFE?style=for-the-badge&label=runs%20on&labelColor=1E1E2E">
<a href="https://github.com/TangerineGlacier/larp/stargazers"><img alt="Stars" src="https://img.shields.io/github/stars/TangerineGlacier/larp?style=for-the-badge&logo=github&logoColor=CDD6F4&labelColor=1E1E2E&color=F9E2AF"></a>
<a href="https://github.com/TangerineGlacier/larp/commits/main"><img alt="Last commit" src="https://img.shields.io/github/last-commit/TangerineGlacier/larp?style=for-the-badge&labelColor=1E1E2E&color=FAB387"></a>

**[Install](#-install)** · **[Quick start](#-quick-start)** · **[TUI](#%EF%B8%8F-using-the-tui)** · **[Models](#-models)** · **[Permissions](#%EF%B8%8F-permissions)** · **[Config](#%EF%B8%8F-configuration)** · **[Docs](docs/DOCUMENTATION.md)**

</div>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/divider-dark.svg">
  <img alt="" src=".github/assets/divider-light.svg" width="100%">
</picture>

Give `larp` a task. It talks to a model, reads and edits your code, runs commands, and shows its work as it goes. Every
change it makes passes through a permission layer that asks you first, so it never does more than you allow.

## ✨ Features

<table>
<tr>
<td width="50%" valign="top">

### 💬 Interactive TUI or one-shot CLI
Chat in the terminal, or script it with `larp -p "fix the failing test"`.

</td>
<td width="50%" valign="top">

### 🔌 Bring any model
Anthropic, OpenAI, Google, OpenRouter, Groq, Mistral, xAI, DeepSeek and Cerebras, any OpenAI-compatible server, and
local models through llama.cpp, LM Studio and Ollama, found automatically with no setup.

</td>
</tr>
<tr>
<td valign="top">

### 🛡️ Safe by default
Reads run freely. Anything that changes something asks first. Destructive commands such as `rm -rf ~`, force pushes and
`git reset --hard` are refused in every mode.

</td>
<td valign="top">

### 🗂️ Sessions you can resume, fork, compact and export
Plain JSONL files that are compatible with [pi](https://github.com/earendil-works/pi).

</td>
</tr>
<tr>
<td valign="top">

### 🤖 Subagents, skills and `AGENTS.md`
Send research to child agents, load skills in the Agent Skills format, and give the agent project instructions.

</td>
<td valign="top">

### 🧭 Smart model routing (optional)
Small decision models can approve routine tool calls, move hard steps to a stronger model, and keep long sessions small.

</td>
</tr>
<tr>
<td colspan="2" valign="top">

### 🧩 Embeddable
Use it as a Go library, or drive it from any language over JSON lines (`larp-rpc`).

</td>
</tr>
</table>

## 📦 Install

Requires **Go 1.27.4 or newer**. With the default `GOTOOLCHAIN=auto`, an older Go downloads the right version for you.

```bash
git clone https://github.com/TangerineGlacier/larp
cd larp/core
go install ./cmd/larp ./cmd/larp-rpc
```

`ripgrep` and `fd` make search faster. If they're missing, larp downloads pinned, checksum-verified releases or falls back
to a built-in Go search.

## 🚀 Quick start

```bash
export ANTHROPIC_API_KEY=...        # or any supported provider's key

larp                                 # open the interactive TUI
larp -p "fix the failing test"       # run once and print the answer
larp -p --model sonnet:high "…"      # pick a model and thinking level
larp -p --mode json "…"              # every event as a JSON line
git diff | larp -p "review this"     # piped input joins the prompt
larp -c                              # continue the last session in this directory
larp --resume                        # choose a session of this directory to resume
larp --resume <id>                   # resume one by ID or .jsonl path
```

You can also store keys from inside the TUI with `/login <provider>`. They're saved in `~/.larp/auth.json` and take
precedence over environment variables.

### 🧪 Try it without an API key

```bash
cd core
go run ./examples/minimal                              # a scripted run against a mock model
go run ./cmd/larp -p --mock examples/scripts/hello.json "look around"
```

Or start a local model server (below) and pick it in `/model`.

## ⌨️ Using the TUI

| Key or command | What it does |
|---|---|
| enter | Send. While the agent is working, this steers it |
| ⌥enter | Queue a follow-up while the agent is working |
| shift+enter | New line |
| ↑ / ↓ | Recall earlier prompts |
| esc or ctrl+c | Stop the current run (ctrl+c twice quits) |
| ⇧tab | Cycle the permission mode: `ask` → `auto` → `off` |
| ctrl+t | Cycle the thinking level |
| ctrl+g | Write the prompt in `$EDITOR` |
| ctrl+y | Copy the last code block |
| `!command` | Run a shell command yourself (`!!command` keeps the output from the model) |
| `/model` | Pick or switch models |
| `/login`, `/logout` | Manage API keys |
| `/providers` | Add, edit or remove OpenAI-compatible providers |
| `/settings` | Change common settings and save them |
| `/larp` | Write the project's `AGENTS.md` |
| `/resume`, `/new`, `/fork`, `/name` | Manage sessions |
| `/compact`, `/export` | Shrink the context, export the session |
| `/permissions [ask\|auto\|off\|save]` | Set which tool calls ask first |
| `/thinking [level]` | Set the thinking level |
| `/help` | List everything |

`/` opens a completion menu. When the agent wants to change something, you see the command or diff. Press **y** to allow
it once, **a** to always allow it this session, or **n** to deny it, with an optional note to the model.

The TUI follows your terminal's background, with a Catppuccin Latte palette on light terminals. Set `LARP_THEME=light` or
`dark` to choose one. While it runs, logs go to `~/.larp/logs/larp.log` (`-v` for debug output), and warnings also show
in the status bar.

## 🧠 Models

### 🏠 Local models

Local models need no setup. Start llama.cpp (`llama serve -hf <model>`, or `llama-server`), LM Studio or Ollama, and its
models show up in `/model` as `llamacpp/…`, `lmstudio/…` and `ollama/…`, with no key needed. When larp starts, it asks each
server which models it serves and, for llama.cpp and LM Studio, the context size it runs at.

| Variable | Purpose |
|---|---|
| `LLAMACPP_HOST`, `LMSTUDIO_HOST`, `OLLAMA_HOST` | Point at another `host:port` |
| `LARP_NO_LOCAL_DISCOVERY=1` | Stop probing for local servers |

If a model reports no context window, larp compacts at `compaction.defaultContextWindow` (128k by default), so a long
session never grows without bound.

### 🔧 Custom providers

You can add any OpenAI-compatible server (a proxy, vLLM, LM Studio, a company gateway) from the TUI with `/providers`.
Enter its name, address and key (none for a local server), optionally a model, and options such as context window,
output limit, reasoning and images. If you leave the model empty, larp takes every model the server lists. The provider
appears in `/model` and `/login` at once. You can also edit providers by hand in `~/.larp/settings.json`:

```json
{"providers": {"lm-studio": {"baseUrl": "http://localhost:1234/v1", "keyless": true, "models": ["qwen3-coder-30b"]}}}
```

A provider that takes a key reads `apiKeyEnv` (default `LARP_<NAME>_API_KEY`) or the key `/login <name>` stores.

### 🎯 Choosing a model

`--model` takes `provider/id`, a bare id, or part of one (`sonnet`), with an optional `:thinking-level`. Without it, larp
uses the resumed session's model, then `settings.json`, then a default for the first provider with a key.

Model data (context windows, limits, prices) comes from [models.dev](https://models.dev). A snapshot is built in and
refreshed in the background at most every 8 hours. The request carries nothing about you. Set
`LARP_NO_MODELS_FETCH=1` to turn the refresh off, or `LARP_MODELS_URL` to use a mirror.

## 🛡️ Permissions

| Mode | Behaviour |
|---|---|
| 🟢 `ask` (default) | Reads and read-only commands run. Everything else asks |
| 🟡 `auto` | A classifier decides. Risky or uncertain calls still ask |
| 🔴 `off` | Nothing asks. Hard deny rules still apply |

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

## ⚙️ Configuration

Everything lives in `~/.larp`. Set `LARP_HOME` to use a different directory.

| File | Purpose |
|---|---|
| `settings.json` | Default model, providers, permissions, model tiers, compaction, prompt caching |
| `hooks.json` | Optional decision-model hooks (auto mode, routing, context management) |
| `auth.json` | Stored API keys |
| `AGENTS.md` | Instructions for every project |
| `skills/` | Your skills |
| `agents/` | Your subagent definitions |
| `sessions/` | Saved sessions |
| `logs/` | TUI logs |

In a project, `AGENTS.md` (or `CLAUDE.md`) files from the repository root down to your working directory are added to
the prompt. Skills in `.agents/skills` are picked up too, and `larp -p "/skill:<name> …"` runs one directly.

## 🧩 Embedding

From Go:

```go
a, _ := agent.New(agent.Options{Provider: provider, Tools: reg, Env: env, CWD: env.CWD(), Files: execenv.NewTracker()})
run, _ := a.PromptText(ctx, "Fix the failing test.")
for ev := range run.Events() { /* render */ }
res := run.Wait()
```

From any language, run `larp-rpc` and exchange JSON lines on stdin and stdout.

## 📚 Documentation

The full documentation, covering every command, setting, tool, event and API, is in
[`docs/DOCUMENTATION.md`](docs/DOCUMENTATION.md).

## 🤝 Contributing

```bash
make check    # format, lint, vet, build
make test     # go test -race ./...
```

CI runs on Linux, macOS and Windows.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/divider-dark.svg">
  <img alt="" src=".github/assets/divider-light.svg" width="100%">
</picture>

<div align="center">
<sub>Made with 🩷 in Go, <a href="https://charm.sh">Charm</a> and <a href="https://github.com/catppuccin/catppuccin">Catppuccin</a>.</sub>
</div>
