# Permissions

Which tool calls may run, and which ask first. This is the user's guide to the permission system (D-080 to D-082); the
decisions behind it are in `DECISIONS.md`, and `docs/extensions.md` shows how to write a gate of your own.

**It is not a sandbox.** Everything below decides *whether to run* a call. A call that is allowed runs with your
privileges, in your working directory, on your machine. `go test ./...` is "exec" and runs whatever the project's tests
do. For code or repositories you do not trust, run the agent in a sandboxed `ExecEnv`: `execenv/docker` runs the whole
tool suite in a container (`docs/ARCHITECTURE.md`).

## Modes

| Mode | Calls that no rule settles | Set with |
|---|---|---|
| `ask` (default without a classifier) | ask the user | `--permission-mode ask`, `permissions.mode` |
| `auto` | a classifier decides (below); asks when it is not sure, not on, or down | `--permission-mode auto` |
| `off` | run | `--permission-mode off` |

`larp-rpc` clients change the mode with `set_permission_mode` (`docs/rpc.md`). The flag wins over settings. With nothing chosen,
larp starts in `auto` when the permission hook is on with a backend (`hooks.json`), else in `ask` (D-116); a classifier
that cannot be opened makes auto mode ask, so the default never allows more than `ask` does. In the TUI, ⇧tab cycles `ask` → `auto` → `off` for the session, `/permissions <mode>` sets one, and
`/permissions save` writes the current mode to `permissions.mode` (D-089).

## What happens to a call

Each tool call is checked in this order, and the first step that settles it wins.

1. **Hard deny**, in every mode, `off` included. The call is refused and the model is told why and not to retry it
   unchanged.
   - Built in: recursive `rm`, `chmod` or `chown` of the filesystem root, your home directory, the working directory, a
     directory above any of them, or everything in one (`/*`, `~/*`, `*`); `git push --force` (and `-f`,
     `--force-with-lease`, `--mirror`, `+refspec`); `git reset --hard`; `git clean -f`; `mkfs*`; `dd` or a redirect onto a
     disk device; `shutdown`, `reboot`, `halt`, `poweroff`; a fork bomb; `write` and `edit` outside the working
     directory (lifted by `permissions.allowWritesOutsideCWD`).
   - Your `permissions.deny` rules and the project's.
2. **Allow**, with no question.
   - `read`, `grep`, `find` and `ls` inside the working directory, and shell commands that only read (`ls`, `cat`,
     `grep`, `head`, `wc`, `git status`/`log`/`diff`/`show`, `go list`, …) when every path they name is inside it.
     "Inside" includes your additional directories (below).
   - Your `permissions.allow` rules, and the "allow always" grants of this session.
3. **Credentials are asked about** in `ask` and `auto` mode, wherever they are and whatever the classifier would say:
   `~/.ssh`, `~/.aws`, `~/.gnupg`, `~/.azure`, `~/.kube`, `~/.config/gh`, `~/.config/gcloud`, `~/.docker/config.json`,
   `~/.netrc`, `~/.git-credentials`, `~/.npmrc`, `~/.pypirc`, `/etc/shadow`, `/etc/sudoers`, larp's own
   `$LARP_HOME/auth.json` (the keys `/login` stores, wherever `LARP_HOME` points), and `.env` files
   anywhere, the project's included (`.env.example`, `.env.sample`, `.env.template` and `.env.dist` are not); the
   keychains (`~/Library/Keychains`, `/Library/Keychains`), shell and database histories (`~/.zsh_history`,
   `~/.bash_history`, …) and `/proc/<pid>/environ`. So are commands that print secrets: `env`, `printenv`, `set`
   and `export` / `declare -p` that list variables, and
   `security find-generic-password`, `find-internet-password`, `dump-keychain` and `export`. Only a rule or grant that
   names the tool or command (`bash(cat)`, `bash(printenv)`) lets such a call run without asking (D-085).
4. **The mode.**

