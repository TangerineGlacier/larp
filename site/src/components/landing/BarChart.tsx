"use client";
import { useInView } from "../site/useInView";

const ROWS = [
  { setup: "d1 alone", acc: 82.4, p50: "77 ms", leaked: 5 },
  { setup: "d1 → Qwen 27B, floor 0.7", acc: 90.2, p50: "92 ms", leaked: 1, pick: true },
  { setup: "d1 → Qwen 27B, floor 0.9", acc: 96.1, p50: "3.2 s", leaked: 0 },
  { setup: "Qwen 27B alone", acc: 96.1, p50: "2.9 s", leaked: 0 },
];

export function BakeoffChart() {
  const { ref, inView } = useInView<HTMLDivElement>({ once: true, threshold: 0.4 });
  return (
    <div ref={ref} className="space-y-4">
      {ROWS.map((r, i) => (
        <div key={r.setup}>
          <div className="flex items-baseline justify-between gap-4">
            <p className={`caption-1 ${r.pick ? "text-fg" : "text-fg-muted"}`}>
              {r.setup}
              {r.pick && <span className="ml-2 rounded-sm bg-sunset-soft px-1 caption-3 text-sunset">recommended</span>}
            </p>
            <p className="shrink-0 font-mono caption-5 text-fg-subtle">p50 {r.p50}</p>
          </div>
          <div className="mt-2 flex items-center gap-3">
            <span className="relative h-3 flex-1 overflow-hidden rounded-full bg-surface-4">
              <span
                className={`absolute inset-0 origin-left rounded-full ${r.pick ? "bg-sunset" : "bg-surface-5"}`}
                style={{
                  transform: `scaleX(${inView ? r.acc / 100 : 0})`,
                  transition: `transform 1100ms var(--ease-larp) ${i * 120}ms`,
                }}
              />
            </span>
            <span className="w-12 text-right font-mono caption-4 tabular-nums text-fg">{r.acc}%</span>
          </div>
        </div>
      ))}
    </div>
  );
}
