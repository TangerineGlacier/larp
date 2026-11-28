"use client";
import { useEffect, useRef, useState } from "react";
import { usePrefersReducedMotion } from "../site/useInView";

const LINES = ["Every tool call gets an answer.", "Every risky command asks first.", "Every step lands in one stream."];

export function TaglineReveal() {
  const ref = useRef<HTMLDivElement>(null);
  const reduced = usePrefersReducedMotion();
  const words = LINES.flatMap((line, li) => line.split(" ").map((w, wi) => ({ w, li, key: `${li}-${wi}` })));
  const [active, setActive] = useState(0);

  useEffect(() => {
    if (reduced) {
      setActive(words.length);
      return;
    }
    const el = ref.current;
    if (!el) return;
    let raf = 0;
    let visible = false;
    const update = () => {
      raf = 0;
      const rect = el.getBoundingClientRect();
      const vh = window.innerHeight;
      // progress from when the block's top hits 85% of the viewport to when its bottom hits 45%
      const start = vh * 0.85;
      const end = vh * 0.45;
      const total = rect.height + (start - end);
      const p = Math.min(1, Math.max(0, (start - rect.top) / total));
      setActive(Math.round(p * words.length));
    };
    const onScroll = () => {
      if (visible && !raf) raf = requestAnimationFrame(update);
    };
    const io = new IntersectionObserver(([e]) => {
      visible = e.isIntersecting;
      if (visible) onScroll();
    });
    io.observe(el);
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      io.disconnect();
      window.removeEventListener("scroll", onScroll);
      if (raf) cancelAnimationFrame(raf);
    };
  }, [reduced, words.length]);

  return (
    <section aria-label="What L.A.R.P. promises" className="px-4 py-24 md:px-6 md:py-40">
      <div ref={ref} className="mx-auto max-w-[680px] md:max-w-4xl">
        <p className="heading-4 sm:heading-3 md:heading-1">
          {LINES.map((line, li) => (
            <span key={li} className="block">
              {words
                .filter((w) => w.li === li)
                .map((w) => {
                  const idx = words.findIndex((x) => x.key === w.key);
                  const on = idx < active;
                  return (
                    <span
                      key={w.key}
                      className="text-fg transition-opacity duration-500 ease-larp"
                      style={{ opacity: on ? 1 : 0.28 }}
                    >
                      {w.w}{" "}
                    </span>
                  );
                })}
            </span>
          ))}
        </p>
      </div>
    </section>
  );
}
