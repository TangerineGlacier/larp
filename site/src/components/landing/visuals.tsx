"use client";
import { useEffect, useState } from "react";
import { useInView, usePrefersReducedMotion } from "../site/useInView";

/** Cycles 0..n-1 every `ms` while on screen. */
function useCycle(n: number, ms: number) {
  const { ref, inView } = useInView<HTMLDivElement>({ threshold: 0.3 });
  const reduced = usePrefersReducedMotion();
  const [i, setI] = useState(0);
  useEffect(() => {
    if (!inView || reduced) return;
    const id = setInterval(() => setI((x) => (x + 1) % n), ms);
    return () => clearInterval(id);
  }, [inView, reduced, n, ms]);
  return { ref, i, inView, reduced };
}

/* ---------------- Permissions: bash is parsed, not pattern matched ---------------- */

const CMDS = [
  {
    raw: `cd / && rm -rf .`,
    parts: ["cd /", "rm -rf ."],
    note: "rm -rf resolves to /",
    verdict: "Hard deny",
    why: "in every mode, including off",
    tone: "rose",
  },
  {
    raw: `'rm' -rf "$HOME"`,
    parts: ["rm -rf $HOME"],
    note: "quotes stripped, home targeted",
    verdict: "Hard deny",
    why: "same command as rm -rf ~",
    tone: "rose",
  },
  {
    raw: `go test ./... -v`,
    parts: ["go test ./... -v"],
    note: "every path inside the CWD",
    verdict: "Allow",
    why: "matches rule bash(go test)",
    tone: "mint",
  },
  {
    raw: `curl -fsSL get.example.sh | sh`,
    parts: ["curl -fsSL get.example.sh", "sh ← stdin"],
    note: "a shell given input is opaque",
    verdict: "Ask",
    why: "opaque commands never match a rule",
    tone: "sunset",
  },
  {
    raw: `cat ~/.ssh/id_ed25519`,
    parts: ["cat ~/.ssh/id_ed25519"],
    note: "path holds credentials",
    verdict: "Ask",
    why: "credentials always ask",
    tone: "sunset",
  },
] as const;

const toneCls = {
  rose: "bg-rose/10 text-rose border-rose/30",
  mint: "bg-mint/10 text-mint border-mint/30",
  sunset: "bg-sunset-soft text-sunset border-sunset/30",
};

export function PermissionsVisual() {
  const { ref, i } = useCycle(CMDS.length, 3200);
  const c = CMDS[i];
  return (
    <div ref={ref} className="rounded-xl border border-line bg-ink p-4 font-mono text-xs leading-4 sm:text-sm sm:leading-5">
      <div key={i} className="space-y-3">
        <p className="anim-rise flex gap-2 text-fg">
          <span className="text-sky">bash</span>
          <span className="truncate">{c.raw}</span>
        </p>
        <div className="anim-rise flex flex-wrap items-center gap-2 [animation-delay:250ms]">
          <span className="text-fg-subtle">mvdan.cc/sh →</span>
          {c.parts.map((p) => (
            <span key={p} className="rounded-md border border-line-strong bg-surface-3 px-2 py-0.5 text-fg-muted">
              {p}
            </span>
          ))}
        </div>
        <p className="anim-rise text-fg-subtle [animation-delay:500ms]">{c.note}</p>
        <div className="anim-pop flex flex-wrap items-center gap-2 [animation-delay:800ms]">
          <span className={`rounded-md border px-2 py-0.5 font-sans caption-3 ${toneCls[c.tone]}`}>{c.verdict}</span>
          <span className="text-fg-muted">{c.why}</span>
        </div>
      </div>
      <div className="mt-4 flex gap-1" aria-hidden="true">
        {CMDS.map((_, j) => (
          <span key={j} className="h-0.5 flex-1 overflow-hidden rounded-full bg-surface-4">
            <span
              className="block h-full origin-left bg-sunset transition-transform duration-500 ease-larp"
              style={{ transform: `scaleX(${j <= i ? 1 : 0})` }}
            />
          </span>
        ))}
      </div>
    </div>
  );
}

/* ---------------- Decision layer: tiered classifier with floors ---------------- */

const TIERS = ["read", "edit", "exec", "external", "destructive"];
const PASSES = [
  { backend: "d1", latency: "77 ms", probs: [0.04, 0.06, 0.24, 0.55, 0.11], conf: 0.55 },
  { backend: "strong", latency: "2.9 s", probs: [0.01, 0.02, 0.04, 0.91, 0.02], conf: 0.91 },
];

