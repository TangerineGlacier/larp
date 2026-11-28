import Link from "next/link";
import {
  ArrowRightIcon,
  BrainIcon,
  CubeIcon,
  GitForkIcon,
  ShieldCheckIcon,
  StackIcon,
  TreeStructureIcon,
  UsersThreeIcon,
} from "@phosphor-icons/react/dist/ssr";
import type { Icon } from "@phosphor-icons/react";
import { Reveal } from "../site/Reveal";
import { SectionHeader } from "./SectionHeader";
import {
  ContextVisual,
  DecisionVisual,
  ExecEnvVisual,
  PermissionsVisual,
  RoutingVisual,
  SessionsVisual,
  SubagentsVisual,
} from "./visuals";

type Card = {
  icon: Icon;
  title: string;
  body: string;
  href: string;
  visual: React.ReactNode;
  span?: string;
};

const cards: Card[] = [
  {
    icon: ShieldCheckIcon,
    title: "Permissions that read bash like a shell does",
    body: "Commands are parsed with mvdan.cc/sh, not matched as text. Pipes, subshells, sudo, cd and quoting are followed, so 'rm' -rf \"$HOME\" and rm -rf ~ are the same command to the rules. Hard deny applies in every mode.",
    href: "/docs/permissions",
    visual: <PermissionsVisual />,
    span: "lg:col-span-2",
  },
  {
    icon: BrainIcon,
    title: "A decision layer that answers with probabilities",
    body: "Small classifier models answer closed questions. An answer below its floor goes to the next tier, and a classifier that is down never acts.",
    href: "/docs/the-decision-layer",
    visual: <DecisionVisual />,
  },
  {
    icon: StackIcon,
    title: "Cheap models first, frontier when it matters",
    body: "The router scores each request and picks small, mid or frontier. If a check finds an ignored failure, the run escalates and stays there.",
    href: "/docs/routing",
    visual: <RoutingVisual />,
  },
  {
    icon: TreeStructureIcon,
    title: "Sessions you can branch, fork and resume",
    body: "Append only JSONL in pi's v3 format. A torn final line is skipped, never fatal. pi itself opens larp's files in CI.",
    href: "/docs/sessions",
    visual: <SessionsVisual />,
  },
  {
    icon: UsersThreeIcon,
    title: "Subagents with their own context",
    body: "Hand work to child agents, up to eight per call and four at a time. Only the report comes back, and its cost counts in your totals.",
    href: "/docs/subagents",
    visual: <SubagentsVisual />,
  },
  {
    icon: GitForkIcon,
    title: "Context that stays small and cached",
    body: "Prompt cache breakpoints are on by default. Old tool output can be swapped for a stub that says how to get it back, and compaction follows a per message plan.",
    href: "/docs/context",
    visual: <ContextVisual />,
    span: "lg:col-span-2",
  },
  {
    icon: CubeIcon,
    title: "Same tools, any machine",
    body: "Every tool goes through one ExecEnv, so the suite runs locally, in Docker or in a VM without changes.",
    href: "/docs/tools",
    visual: <ExecEnvVisual />,
  },
];

export function Features() {
  return (
    <section id="features" aria-labelledby="features-title" className="px-4 py-24 md:px-6 md:py-32">
      <div className="mx-auto max-w-6xl">
        <SectionHeader
          id="features-title"
          eyebrow="Features"
          title={
            <>
              A small core with
              <br />
              opinions about safety
            </>
          }
          body="Seven core tools, a permission layer, a decision layer and sessions you can replay. Every hook starts in shadow mode and gets measured before it acts."
        />
        <div className="mt-16 grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          {cards.map((c, i) => (
            <Reveal key={c.title} delay={(i % 3) * 80} className={c.span ?? ""}>
              <article className="group flex h-full flex-col rounded-2xl border border-line bg-surface-2 p-4 transition-[border-color,transform] duration-500 ease-larp hover:-translate-y-1 hover:border-line-strong sm:p-6">
                {c.visual}
                <div className="mt-6 flex flex-1 flex-col">
                  <c.icon className="size-6 text-sunset" />
                  <h3 className="mt-4 title-1 text-fg">{c.title}</h3>
                  <p className="mt-2 body-6 text-fg-muted">{c.body}</p>
                  <Link
                    href={c.href}
                    className="mt-6 inline-flex w-fit items-center gap-2 rounded-md button-sm text-fg transition-colors duration-300 ease-larp hover:text-sunset"
                  >
                    Read the docs
                    <ArrowRightIcon className="size-4 transition-transform duration-300 ease-larp group-hover:translate-x-0.5" weight="bold" />
                    <span className="sr-only">about {c.title.toLowerCase()}</span>
                  </Link>
                </div>
              </article>
            </Reveal>
          ))}
        </div>
      </div>
    </section>
  );
}
