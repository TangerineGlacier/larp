# Subagents and background jobs

The `subagent` tool hands work to a **child agent** that has its own context and returns only its final report. Reading a
large codebase, chasing a bug or searching many files happens in the child's context, and the parent's grows by the
report. It follows pi's example extension (`packages/coding-agent/examples/extensions/subagent`): the tool name, its
arguments and its agent files are pi's, so a session or an agent file moves between pi and larp (D-100).

It is on in `larp` (print mode and the TUI). `larp-rpc` does not offer it yet (it needs TUI-012). Not built yet: a TUI view of a running child, git worktrees for children that write (they run alone instead), and decision hooks that choose the child's model or tools (the agent file or tier does).

## Calling it

One of three shapes per call:

| Shape | Arguments | Runs |
|---|---|---|
| One agent | `{"agent": "scout", "task": "…"}` | the agent named, `scout` when none is |
| Several | `{"tasks": [{"agent": "…", "task": "…"}, …]}` | up to 8, four at a time; reports come back in order |
| A chain | `{"chain": [{"agent": "…", "task": "… {previous} …"}, …]}` | in order; `{previous}` is replaced by the last report; it stops at the first failure |

A child **knows nothing of the conversation**, so a task must be complete: paths, constraints and what the report must
contain. The tool returns each report followed by a one-line note: `[scout: 7 tool calls, 18240 tokens, $0.0021, 6.4s]`.
Not supported: `cwd` (children run in the session's working directory; the arguments are accepted and refused).

## Agents

An agent is a Markdown file; its front matter says what it is and what it gets, and its body is its instructions:

```markdown
---
name: reviewer
description: Reviews a change for bugs and missing tests
tools: read, grep, find, ls, bash        # also [a, b] or a "- a" list; omit for every built-in tool
model: tier:mid                          # a model, or a tier from settings; omit for the parent's model
---
You review code. Read the diff and the code around it, run the tests, and report problems with file and line.
```

| Where | Which | Notes |
|---|---|---|
| built in | `scout`: read, grep, find, ls | read-only; the default agent |
| `$LARP_HOME/agents/*.md` | user agents | replace a built-in of the same name |
| `<project>/.larp/agents/*.md` | project agents | only with `"agentScope": "project"` or `"both"`, and **only after you approve**, once per session: they are prompts the repository controls |

A file that is not a usable agent (no `name` or `description`, an unknown tool) is skipped with a warning. The model is
told which agents exist in its system prompt. An agent whose `tools` name only read tools is **read-only**: read-only
calls run side by side, and anything that can write runs alone, so its questions arrive one at a time.

## Permissions

There is one approval system, the permission layer (`docs/permissions.md`), and it judges every call of every agent:

- A child runs under the **same layer** as its parent: the same mode (`ask`, `auto`, `off`), rules, hard deny rules and
  auto-mode classifier. The `subagent` call itself is not asked about, because each call the child makes is.
- Its questions reach **you through the parent's approval dialog**, titled `Subagent reviewer: Allow the write tool?`.
  In print mode, where no one can be asked, a child's questions are refused as the parent's are.
- The child starts with the parent's **"always allow" grants**. What you allow always in a child's dialog is the child's
  alone, and ends with it.
- The classifier is shown what **you** asked (the parent's recent messages), never the task text the parent's model wrote
  for the child, so a prompt injection cannot steer it.
- A child has only the built-in tools its agent names, and **never the `subagent` tool**: one level.

## Sessions and cost

Each child writes a session of its own, named `subagent: <agent>: <task>`, with the parent's session as its
`parentSession`. These are left out of `/resume` and of `larp -c`; open one by its file (`larp replay <file>`). The parent's
session records a `larp.subagent` entry for every child, with its session ID, outcome and usage, and **the child's cost is
part of the parent's session totals** (footer, `get_session_stats` once `larp-rpc` has the tool).

Children also get the decision layer and the prompt-cache breakpoints, so `evict`, `compact`, `escalate` and `route`
apply to them as to the parent (all shadow by default). A child's `model` can name a tier (`tier:small`) to run a cheap
model for searching.

## Background jobs

`bg_start`, `bg_output`, `bg_list` and `bg_kill` run shell commands in the background (a dev server, a watcher). The
model polls `bg_output` for what a job printed. Jobs belong to one agent and are killed when it closes: a session switch
starts with none. `bg_start` is analysed and judged **exactly as `bash` is**: the hard deny rules, allow rules (a rule
for `bash(npm run dev)` covers it) and the mode apply, and a question says "Run a shell command in the background?".
The other three only read or stop the agent's own jobs and are never asked about.

## Trying the approval dialog by hand

The tests prove that a child's question reaches the approver with the title `Subagent <name>:`; this checks the TUI draws it.

1. Make an agent that may write. In `$LARP_HOME/agents/writer.md` (default `~/.larp/agents`):

   ```markdown
   ---
   name: writer
   description: Writes one small file when asked
   tools: read, write
   ---
   You create the file the task names with exactly the content the task gives, then report the path.
   ```

2. In an empty scratch directory, start `larp` (the TUI) in the default `ask` mode (`/permissions ask` if unsure) on a model
   with a key.
3. Ask: `Use the subagent tool with agent "writer" to create hello.txt containing "hi".`
4. Expected: the approval dialog opens with the title `Subagent writer: …` and the `write` call's content. Answer **n**
   first: the child reports that the write was refused and `hello.txt` does not exist. Ask again and answer **y**: the file
   exists. Answer **a** on a third run and check that the grant does not carry to the parent: the parent's own `write` still asks.
5. Also check that the parent's own write (no subagent) shows the plain title, and that `scout` (read-only) never asks.