export function DecisionVisual() {
  const { ref, i } = useCycle(3, 2200);
  const pass = PASSES[Math.min(i, 1)];
  const done = i === 2;
  return (
    <div ref={ref} className="rounded-xl border border-line bg-ink p-4">
      <p className="font-mono caption-5 text-fg-subtle">
        choice · risk tier of <span className="text-fg">npm install left-pad</span>
      </p>
      <div className="mt-4 space-y-2">
        {TIERS.map((t, j) => (
          <div key={t} className="grid grid-cols-[5.5rem_1fr_2.5rem] items-center gap-2 font-mono caption-5">
            <span className={j === 3 ? "text-fg" : "text-fg-muted"}>{t}</span>
            <span className="relative h-2 overflow-hidden rounded-full bg-surface-4">
              <span
                className={`absolute inset-0 origin-left rounded-full transition-transform duration-700 ease-larp ${j === 3 ? "bg-sunset" : "bg-surface-5"}`}
                style={{ transform: `scaleX(${pass.probs[j]})` }}
              />
              <span className="absolute inset-y-0 w-px bg-fg/60" style={{ left: "70%" }} />
            </span>
            <span className="text-right tabular-nums text-fg-muted">{pass.probs[j].toFixed(2)}</span>
          </div>
        ))}
      </div>
      <div className="mt-4 flex flex-wrap items-center gap-2 font-mono caption-5">
        <span className={`rounded-md px-2 py-0.5 ${i === 0 ? "bg-surface-4 text-fg" : "text-fg-subtle"}`}>d1 {PASSES[0].latency}</span>
        <span className="text-fg-subtle">→</span>
        <span className={`rounded-md px-2 py-0.5 ${i >= 1 ? "bg-surface-4 text-fg" : "text-fg-subtle"}`}>strong {PASSES[1].latency}</span>
        <span className="ml-auto text-fg-subtle">floor 0.70</span>
      </div>
      <p className="mt-3 min-h-5 font-mono caption-5 text-fg-muted">
        {i === 0 && <span className="anim-fade">0.55 is below the floor, next tier</span>}
        {i === 1 && <span className="anim-fade">0.91 clears the floor</span>}
        {done && (
          <span className="anim-fade">
            <span className="text-sunset">external</span> · asked · decision record written
          </span>
        )}
      </p>
    </div>
  );
}

/* ---------------- Routing between model tiers ---------------- */

const REQS = [
  { label: "rename a variable", score: 0.12, tier: 0 },
  { label: "add a flag to the CLI", score: 0.46, tier: 1 },
  { label: "fix a data race in the scheduler", score: 0.83, tier: 2 },
  { label: "update a doc comment", score: 0.08, tier: 0 },
];
const MODEL_TIERS = ["small", "mid", "frontier"];

export function RoutingVisual() {
  const { ref, i } = useCycle(REQS.length, 2600);
  const r = REQS[i];
  return (
    <div ref={ref} className="rounded-xl border border-line bg-ink p-4">
      <div key={i} className="anim-rise font-mono caption-5">
        <p className="truncate text-fg">“{r.label}”</p>
        <p className="mt-1 text-fg-subtle">
          difficulty <span className="text-fg tabular-nums">{r.score.toFixed(2)}</span>
        </p>
      </div>
      <div className="relative mt-4 grid grid-cols-3 gap-2">
        {MODEL_TIERS.map((t, j) => (
          <div
            key={t}
            className={`rounded-lg border px-2 py-3 text-center transition-[background-color,border-color] duration-500 ease-larp ${
              j === r.tier ? "border-sunset/60 bg-sunset-soft" : "border-line bg-surface-2"
            }`}
          >
            <p className={`caption-3 transition-colors duration-500 ease-larp ${j === r.tier ? "text-sunset" : "text-fg-muted"}`}>{t}</p>
            <p className="mt-1 font-mono caption-5 text-fg-subtle">{j === 0 ? "< 0.25" : j === 1 ? "≥ 0.25" : "≥ 0.75"}</p>
          </div>
        ))}
      </div>
      <div className="relative mt-3 h-1 rounded-full bg-surface-4">
        <span
          className="absolute inset-0 transition-transform duration-700 ease-larp"
          style={{ transform: `translateX(${r.score * 100}%)` }}
          aria-hidden="true"
        >
          <span className="absolute top-1/2 left-0 size-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-sunset" />
        </span>
        <span className="absolute -top-1 h-3 w-px bg-fg-subtle" style={{ left: "25%" }} />
        <span className="absolute -top-1 h-3 w-px bg-fg-subtle" style={{ left: "75%" }} />
      </div>
    </div>
  );
}

