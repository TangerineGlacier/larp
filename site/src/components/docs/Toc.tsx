"use client";
import { useEffect, useState } from "react";
import type { DocHeading } from "@/lib/docs";

export function Toc({ headings }: { headings: DocHeading[] }) {
  const [active, setActive] = useState(headings[0]?.id);
  useEffect(() => {
    const els = headings.map((h) => document.getElementById(h.id)).filter(Boolean) as HTMLElement[];
    const io = new IntersectionObserver(
      (entries) => {
        const vis = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top);
        if (vis[0]) setActive(vis[0].target.id);
      },
      { rootMargin: "-96px 0px -65% 0px" },
    );
    els.forEach((el) => io.observe(el));
    return () => io.disconnect();
  }, [headings]);
  if (headings.length < 2) return null;
  return (
    <aside className="sticky top-24 hidden max-h-[calc(100dvh-7rem)] w-56 shrink-0 overflow-y-auto xl:block" aria-label="On this page">
      <p className="caption-3 uppercase tracking-widest text-fg-subtle">On this page</p>
      <ul className="mt-4 space-y-2">
        {headings.map((h) => (
          <li key={h.id} className={h.depth === 4 ? "pl-4" : ""}>
            <a
              href={`#${h.id}`}
              className={`flex items-center gap-2 caption-2 transition-colors duration-300 ease-larp hover:text-fg ${active === h.id ? "text-fg" : "text-fg-subtle"}`}
            >
              <span
                className={`size-1 shrink-0 rounded-full bg-sunset transition-[transform,opacity] duration-300 ease-larp ${active === h.id ? "scale-100 opacity-100" : "scale-0 opacity-0"}`}
              />
              {h.text}
            </a>
          </li>
        ))}
      </ul>
    </aside>
  );
}
