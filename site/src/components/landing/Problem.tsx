import { EyeIcon, ListChecksIcon, PlugsConnectedIcon } from "@phosphor-icons/react/dist/ssr";
import { Reveal } from "../site/Reveal";
import { SectionHeader } from "./SectionHeader";
import { EventStream } from "./EventStream";

const points = [
  {
    icon: EyeIcon,
    title: "Every step is an event",
    body: "Text, thinking, tool calls, approvals, decisions and usage all arrive as typed, JSON safe events with a strictly increasing seq.",
  },
  {
    icon: ListChecksIcon,
    title: "Ordering you can test",
    body: "One agent_start first, one agent_end last, every turn_start matched. larptest.CheckEventOrder holds the engine to it.",
  },
  {
    icon: PlugsConnectedIcon,
    title: "One stream, every surface",
    body: "The TUI, a web UI over RPC, benchmarks and your extensions all read the same stream. Nobody gets a private API.",
  },
];

export function Problem() {
  return (
    <section aria-labelledby="problem-title" className="px-4 py-24 md:px-6 md:py-32">
      <div className="mx-auto grid max-w-6xl items-center gap-12 lg:grid-cols-2 lg:gap-16">
        <div>
          <SectionHeader
            id="problem-title"
            eyebrow="The problem"
            title={
              <>
                An agent you can&apos;t watch
                <br />
                is an agent you can&apos;t trust
              </>
            }
            body="Most coding agents hide the loop. You see a spinner, then a diff. L.A.R.P. puts the whole run on one stream, so you can render it, replay it and assert on it."
          />
          <ul className="mt-12 space-y-8">
            {points.map((p, i) => (
              <Reveal as="li" key={p.title} delay={i * 80} className="flex gap-4">
                <span className="grid size-10 shrink-0 place-items-center rounded-lg border border-line bg-surface-2">
                  <p.icon className="size-5 text-sunset" />
                </span>
                <div>
                  <h3 className="title-3 text-fg">{p.title}</h3>
                  <p className="mt-1 body-6 text-fg-muted">{p.body}</p>
                </div>
              </Reveal>
            ))}
          </ul>
        </div>
        <Reveal delay={120}>
          <EventStream />
        </Reveal>
      </div>
    </section>
  );
}
