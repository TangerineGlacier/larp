import { Reveal } from "../site/Reveal";

const hosted = ["Anthropic", "OpenAI", "Google", "OpenRouter", "Groq", "Mistral", "xAI", "DeepSeek", "Cerebras"];
const local = ["Ollama", "llama.cpp", "LM Studio"];

export function Providers() {
  return (
    <section aria-labelledby="providers-title" className="border-y border-line bg-ink px-4 py-12 md:px-6">
      <div className="mx-auto max-w-6xl">
        <h2 id="providers-title" className="text-center caption-1 text-fg-subtle">
          Works with nine hosted providers, three local servers with no setup, and any OpenAI compatible endpoint
        </h2>
        <ul className="mt-8 flex flex-wrap items-center justify-center gap-x-8 gap-y-4">
          {hosted.map((p, i) => (
            <Reveal as="li" key={p} delay={i * 40}>
              <span className="title-2 text-fg-subtle transition-colors duration-300 ease-larp hover:text-fg">{p}</span>
            </Reveal>
          ))}
          {local.map((p, i) => (
            <Reveal as="li" key={p} delay={(hosted.length + i) * 40}>
              <span className="flex items-center gap-2 title-2 text-fg-subtle transition-colors duration-300 ease-larp hover:text-fg">
                {p}
                <span className="rounded-sm bg-mint/10 px-1 caption-3 text-mint">local</span>
              </span>
            </Reveal>
          ))}
        </ul>
      </div>
    </section>
  );
}
