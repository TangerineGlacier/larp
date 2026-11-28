import Link from "next/link";
import { GithubLogoIcon } from "@phosphor-icons/react/dist/ssr";
import { Logo } from "./Logo";
import { REPO_URL } from "@/lib/site";

const cols = [
  {
    title: "Product",
    links: [
      { href: "/#features", label: "Features" },
      { href: "/#how", label: "How it works" },
      { href: "/#numbers", label: "Measured results" },
      { href: "/#team", label: "Team" },
      { href: "/#faq", label: "FAQ" },
    ],
  },
  {
    title: "Docs",
    links: [
      { href: "/docs/quick-start", label: "Quick start" },
      { href: "/docs/cli", label: "Command line" },
      { href: "/docs/permissions", label: "Permissions" },
      { href: "/docs/rpc", label: "JSON lines RPC" },
    ],
  },
  {
    title: "Project",
    links: [
      { href: REPO_URL, label: "GitHub" },
      { href: `${REPO_URL}/blob/main/DECISIONS.md`, label: "Decisions" },
      { href: `${REPO_URL}/blob/main/CHANGELOG.md`, label: "Changelog" },
      { href: "/docs/roadmap", label: "Roadmap" },
    ],
  },
];

export function Footer() {
  return (
    <footer className="border-t border-line bg-ink">
      <div className="mx-auto max-w-6xl px-4 py-16 md:px-6">
        <div className="grid gap-12 md:grid-cols-[1.4fr_repeat(3,1fr)]">
          <div className="max-w-xs">
            <Logo />
            <p className="mt-4 body-6 text-fg-muted">
              A minimal, extensible coding agent harness written in Go on the Charm ecosystem.
            </p>
            <a
              href={REPO_URL}
              target="_blank"
              rel="noreferrer"
              className="mt-6 inline-flex items-center gap-2 rounded-lg border border-line px-3 py-2 button-sm text-fg-muted transition-colors duration-300 ease-larp hover:border-line-strong hover:text-fg"
            >
              <GithubLogoIcon className="size-4" weight="fill" /> TangerineGlacier/larp
            </a>
          </div>
          {cols.map((c) => (
            <div key={c.title}>
              <h2 className="title-4 text-fg">{c.title}</h2>
              <ul className="mt-4 space-y-3">
                {c.links.map((l) => {
                  const external = /^https?:/.test(l.href);
                  return (
                    <li key={l.label}>
                      <Link
                        href={l.href}
                        {...(external ? { target: "_blank", rel: "noreferrer" } : {})}
                        className="body-6 text-fg-muted transition-colors duration-300 ease-larp hover:text-fg"
                      >
                        {l.label}
                      </Link>
                    </li>
                  );
                })}
              </ul>
            </div>
          ))}
        </div>
        <div className="mt-16 flex flex-col gap-4 border-t border-line pt-8 md:flex-row md:items-center md:justify-between">
          <p className="caption-5 text-fg-subtle">
            Built on Bubble Tea, Bubbles, Lip Gloss, Glamour and Fang. A Go port of the ideas in pi.
          </p>
          <ul className="flex gap-6">
            <li>
              <Link href="/privacy" className="caption-4 text-fg-subtle transition-colors duration-300 ease-larp hover:text-fg">
                Privacy
              </Link>
            </li>
            <li>
              <Link href="/terms" className="caption-4 text-fg-subtle transition-colors duration-300 ease-larp hover:text-fg">
                Terms
              </Link>
            </li>
          </ul>
        </div>
      </div>
    </footer>
  );
}
