export const FAQ = [
  {
    q: "Do I need an API key to try it?",
    a: "No. The demos replay a scripted model with larptest.MockProvider, and larp -p --mock runs the CLI against a script. For a real model without a key, start llama.cpp, LM Studio or Ollama and pick it in /model. larp finds local servers on its own.",
  },
  {
    q: "Which models and providers does it support?",
    a: "Anthropic, OpenAI, Google, OpenRouter, Groq, Mistral, xAI, DeepSeek and Cerebras through Bifrost, plus llama.cpp, LM Studio and Ollama with no setup. Any OpenAI compatible server, such as vLLM or a company gateway, can be added in the TUI with /providers.",
  },
  {
    q: "Is the permission layer a sandbox?",
    a: "No. An allowed call runs with your privileges. The layer parses every bash command, refuses a hard deny list in every mode and asks before credentials are touched, but for untrusted code you should run the tools in the Docker ExecEnv.",
  },
  {
    q: "What does auto mode let through?",
    a: "Calls no rule settles go to a classifier that assigns a risk tier. Read, edit and exec are allowed by default; external and destructive ask. A classifier that is down, slow or unsure asks instead of allowing, and it never sees the model's own text or tool output, so a prompt injection cannot steer it.",
  },
  {
    q: "Can I run it in CI or a script?",
    a: "Yes. larp -p runs non interactively and exits, and --mode json prints every event as a JSON line. In print mode nobody can answer a question, so calls that would ask are refused unless you pass --approve-tty, add allow rules, or use --permission-mode off in a sandbox.",
  },
  {
    q: "How do I build my own UI on top of it?",
    a: "Run larp-rpc and speak JSON lines over stdin and stdout from any language. Commands follow pi's shape, events are larp's flat stream, and core/rpc/testdata/conformance is a language neutral test suite for your client.",
  },
  {
    q: "How do extensions work?",
    a: "Extensions are compiled in Go values with typed hooks such as BeforeToolCall, PrepareRequest and FinishTurn, because Go has no safe dynamic loading. A hook that fails falls back to a safe outcome; a failing BeforeToolCall blocks the call.",
  },
  {
    q: "Does it work with pi sessions?",
    a: "larp reads and writes pi's session format v3. A CI job opens larp's sessions with pi's own SessionManager, pinned to a pi commit. pi's RPC clients do not fully work against larp-rpc, because the events differ.",
  },
  {
    q: "Which platforms are supported?",
    a: "Linux, macOS and Windows, all tested in CI with the race detector. On Windows, process trees are killed through Job Objects, and atomic writes retry a bounded number of times.",
  },
  {
    q: "Can I sign in with a Claude or ChatGPT subscription?",
    a: "No. OAuth subscription logins are not planned, because Anthropic does not allow third party tools to use subscription credentials. Use an API key or a local model.",
  },
];