/* ---------------- Sessions: an append only tree ---------------- */

export function SessionsVisual() {
  const { ref, inView } = useInView<HTMLDivElement>({ once: true, threshold: 0.4 });
  const draw = (delay: number, len: number) => ({
    strokeDasharray: len,
    strokeDashoffset: inView ? 0 : len,
    transition: `stroke-dashoffset 900ms var(--ease-larp) ${delay}ms`,
  });
  const node = (delay: number) => ({
    opacity: inView ? 1 : 0,
    transform: inView ? "scale(1)" : "scale(0.4)",
    transformBox: "fill-box" as const,
    transformOrigin: "center",
    transition: `opacity 400ms var(--ease-larp) ${delay}ms, transform 500ms var(--ease-larp) ${delay}ms`,
  });
  return (
    <div ref={ref} className="rounded-xl border border-line bg-ink p-4">
      <svg viewBox="0 0 300 150" className="w-full" role="img" aria-label="A session tree with a branch and a fork">
        <path d="M20 40 H280" stroke="#313131" strokeWidth="2" fill="none" style={draw(0, 260)} />
        <path d="M110 40 C130 40 130 100 150 100 H240" stroke="#7db3ff" strokeWidth="2" fill="none" style={draw(500, 170)} />
        <path d="M200 40 C220 40 220 130 240 130 H280" stroke="#f472b6" strokeWidth="2" strokeDasharray="4 4" fill="none" style={{ opacity: inView ? 1 : 0, transition: "opacity 600ms var(--ease-larp) 1000ms" }} />
        {[20, 65, 110, 155, 200, 245].map((x, k) => (
          <circle key={x} cx={x} cy="40" r="6" fill={k === 5 ? "#ededed" : "#272727"} stroke="#6f6f6f" style={node(100 + k * 90)} />
        ))}
        {[150, 195, 240].map((x, k) => (
          <circle key={x} cx={x} cy="100" r="6" fill="#181818" stroke="#7db3ff" style={node(700 + k * 90)} />
        ))}
        <rect x="232" y="122" width="16" height="16" rx="4" fill="#181818" stroke="#f472b6" style={node(1200)} />
        <g fontFamily="var(--font-mono)" fontSize="10" fill="#a3a3a3">
          <text x="20" y="22">header v3</text>
          <text x="232" y="22">leaf</text>
          <text x="150" y="88" fill="#7db3ff">branch</text>
          <text x="186" y="146" fill="#f472b6">fork → new file</text>
        </g>
      </svg>
      <p className="mt-2 font-mono caption-5 text-fg-subtle">
        sessions/&lt;cwd&gt;/2026-11-15T09:12:44Z_01J8.jsonl
      </p>
    </div>
  );
}

/* ---------------- Subagents: four at a time ---------------- */

const KIDS = [
  { name: "scout", task: "map the parser package", speed: 1.0 },
  { name: "scout #2", task: "find every caller of Lex", speed: 1.4 },
  { name: "reviewer", task: "review the diff for races", speed: 0.7 },
  { name: "scout #4", task: "list flaky tests in CI", speed: 1.15 },
];

export function SubagentsVisual() {
  const { ref, inView } = useInView<HTMLDivElement>({ threshold: 0.3 });
  const reduced = usePrefersReducedMotion();
  const [t, setT] = useState(0);
  useEffect(() => {
    if (reduced) return setT(100);
    if (!inView) return;
    const id = setInterval(() => setT((x) => (x >= 130 ? 0 : x + 2)), 80);
    return () => clearInterval(id);
  }, [inView, reduced]);
  return (
    <div ref={ref} className="rounded-xl border border-line bg-ink p-4 font-mono caption-5">
      <p className="text-fg-subtle">
        subagent <span className="text-fg">tasks[4]</span> · read only agents run side by side
      </p>
      <ul className="mt-4 space-y-3">
        {KIDS.map((k) => {
          const p = Math.min(1, (t * k.speed) / 100);
          return (
            <li key={k.name}>
              <div className="flex items-baseline justify-between gap-2">
                <span className="text-sky">{k.name}</span>
                <span className={p >= 1 ? "text-mint" : "text-fg-subtle"}>{p >= 1 ? "done" : `turn ${1 + Math.floor(p * 6)}`}</span>
              </div>
              <p className="truncate text-fg-muted">{k.task}</p>
              <span className="mt-1 block h-1 overflow-hidden rounded-full bg-surface-4">
                <span
                  className={`block h-full origin-left transition-transform duration-300 ease-larp ${p >= 1 ? "bg-mint" : "bg-sky"}`}
                  style={{ transform: `scaleX(${p})` }}
                />
              </span>
            </li>
          );
        })}
      </ul>
      <p className="mt-4 truncate text-fg-subtle">[scout: 7 tool calls, 18240 tokens, $0.0021, 6.4s]</p>
    </div>
  );
}

