import Link from "next/link";
import type { Metadata } from "next";
import { ArrowRightIcon, LightningIcon, ShieldCheckIcon, TerminalWindowIcon, PlugIcon } from "@phosphor-icons/react/dist/ssr";
import { GROUPS, getIntro, getSections, renderMarkdown } from "@/lib/docs";
import { Reveal } from "@/components/site/Reveal";

export const metadata: Metadata = {
  title: "Documentation",
  description: "The complete reference for L.A.R.P.: install, the larp command line, the TUI, models, configuration, permissions, the decision layer, RPC and the Go API.",
  alternates: { canonical: "/docs" },
};

const START = [
  { slug: "quick-start", icon: LightningIcon, title: "Install and quick start", body: "Build both binaries and run your first task, with a hosted or a local model." },
  { slug: "tui", icon: TerminalWindowIcon, title: "The interactive TUI", body: "Slash commands, keys, the approval dialog and running commands yourself." },
  { slug: "permissions", icon: ShieldCheckIcon, title: "Permissions", body: "Modes, hard deny, rules and what allow always really grants." },
  { slug: "rpc", icon: PlugIcon, title: "JSON lines RPC", body: "Drive the engine from any language over stdin and stdout." },
];

export default async function DocsIndex() {
  "use cache";
  const sections = getSections();
  const { html } = await renderMarkdown(getIntro(), "/docs");
  return (
    <article className="max-w-3xl">
      <p className="font-mono caption-4 uppercase tracking-widest text-sunset">Documentation</p>
      <h1 className="mt-4 text-hero heading-3 md:heading-2">L.A.R.P. documentation</h1>
      <div className="doc mt-8" dangerouslySetInnerHTML={{ __html: html }} />

      <h2 className="mt-16 heading-5 text-fg">Start here</h2>
      <div className="mt-6 grid gap-4 sm:grid-cols-2">
        {START.map((s, i) => (
          <Reveal key={s.slug} delay={i * 60}>
            <Link
              href={`/docs/${s.slug}`}
              className="group flex h-full flex-col rounded-2xl border border-line bg-surface-2 p-6 transition-[border-color,transform] duration-500 ease-larp hover:-translate-y-1 hover:border-line-strong"
            >
              <s.icon className="size-6 text-sunset" />
              <span className="mt-4 title-2 text-fg">{s.title}</span>
              <span className="mt-1 flex-1 body-6 text-fg-muted">{s.body}</span>
              <ArrowRightIcon className="mt-4 size-4 text-fg-subtle transition-[transform,color] duration-300 ease-larp group-hover:translate-x-1 group-hover:text-sunset" />
            </Link>
          </Reveal>
        ))}
      </div>

      <h2 className="mt-16 heading-5 text-fg">Every section</h2>
      <div className="mt-6 space-y-8">
        {GROUPS.map((g) => (
          <div key={g.name}>
            <p className="caption-3 uppercase tracking-widest text-fg-subtle">{g.name}</p>
            <ul className="mt-2 divide-y divide-line rounded-2xl border border-line">
              {sections
                .filter((s) => g.sections.includes(s.number))
                .map((s) => (
                  <li key={s.slug}>
                    <Link
                      href={`/docs/${s.slug}`}
                      className="group flex items-baseline gap-4 px-4 py-3 transition-colors duration-300 ease-larp first:rounded-t-2xl last:rounded-b-2xl hover:bg-surface-2"
                    >
                      <span className="w-6 shrink-0 font-mono caption-5 text-fg-subtle">{s.number}</span>
                      <span className="min-w-0 flex-1">
                        <span className="block title-4 text-fg">{s.title}</span>
                        {s.summary && <span className="mt-1 block truncate caption-2 text-fg-subtle">{s.summary}</span>}
                      </span>
                      <ArrowRightIcon className="size-4 shrink-0 self-center text-fg-subtle transition-transform duration-300 ease-larp group-hover:translate-x-1" />
                    </Link>
                  </li>
                ))}
            </ul>
          </div>
        ))}
      </div>
    </article>
  );
}
