"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useMemo, useState } from "react";
import { ListIcon, MagnifyingGlassIcon, XIcon } from "@phosphor-icons/react/dist/ssr";

type Item = { number: number; title: string; slug: string };
type Group = { name: string; items: Item[] };

function Links({ groups, query, onNavigate }: { groups: Group[]; query: string; onNavigate?: () => void }) {
  const pathname = usePathname();
  const q = query.trim().toLowerCase();
  const filtered = groups
    .map((g) => ({ ...g, items: g.items.filter((i) => !q || i.title.toLowerCase().includes(q)) }))
    .filter((g) => g.items.length);
  if (!filtered.length) {
    return (
      <div className="rounded-xl border border-dashed border-line-strong p-4">
        <p className="title-4 text-fg">No section matches “{query}”</p>
        <p className="mt-1 caption-2 text-fg-muted">Try a shorter word, such as “model” or “session”.</p>
      </div>
    );
  }
  return (
    <div className="space-y-8">
      <Link
        href="/docs"
        onClick={onNavigate}
        aria-current={pathname === "/docs" ? "page" : undefined}
        className="block rounded-md px-2 py-1 title-4 text-fg-muted transition-colors duration-300 ease-larp hover:text-fg aria-[current=page]:text-sunset"
      >
        Overview
      </Link>
      {filtered.map((g) => (
        <div key={g.name}>
          <p className="px-2 caption-3 uppercase tracking-widest text-fg-subtle">{g.name}</p>
          <ul className="mt-2 space-y-0.5">
            {g.items.map((i) => {
              const active = pathname === `/docs/${i.slug}`;
              return (
                <li key={i.slug}>
                  <Link
                    href={`/docs/${i.slug}`}
                    onClick={onNavigate}
                    aria-current={active ? "page" : undefined}
                    className={`group flex items-baseline gap-2 rounded-md px-2 py-1 body-6 transition-[background-color,color] duration-300 ease-larp ${
                      active ? "bg-sunset-soft text-sunset" : "text-fg-muted hover:bg-surface-3 hover:text-fg"
                    }`}
                  >
                    <span className={`w-5 shrink-0 font-mono caption-5 ${active ? "text-sunset" : "text-fg-subtle"}`}>{i.number}</span>
                    {i.title}
                  </Link>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </div>
  );
}

function Search({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  return (
    <label className="flex items-center gap-2 rounded-lg border border-line bg-surface-2 px-3 py-2 transition-colors duration-300 ease-larp focus-within:border-sunset/60">
      <MagnifyingGlassIcon className="size-4 text-fg-subtle" />
      <span className="sr-only">Filter sections</span>
      <input
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder="Filter sections"
        className="w-full bg-transparent body-6 text-fg placeholder:text-fg-subtle focus:outline-none"
      />
    </label>
  );
}

export function Sidebar({ groups }: { groups: Group[] }) {
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const pathname = usePathname();
  useEffect(() => setOpen(false), [pathname]);
  useEffect(() => {
    document.documentElement.style.overflow = open ? "hidden" : "";
  }, [open]);
  const current = useMemo(() => groups.flatMap((g) => g.items).find((i) => pathname === `/docs/${i.slug}`), [groups, pathname]);

  return (
    <>
      <aside className="sticky top-24 hidden h-[calc(100dvh-7rem)] w-64 shrink-0 flex-col gap-6 lg:flex" aria-label="Documentation">
        <Search value={query} onChange={setQuery} />
        <nav className="-mr-4 flex-1 overflow-y-auto pr-4 pb-8">
          <Links groups={groups} query={query} />
        </nav>
      </aside>

      {/* Mobile */}
      <div className="sticky top-20 z-30 -mx-4 border-b border-line bg-black/80 px-4 py-2 backdrop-blur-xl lg:hidden">
        <button
          type="button"
          onClick={() => setOpen(true)}
          aria-expanded={open}
          aria-controls="docs-menu"
          className="flex w-full items-center gap-2 rounded-lg px-2 py-2 text-left transition-colors duration-300 ease-larp hover:bg-surface-3"
        >
          <ListIcon className="size-4 text-fg-muted" />
          <span className="title-4 text-fg">{current ? `${current.number}. ${current.title}` : "Overview"}</span>
          <span className="ml-auto caption-4 text-fg-subtle">Sections</span>
        </button>
      </div>
      <div
        id="docs-menu"
        inert={!open}
        aria-hidden={!open}
        className={`fixed inset-0 z-[55] flex flex-col bg-black/95 backdrop-blur-2xl transition-[opacity,transform] duration-500 ease-larp lg:hidden ${
          open ? "opacity-100" : "pointer-events-none translate-y-6 opacity-0"
        }`}
      >
        <div className="flex items-center justify-between border-b border-line px-4 py-3">
          <p className="title-3 text-fg">Documentation</p>
          <button
            type="button"
            onClick={() => setOpen(false)}
            aria-label="Close sections"
            className="grid size-10 place-items-center rounded-lg text-fg transition-colors duration-300 ease-larp hover:bg-surface-4"
          >
            <XIcon className="size-5" />
          </button>
        </div>
        <div className="px-4 pt-4">
          <Search value={query} onChange={setQuery} />
        </div>
        <nav className="flex-1 overflow-y-auto px-4 py-6">
          <Links groups={groups} query={query} onNavigate={() => setOpen(false)} />
        </nav>
      </div>
    </>
  );
}
