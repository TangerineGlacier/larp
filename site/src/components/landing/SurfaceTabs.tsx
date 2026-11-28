"use client";
import Link from "next/link";
import { useRef, useState } from "react";
import { ArrowRightIcon } from "@phosphor-icons/react/dist/ssr";

type Tab = { id: string; label: string; blurb: string; html: string; href: string };

export function SurfaceTabs({ tabs }: { tabs: Tab[] }) {
  const [active, setActive] = useState(0);
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const tab = tabs[active];

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
    const next = (active + (e.key === "ArrowRight" ? 1 : tabs.length - 1)) % tabs.length;
    setActive(next);
    refs.current[next]?.focus();
  };

  return (
    <div className="grid gap-4 lg:grid-cols-[18rem_1fr]">
      <div role="tablist" aria-label="Surfaces" aria-orientation="vertical" onKeyDown={onKey} className="flex gap-2 overflow-x-auto lg:flex-col">
        {tabs.map((t, i) => (
          <button
            key={t.id}
            ref={(el) => {
              refs.current[i] = el;
            }}
            role="tab"
            id={`tab-${t.id}`}
            aria-selected={i === active}
            aria-controls={`panel-${t.id}`}
            tabIndex={i === active ? 0 : -1}
            onClick={() => setActive(i)}
            className={`shrink-0 rounded-xl border p-4 text-left transition-[background-color,border-color] duration-300 ease-larp ${
              i === active ? "border-line-strong bg-surface-3" : "border-transparent hover:bg-surface-2"
            }`}
          >
            <span className={`flex items-center gap-2 title-3 ${i === active ? "text-fg" : "text-fg-muted"}`}>
              <span
                className={`size-2 rounded-full transition-[transform,opacity] duration-300 ease-larp ${i === active ? "scale-100 bg-sunset" : "scale-50 bg-fg-subtle opacity-60"}`}
              />
              {t.label}
            </span>
            <span className="mt-2 hidden body-6 text-fg-muted lg:block">{t.blurb}</span>
          </button>
        ))}
      </div>
      <div
        role="tabpanel"
        id={`panel-${tab.id}`}
        aria-labelledby={`tab-${tab.id}`}
        className="min-w-0 overflow-hidden rounded-2xl border border-line bg-surface-2"
      >
        <div className="flex items-center justify-between gap-4 border-b border-line px-4 py-3">
          <p className="body-6 text-fg-muted lg:hidden">{tab.blurb}</p>
          <p className="hidden font-mono caption-4 text-fg-subtle lg:block">{tab.label.toLowerCase()}</p>
          <Link href={tab.href} className="group inline-flex shrink-0 items-center gap-1 button-sm text-fg transition-colors duration-300 ease-larp hover:text-sunset">
            Docs <ArrowRightIcon className="size-4 transition-transform duration-300 ease-larp group-hover:translate-x-0.5" />
          </Link>
        </div>
        <div key={tab.id} className="doc doc-tight anim-fade" dangerouslySetInnerHTML={{ __html: tab.html }} />
      </div>
    </div>
  );
}
