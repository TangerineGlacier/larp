"use client";
import { useEffect, useState } from "react";
import { useInView, usePrefersReducedMotion } from "../site/useInView";

type Ev = { type: string; detail: string; tone: string };

const EVENTS: Ev[] = [
  { type: "agent_start", detail: "contract 2.0.0 · sonnet", tone: "text-sunset" },
  { type: "turn_start", detail: "turn 1", tone: "text-fg-muted" },
  { type: "message_end", detail: "user · prompt", tone: "text-fg-muted" },
  { type: "thinking_delta", detail: "msg_02 · 48 chars", tone: "text-iris" },
  { type: "tool_call_start", detail: "call_a · read", tone: "text-sky" },
  { type: "tool_call_start", detail: "call_b · grep", tone: "text-sky" },
  { type: "message_end", detail: "assistant · toolUse", tone: "text-fg-muted" },
  { type: "usage", detail: "in 4,812 · cache 71%", tone: "text-butter" },
  { type: "tool_execution_end", detail: "call_b · 38ms", tone: "text-mint" },
  { type: "tool_execution_end", detail: "call_a · 51ms", tone: "text-mint" },
  { type: "decision", detail: "route: mid, p=0.41", tone: "text-iris" },
  { type: "approval_request", detail: "bash · go test ./...", tone: "text-sunset" },
  { type: "approval_resolved", detail: "allow_always · user", tone: "text-sunset" },
  { type: "tool_execution_update", detail: "output · stdout", tone: "text-sky" },
  { type: "turn_end", detail: "turn 1 · 3 results", tone: "text-fg-muted" },
  { type: "agent_end", detail: "completed · 4 turns", tone: "text-sunset" },
];

const ROWS = 9;

export function EventStream() {
  const { ref, inView } = useInView<HTMLDivElement>({ threshold: 0.2 });
  const reduced = usePrefersReducedMotion();
  const [n, setN] = useState(ROWS);

  useEffect(() => {
    if (!inView || reduced) return;
    const id = setInterval(() => setN((x) => x + 1), 900);
    return () => clearInterval(id);
  }, [inView, reduced]);

  const rows = Array.from({ length: ROWS }, (_, i) => {
    const seq = n - ROWS + i + 1;
    return { seq, ev: EVENTS[(seq - 1) % EVENTS.length] };
  });

  return (
    <div ref={ref} className="relative overflow-hidden rounded-2xl border border-line bg-ink">
      <div className="flex items-center justify-between border-b border-line px-4 py-3">
        <p className="font-mono caption-4 text-fg-muted">agent.Events(ctx)</p>
        <p className="flex items-center gap-2 font-mono caption-5 text-fg-subtle">
          <span className="size-2 rounded-full bg-mint [animation:pulse-soft_1.6s_var(--ease-larp)_infinite]" />
          live
        </p>
      </div>
      <ol className="space-y-0 p-2 font-mono text-xs leading-4 sm:text-sm sm:leading-5" aria-label="Sample event stream">
        {rows.map(({ seq, ev }, i) => (
          <li
            key={seq}
            className={`grid grid-cols-[3rem_1fr] gap-2 rounded-md px-2 py-2 sm:grid-cols-[3rem_13rem_1fr] ${
              i === ROWS - 1 ? "anim-rise bg-surface-3" : ""
            }`}
            style={{ opacity: 0.35 + (i / (ROWS - 1)) * 0.65 }}
          >
            <span className="text-fg-subtle tabular-nums">{String(seq).padStart(3, "0")}</span>
            <span className={ev.tone}>{ev.type}</span>
            <span className="col-start-2 truncate text-fg-subtle sm:col-start-auto">{ev.detail}</span>
          </li>
        ))}
      </ol>
    </div>
  );
}