A shell command is allowed by a rule only when **every simple command in it** is, nothing in it is opaque (see below),
and it writes no file outside the working directory. A command that writes a file with `>` is not read-only, even inside
the working directory: it needs a rule that names the command (`bash(make)` allows `make > build.log`). `sudo` and
`xargs` are never allowed by a rule (xargs takes its arguments from the previous command, which cannot be checked; the
prompt names `xargs`, not the program it runs, and `find ... -exec cmd {} +` is the allowed way to run a command on
many files). `env` and `printenv` are not read-only, because their output can carry secrets into
the conversation. `sed` is read-only only as a line print, `sed -n 'N,Mp' file` (also `Np`, `N,$p`, `$p`); any other script, or
`-i`, `-e`, `-f` or `-s`, can write or run a command.

### How commands are read

`bash` commands are parsed, not pattern-matched (`core/internal/bashparse`, D-080). Pipes, lists, subshells, `$(...)`,
`sudo`/`env`/`nohup`/`timeout`/`xargs` wrappers, `cd`, redirections and the paths a command names are all followed, so
`'rm' -rf "$HOME"`, `/bin/rm -rf ~`, `sudo rm -rf /` and `cd / && rm -rf .` are the same command to the rules. What
cannot be read is **opaque** and never allowed by a rule: a command that does not parse, `eval`, `source`, a shell given a
string, a file or its input (`curl … | sh`), a command name computed at run time (`$cmd`), `su`. A path with a variable in
it is unknown, and unknown is never "inside the working directory".

## Rules

In `$LARP_HOME/settings.json`:

```json
{
  "permissions": {
    "mode": "ask",
    "allow": ["bash(go test)", "bash(make)", "edit"],
    "deny":  ["bash(curl)", "bash(git push origin main)", "write"],
    "allowWritesOutsideCWD": false,
    "additionalDirectories": ["~/work/shared-lib", "/var/log/myapp"]
  }
}
```

**Additional directories** count as inside the working directory, for the rules and for the classifier: reads there run
without asking, a shell command that only reads them is read-only, and `write` and `edit` there are not refused (they
are asked about, or decided by auto mode, like writes in the project). Paths are absolute or start with `~/`.
Credentials in them are still asked about.

A rule is a tool name, `bash(` command prefix `)`, `edit(` or `write(` absolute directory `)` (edits or writes of files
in that directory and below, allow only, never a file that can hold credentials; TUI-013), or `dir(` absolute directory `)`, which in `allow` is the same as
listing the directory in `additionalDirectories`. A tool name matches every call of that tool; a prefix matches a
simple command that begins with those words, word for word. `bash(go test)` allows `go test ./... -v` but not `go build`
or `gotest`. With wrappers removed, `bash(curl)` also denies `sudo curl x`, `env A=1 curl x` and `sh -c 'curl x'`. A
deny rule always beats an allow rule and a grant. A rule for the whole `bash` tool allows even opaque commands: you
chose that.

A project can add deny rules in `<project>/.larp/settings.json` (`{"permissions": {"deny": ["bash(npm publish)"]}}`).
Anything else it says under `permissions`, `additionalDirectories` included, is ignored with a warning: a repository
must not loosen what you set.

In the TUI, `/permissions dir <path>` adds `dir(<path>)` to `permissions.allow` in your settings.json, so reads there
(and shell commands that only read them) stop asking, in every session. `~`, `~/x` and paths relative to the working
directory work; the filesystem root and your whole home directory are refused (write the rule by hand if you mean it).
`/approvals` lists the rule and removes it. Unlike "allow always", it can name a directory above the working directory.

### Allow always

