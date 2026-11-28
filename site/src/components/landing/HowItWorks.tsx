import { CopyButton } from "../site/CopyButton";
import { Reveal } from "../site/Reveal";
import { SectionHeader } from "./SectionHeader";

const steps = [
  {
    n: "01",
    title: "Build the two binaries",
    body: "Go 1.27.4 or newer. With GOTOOLCHAIN=auto an older Go downloads the right version for you. ripgrep and fd are optional; pinned, checksum verified releases are fetched on demand.",
    code: "git clone https://github.com/TangerineGlacier/larp\ncd larp/core\ngo build ./cmd/larp ./cmd/larp-rpc",
  },
  {
    n: "02",
    title: "Pick a model, or none at all",
    body: "Export a provider key, store one with /login, or start llama.cpp, LM Studio or Ollama and pick it in /model. No key at all? A local model works with no setup.",
    code: "export ANTHROPIC_API_KEY=...\nlarp                # the interactive TUI\n/model ollama/qwen3-coder",
  },
  {
    n: "03",
    title: "Give it a task",
    body: "Run the TUI, or print mode for scripts and CI. Piped input joins the first message, and -c continues the latest session in this directory.",
    code: 'larp -p "fix the failing test"\ngit diff | larp -p "review this diff"\nlarp -c -p "now update the docs"',
  },
];

export function HowItWorks() {
  return (
    <section id="how" aria-labelledby="how-title" className="border-y border-line bg-ink px-4 py-24 md:px-6 md:py-32">
      <div className="mx-auto max-w-6xl">
        <SectionHeader
          id="how-title"
          eyebrow="How it works"
          title={
            <>
              From clone to first fix
              <br />
              in three steps
            </>
          }
        />
        <ol className="mt-16 grid gap-4 lg:grid-cols-3">
          {steps.map((s, i) => (
            <Reveal as="li" key={s.n} delay={i * 100} className="relative flex flex-col rounded-2xl border border-line bg-surface-2 p-6">
              <span className="font-mono caption-4 text-sunset">{s.n}</span>
              <h3 className="mt-4 heading-6 text-fg">{s.title}</h3>
              <p className="mt-2 flex-1 body-6 text-fg-muted">{s.body}</p>
              <div className="relative mt-6 rounded-lg border border-line bg-ink">
                <pre className="overflow-x-auto p-4 pr-12 font-mono caption-5 leading-5 text-fg-muted">
                  {s.code.split("\n").map((line) => (
                    <span key={line} className="block">
                      <span className="select-none text-fg-subtle">$ </span>
                      {line.split("#")[0]}
                      {line.includes("#") && <span className="text-fg-subtle">#{line.split("#")[1]}</span>}
                    </span>
                  ))}
                </pre>
                <CopyButton text={s.code.replace(/\s+#.*$/gm, "")} className="absolute top-2 right-2" />
              </div>
              {i < steps.length - 1 && (
                <span aria-hidden="true" className="absolute top-1/2 -right-3 z-10 hidden size-6 -translate-y-1/2 place-items-center rounded-full border border-line bg-ink font-mono caption-5 text-fg-subtle lg:grid">
                  →
                </span>
              )}
            </Reveal>
          ))}
        </ol>
      </div>
    </section>
  );
}