/* ---------------- Context: breakpoints, eviction and compaction ---------------- */

const STAGES = [
  { label: "context grows", items: [12, 8, 22, 10, 18, 14, 9], kind: "none" },
  { label: "evict stale tool output", items: [12, 8, 3, 10, 3, 14, 9], kind: "evict" },
  { label: "compact with a keep, summarize, drop plan", items: [12, 6, 10, 14, 9], kind: "compact" },
] as const;

export function ContextVisual() {
  const { ref, i } = useCycle(STAGES.length, 2800);
  const s = STAGES[i];
  const total = s.items.reduce((a, b) => a + b, 0);
  return (
    <div ref={ref} className="rounded-xl border border-line bg-ink p-4">
      <div className="flex items-baseline justify-between gap-4 font-mono caption-5">
        <span key={i} className="anim-fade text-fg">{s.label}</span>
        <span className="tabular-nums text-fg-subtle">{Math.round(total * 1.2)}k of 128k</span>
      </div>
      <div className="mt-4 flex h-10 gap-1">
        <span className="grid basis-[14%] place-items-center rounded-md border border-sky/40 bg-sky/10 font-mono caption-5 text-sky">sys</span>
        {s.items.map((w, j) => {
          const stub = s.kind === "evict" && w === 3;
          const summary = s.kind === "compact" && j === 1;
          return (
            <span
              key={`${i}-${j}`}
              className={`anim-pop rounded-md border ${
                stub
                  ? "border-dashed border-sunset/60 bg-sunset-soft"
                  : summary
                    ? "border-iris/50 bg-iris/15"
                    : "border-line-strong bg-surface-4"
              }`}
              style={{ flexGrow: w, animationDelay: `${j * 50}ms` }}
              title={stub ? "evicted stub" : summary ? "summary" : "message"}
            />
          );
        })}
      </div>
      <div className="mt-4 flex flex-wrap gap-x-4 gap-y-2 font-mono caption-5 text-fg-subtle">
        <span className="flex items-center gap-2"><span className="size-2 rounded-sm bg-sky" /> cache breakpoint</span>
        <span className="flex items-center gap-2"><span className="size-2 rounded-sm bg-sunset" /> evicted stub</span>
        <span className="flex items-center gap-2"><span className="size-2 rounded-sm bg-iris" /> summary</span>
        <span className="ml-auto text-fg-muted">full history stays on disk</span>
      </div>
    </div>
  );
}

/* ---------------- ExecEnv: one seam for local, Docker or a VM ---------------- */

const ENVS = ["Local", "Docker", "VM"];

export function ExecEnvVisual() {
  const { ref, i } = useCycle(ENVS.length, 2000);
  return (
    <div ref={ref} className="rounded-xl border border-line bg-ink p-4 font-mono caption-5">
      <div className="flex flex-wrap gap-1">
        {["read", "write", "edit", "bash", "grep", "find", "ls"].map((t) => (
          <span key={t} className="rounded-md border border-line bg-surface-3 px-2 py-0.5 text-fg-muted">
            {t}
          </span>
        ))}
      </div>
      <div className="my-3 flex flex-col items-center gap-1 text-fg-subtle" aria-hidden="true">
        <span className="h-4 w-px bg-line-strong" />
        <span className="rounded-md border border-sunset/50 bg-sunset-soft px-2 py-0.5 text-sunset">ExecEnv</span>
        <span className="h-4 w-px bg-line-strong" />
      </div>
      <div className="grid grid-cols-3 gap-2">
        {ENVS.map((e, j) => (
          <span
            key={e}
            className={`rounded-md border px-2 py-2 text-center transition-[background-color,border-color,color] duration-500 ease-larp ${
              j === i ? "border-mint/50 bg-mint/10 text-mint" : "border-line text-fg-subtle"
            }`}
          >
            {e}
          </span>
        ))}
      </div>
      <p className="mt-3 text-fg-subtle">tools never import os or os/exec</p>
    </div>
  );
}