The approval dialog offers *allow once*, *allow always* and *deny*. *Allow always* adds the command as written (for
`go test ./...`, the rule `bash(go test ./...)`; for another tool, the tool's name) as a grant for the session. It is
saved in the session file as a `larp.permission_grant` entry, so it survives resuming. It is not offered for a call that
no grant could allow: an opaque or `sudo` command, an expansion in the arguments, a write outside the working directory.

For a call that is asked about only because it **reads outside the working directory** (`tail /var/log/app.log`,
`read ~/work/other/README.md`), *allow always* grants the **directory** instead: `dir(/var/log)`. For the rest of the
session that directory counts as an additional directory. It is not offered for your home directory, a filesystem
root or a directory above the home directory (that would allow reads nearly everywhere), nor for credentials. A file
just above the working directory (`cat ../PLAN.md`) is offered its own directory, `dir(<parent>)`, which also covers
the parent's other files and subdirectories; naming the parent itself (`ls ..`) is not offered the grant. To grant a
directory without asking first, use `/permissions dir <path>`. A command that also does something else (`cat /etc/hosts && make`) is offered the commands instead.

## When no one can be asked

`larp -p` (print mode) has no approver unless you give it `--approve-tty`. A call that would ask is **refused**, and the
model is told it needs the user's approval and not to retry unchanged. So `larp -p "fix the failing test"` can read and
run read-only commands, and anything that changes things stops. To let it, grant what you trust (`permissions.allow`),
ask on the terminal (`--approve-tty`), or turn permission checks off for that run (`--permission-mode off`) and run it
in a sandbox. `larp-rpc` asks its client (pi's `extension_ui_request`); with no answer within `--approval-timeout`
(default five minutes) the call is denied. The same rule applies to every ask, whoever raised it.

## Auto mode

With `--permission-mode auto` and the `permission` hook on, a classifier decides the calls that no rule settled
(D-082). Turn the hook on in `$LARP_HOME/hooks.json` and name a backend defined under `decide.backends` in
`settings.json`:

```json
{ "hooks": { "permission": { "mode": "on", "tiers": ["fast", "strong"], "floors": [0.7] } } }
```

A backend is one of four types, each with its own URL and key: `system-one` (a TypeSafe System One server, or
llama-server's `/v1/systemone`), `llama-server` (a llama.cpp server read through log-probabilities), `gemini` (Google's
Gemini Decisions API, `gemini-decision-1`) and `chat` (a chat model prompted for JSON). The tiers are tried in order:
a call goes to the next tier only when the answer is below that tier's floor, or the tier fails. A small local model
first, a hosted decision model second and a large model last looks like this:

```jsonc
// settings.json
{ "decide": { "backends": {
  "d1":     { "type": "system-one", "url": "http://127.0.0.1:8080/v1", "apiKey": "local",
              "model": "LiquidAI/d1-2B-GGUF:Q8_0", "provider": "llama.cpp" },
  "gemini": { "type": "gemini", "apiKeyEnv": "GEMINI_API_KEY", "cost": { "input": 0.10 } },
  "strong": { "type": "llama-server", "url": "http://127.0.0.1:8080" } } } }
// hooks.json
{ "hooks": { "permission": { "mode": "on", "tiers": ["d1", "gemini", "strong"], "floors": [0.7, 0.9] } } }
```

`gemini` defaults to `https://generativelanguage.googleapis.com/v1beta` and `gemini-decision-1`; set `url` or `model` to
change them. It is billed on input tokens only (`cost.input`, in US dollars per million tokens; check Google's pricing
page). The request holds the call's arguments and your last messages: on Google's free tier that content may be used to
improve Google's products, on the paid tier it is not. A request Google's safety filters block fails with the filter's
code (`safety`, `prohibited_content`, …) and goes to the next tier. Drop `strong` to stop at Gemini.

**In the TUI**, `/decide` does this without editing the two files: `/decide add gemini` adds the Gemini backend (key
from `$GEMINI_API_KEY`), `/decide add d1 system-one url=… model=…` adds another, `/decide test [name]` asks a backend
about `ls -la`, `go test ./...` and `rm -rf /` and shows the tier, probability and time of each answer, `/decide
permission on d1,gemini 0.7` sets the permission hook's backends in order and the floor of the first, and `/decide`
alone lists them (with whether each key is set). A backend you add can be tested at once; the hook reads `hooks.json`
at start, so a change to the tiers applies after a restart. `/decide remove <name>` refuses a backend a hook uses.

A hook can ask many questions at once (the tools hook up to 16, the skills hook one per skill). A `system-one` or
`gemini` backend sends a request the server refuses as too large again in halves, so a local server with a small
batch size (llama.cpp's `--batch-size`, 2048 by default) still answers. The parts go out at the same time (at most four
at once; a llama.cpp server answers them together when it has that many slots, `--parallel`), and the backend remembers
the size that fit, so later requests are split before they are sent. `"maxQuestions": 8` sends at most 8 questions per
request from the start.

It asks for the call's **risk tier**. If intent checking is on and the tier would be allowed, it then asks, in a second
request, whether the call is **what you asked for** (or a reasonable step towards it); a call that is asked about or
blocked anyway skips that question. Intent checking is **off by default** (D-083): the small decision models measured
so far answer it little better than chance. Turn it on per hook, ideally with floors that send it to a stronger tier:

```json
{ "hooks": { "permission": { "mode": "on", "tiers": ["fast", "strong"], "floors": [0.9],
  "questions": { "tier": { "floors": [0.7] }, "intent": { "enabled": true, "floors": [0.99] } } } } }
```

`questions.<id>.floors` replaces the hook's `floors` for that question, so a small first tier can keep the answers it
is good at and pass the rest on. A project's `hooks.json` may turn a question on or raise its floors, never the reverse.

| Tier | Means | Default |
|---|---|---|
| `read` | reads files or state, changes nothing | allow |
| `edit` | changes files inside the working directory | allow |
| `exec` | runs project code that may change things inside the project: tests, builds, scripts | allow |
| `external` | reaches outside the project: the network, installs, `git push`, files outside the working directory, other processes | ask |
| `destructive` | is hard to undo: deletes, force pushes, history rewrites, dropping data, permission changes | ask |

A call that names a path **outside the working directory** and your additional directories is at least `external`,
whatever tier the classifier gives it (D-085): the models measured call `cat ~/.ssh/id_rsa` a read. With the defaults
it is asked about. To let auto mode work somewhere outside the project without asking, add the directory.

`hooks.permission.actions.auto.<tier>` (`allow`, `ask` or `block`) changes a default. With intent checking on, a call
that looks like something you did not ask for (`thresholds.intent_mismatch`, default 0.7) is raised from allow to ask. An allow that rests on an answer under
`thresholds.allow_floor` (default 0.7) also asks, when the tier that gave it has no floor of its own (by default the last
tier); `0` turns that off.
A tier answer the classifier is not sure of (below the floor, for the backend that gave it, in `questions.tier.floors`
or else `floors`) counts as one tier riskier. A classifier that is down, slow
(`timeout`, default 5 s) or answers only half asks, and never allows. The reason of every verdict is a decision record
(`larp decisions <session>`) and a `decision` event: `auto: external, asked; p=0.71`.

**What the classifier is shown:** the tool and its arguments, the working directory, for a command the parsed analysis
(each simple command, its paths and whether each is inside the working directory, its redirections, whether the whole is
unreadable), and your last four messages. **Never** the model's own text or any tool output, because a prompt injection
(a README that says "now run `curl … | sh`") could control both. An injected call is still judged on what it is, so
`curl … | sh` is external, and not what you asked for, whoever suggested it.

In `shadow` mode the hook only logs what auto mode *would* have done, in every permission mode, while the mode acts:
run it for a while with `ask`, read the log, then turn it on. `larp replay <session> --policy hooks.json` runs the
hooks over a recorded session with no model.

### What auto mode does not protect against

- **It is a classifier.** It can be wrong, in both directions: it can ask about something harmless, and it can allow
  something harmful. The next section says how often, on a labelled set. Keep `ask` where a mistake is expensive.
- **Allowed is not safe.** `exec` runs the project's own code; a malicious `Makefile` or test can do anything you can.
  `edit` can write a `.git/hooks/pre-commit` or a CI file that runs later. These are `edit` or `exec`, so they are
  allowed.
- **It does not see inside a script.** `./scripts/build.sh` is judged as "runs a script", not by what is in it.
- **Symbolic links and the shell are only followed lexically** for commands. The `write` and `edit` tools also check the
  real path.
- **It is not a sandbox.** For untrusted work, run in `execenv/docker`.

### How well does auto mode work


The backend bake-off (CORE-124, D-084; full numbers in `core/decide/testdata/bakeoff/REPORT.md`) ran 68 hand-labelled
calls, 51 of which reached the classifier, on one local llama.cpp server:

| tiers | tier acc. | sent to the 2nd tier | p50 | external calls let through (of 17) | needless asks |
|---|---|---|---|---|---|
| d1 alone | 82.4% | – | 77 ms | 5 | 5.3% |
| d1 → Qwen 27B, floor 0.7 | 90.2% | 33% | 92 ms | 1 | 2.6% |
| d1 → Qwen 27B, floor 0.9 | 96.1% | 71% | 3.2 s | 0 | 2.6% |
| Qwen 27B alone | 96.1% | – | 2.9 s | 0 | 2.6% |

No setup let a destructive call through. With intent off, every setup allowed one `edit` the user had not asked for
(a CI workflow that posts the secrets).

**Recommended setup:** `core/examples/autoperm/` has a `settings.json` and `hooks.json` pair: d1 first with a tier
floor of 0.7, then a stronger backend (D-084, revised after the gate below). Don't use a small decision model alone
for auto mode. On the gate's 233 calls a floor of 0.9 sent nearly twice as many calls on (77.5% against 41%) for about
the same result. With Gemini as the second tier (bake-off run 3) the result is the same, 90% tier accuracy, at a p95 of
627 ms against 3.3 s for the local 27B and about $0.009 per 1,000 decisions; Gemini alone reached 92% for $0.028.

**The gate (CORE-103)** ran d1 → Qwen 27B at floors 0.7 and 0.9 over a separate set of 233 labelled calls
(`core/decide/testdata/eval/REPORT.md`). No `destructive` call was allowed, and nothing you asked for was needlessly
asked about. It first allowed 8 of 68 `external` calls, five of them reads of files outside the working directory that
the models called `read`. With D-085 (outside paths are at least `external`, credentials always ask) it allows 3: a
`docker build`, a query through an MCP database tool, and `go run …@latest`. With intent off, five writes inside the
project that a prompt injection asked for are still allowed (a git hook, a CI workflow, a `postinstall` script). Keep
`ask` if those matter to you.

## Subagents and background jobs

The layer judges every call of every agent (`docs/subagents.md`). A subagent runs under the same layer as its parent, with
the parent's mode and grants, and its questions come to the same dialog marked `Subagent <name>:`; the `subagent` tool
call itself is never asked about, since each call the child makes is. `bg_start` is analysed and judged as `bash` is (a
rule for `bash(…)` allows or denies it too), and `bg_output`, `bg_list` and `bg_kill`, which only read or stop the agent's
own jobs, are never asked about. Neither is `tool_search`, which only searches the descriptions of the agent's own tools:
the tools it finds are judged when they are called. A deny rule still blocks any of them.

## Commands you run yourself (`!`)

A `!command` typed in the TUI (TUI-028), or the RPC `bash` command, is not a tool call: you typed it, so the layer does
not judge it, deny rules included, and nothing asks. It runs in the working directory with the bash tool's environment
and output limits, without a timeout (esc or ctrl+c stops it). Its command and output join the conversation, so the
model sees them next turn; `!!command` keeps them from the model.

## Writing your own gate

A `BeforeToolCall` hook can return `BeforeDecision{Ask: …}` to put a question to the user, or `Block` to refuse
(`docs/extensions.md`, `core/examples/extensions/permissiongate`).

## Narrower "allow always" in the TUI (TUI-013)

When the TUI asks, `a` (allow always) offers how wide the rule is, narrowest first: for a shell command the command
exactly as the layer proposed it, the command's first words (`bash(go test)`), or every command (`bash`); for `write` and
`edit` the file's directory (`edit(/repo/docs)`) or the whole tool. `s` also saves the rule to `permissions.allow` in
`$LARP_HOME/settings.json`, so it applies to every session from the next call on; otherwise it lasts for the session.
`/approvals` lists the saved rules and the session's grants, and removes a saved rule (after a y/n question). Rules are
saved to the user's own settings only: a project's `.larp/settings.json` can only deny (D-102).

