"use client";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { useInView, usePrefersReducedMotion } from "../site/useInView";

/* A scripted L.A.R.P. TUI session, drawn in HTML. */

type Step =
  | { kind: "user"; text: string; at: number }
  | { kind: "thinking"; text: string; at: number }
  | { kind: "tool"; name: string; arg: string; meta: string; tone?: "ok" | "err"; out?: ReactNode; at: number }
  | { kind: "diff"; file: string; at: number }
  | { kind: "approval"; at: number }
  | { kind: "assistant"; text: string; at: number };

const FINAL =
  "Fixed. slug.go dropped every rune above ASCII instead of folding it. It now appends the lowercased rune with utf8.AppendRune, and go test ./... passes in every package.";

const STEPS: Step[] = [
  { kind: "user", text: "the slug tests fail on accented names, fix it", at: 400 },
  { kind: "thinking", text: "Thinking · 4 lines", at: 1500 },
  { kind: "tool", name: "read", arg: "slug/slug.go", meta: "118 lines", at: 2300 },
  { kind: "tool", name: "grep", arg: "\"TestSlug\" slug/", meta: "3 matches", at: 3000 },
  {
    kind: "tool",
    name: "bash",
    arg: "go test ./slug",
    meta: "exit 1 · 0.38s",
    tone: "err",
    out: (
      <>
        <span className="text-rose">--- FAIL: TestSlugAccents (0.00s)</span>
        {"\n"}
        <span className="text-fg-muted">    slug_test.go:41: got &quot;caf&quot;, want &quot;café&quot;</span>
      </>
    ),
    at: 3800,
  },
  { kind: "diff", file: "slug/slug.go", at: 5600 },
  { kind: "approval", at: 7000 },
  {
    kind: "tool",
    name: "bash",
    arg: "go test ./...",
    meta: "exit 0 · 0.41s",
    tone: "ok",
    out: (
      <>
        <span className="text-mint">ok</span>
        <span className="text-fg-muted">{"   tidy/slug   0.214s\n"}</span>
        <span className="text-mint">ok</span>
        <span className="text-fg-muted">{"   tidy/cmd    0.198s"}</span>
      </>
    ),
    at: 9800,
  },
  { kind: "assistant", text: FINAL, at: 10800 },
];

const END = 16500;

export function TerminalDemo() {
  const { ref, inView } = useInView<HTMLDivElement>({ threshold: 0.15 });
  const reduced = usePrefersReducedMotion();
  const [t, setT] = useState(0);
  const start = useRef<number | null>(null);

  useEffect(() => {
    if (reduced) {
      setT(END);
      return;
    }
    if (!inView) return;
    let raf = 0;
    let last = 0;
    const tick = (now: number) => {
      if (start.current === null) start.current = now - t;
      const elapsed = now - start.current;
      if (now - last > 50) {
        last = now;
        if (elapsed > END) {
          start.current = now;
          setT(0);
        } else setT(elapsed);
      }
      raf = requestAnimationFrame(tick);
    };
    raf = requestAnimationFrame(tick);
    return () => {
      cancelAnimationFrame(raf);
      start.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [inView, reduced]);

  const visible = STEPS.filter((s) => t >= s.at);
  const approvalStep = STEPS.find((s) => s.kind === "approval")!;
  const approvalOpen = t >= approvalStep.at && t < approvalStep.at + 2400;
  const approvalPicked = t >= approvalStep.at + 1500;
  const assistant = STEPS[STEPS.length - 1];
  const typed = Math.max(0, Math.min(FINAL.length, Math.floor((t - assistant.at) / 22)));
  const running = t > 300 && t < assistant.at + FINAL.length * 22;
  const ctx = Math.min(0.31, 0.04 + (t / END) * 0.3);
  const cost = (0.0011 + (t / END) * 0.0176).toFixed(4);

  return (
    <div ref={ref} className="relative">
      <div className="overflow-hidden rounded-2xl border border-line-strong bg-ink">
        {/* Title bar */}
        <div className="flex items-center gap-3 border-b border-line bg-surface-2 px-4 py-3">
          <div className="flex gap-2" aria-hidden="true">
            <span className="size-3 rounded-full bg-surface-5" />
            <span className="size-3 rounded-full bg-surface-5" />
            <span className="size-3 rounded-full bg-surface-5" />
          </div>
          <p className="flex-1 truncate text-center font-mono caption-5 text-fg-subtle">larp · ~/code/tidy</p>
          <span className="hidden font-mono caption-5 text-fg-subtle sm:block">zsh</span>
        </div>

        {/* Transcript */}
        <div
          className="relative flex h-96 flex-col justify-end overflow-hidden px-4 pb-4 font-mono text-xs leading-4 sm:h-[26rem] sm:text-sm sm:leading-5"
          role="img"
          aria-label="An animated L.A.R.P. session: it reads a Go file, runs the failing test, edits the file, asks before running the full test suite, and reports the fix."
        >
          <div className="space-y-3" aria-hidden="true">
            {visible.map((s, i) => (
              <Line key={i} step={s} typed={typed} approvalPicked={approvalPicked} t={t} />
            ))}
          </div>

          {/* Approval dialog */}
          <div
            className={`absolute inset-x-4 bottom-4 rounded-xl border border-sunset/50 bg-[#181818] p-4 transition-[opacity,transform] duration-500 ease-larp ${
              approvalOpen ? "opacity-100" : "pointer-events-none translate-y-8 opacity-0"
            }`}
            aria-hidden="true"
          >
            <p className="text-sunset">Run a shell command?</p>
            <p className="mt-2 rounded-sm bg-surface-4 px-2 py-1 text-fg">go test ./...</p>
            <div className="mt-3 flex flex-wrap gap-2">
              {[
                ["y", "Allow once"],
                ["a", "Allow always"],
                ["n", "Deny"],
              ].map(([k, label]) => (
                <span
                  key={k}
                  className={`rounded-md border px-2 py-0.5 transition-colors duration-300 ease-larp ${
                    approvalPicked && k === "a"
                      ? "border-sunset bg-sunset text-black"
                      : "border-line-strong text-fg-muted"
                  }`}
                >
                  <b className="font-semibold">{k}</b> {label}
                </span>
              ))}
            </div>
            <p
              className={`mt-3 text-fg-subtle transition-opacity duration-300 ease-larp ${approvalPicked ? "opacity-100" : "opacity-0"}`}
            >
              rule <span className="text-fg">bash(go test)</span> · s saves it for every session
            </p>
          </div>
        </div>

        {/* Prompt */}
        <div className="border-t border-line px-4 py-3 font-mono text-xs sm:text-sm">
          <div className="flex items-center gap-2 text-fg-subtle">
            <span className="text-sunset">›</span>
            <span>{running ? "enter steers · esc stops the run" : "ask anything, / for commands"}</span>
            <span className="caret ml-auto h-4 w-2 bg-fg-muted" />
          </div>
        </div>

        {/* Footer */}
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-line bg-surface-2 px-4 py-2 font-mono text-xs text-fg-subtle">
          <span className="text-fg-muted">claude-sonnet-5-5</span>
          <span className="flex items-center gap-2">
            ctx
            <span className="relative h-1 w-12 overflow-hidden rounded-full bg-surface-5">
              <span
                className="absolute inset-0 origin-left bg-sky transition-transform duration-500 ease-larp"
                style={{ transform: `scaleX(${ctx})` }}
              />
            </span>
            {Math.round(ctx * 100)}%
          </span>
          <span>${cost}</span>
          <span className="max-sm:hidden">cache 71%</span>
          <span className="max-sm:hidden">think high</span>
          <span className="ml-auto rounded-sm bg-sunset-soft px-2 text-sunset">ask</span>
        </div>
      </div>
    </div>
  );
}

function Line({ step, typed, approvalPicked, t }: { step: Step; typed: number; approvalPicked: boolean; t: number }) {
  switch (step.kind) {
    case "user":
      return (
        <div className="anim-rise flex gap-2 rounded-md bg-surface-3 px-3 py-2">
          <span className="text-sunset">›</span>
          <span className="text-fg">{step.text}</span>
        </div>
      );
    case "thinking":
      return (
        <p className="anim-rise text-fg-subtle">
          <span className="text-iris">▸</span> {step.text}
        </p>
      );
    case "tool": {
      const done = t > step.at + 600;
      return (
        <div className="anim-rise">
          <p className="flex items-baseline gap-2">
            <span className={done ? (step.tone === "err" ? "text-rose" : "text-mint") : "text-butter"}>
              {done ? (step.tone === "err" ? "✕" : "✓") : "◌"}
            </span>
            <span className="text-sky">{step.name}</span>
            <span className="truncate text-fg">{step.arg}</span>
            <span className="ml-auto shrink-0 text-fg-subtle">{done ? step.meta : "running"}</span>
          </p>
          {step.out && done && <pre className="anim-fade mt-1 whitespace-pre-wrap pl-4">{step.out}</pre>}
        </div>
      );
    }
    case "diff":
      return (
        <div className="anim-rise">
          <p className="flex items-baseline gap-2">
            <span className="text-mint">✓</span>
            <span className="text-sky">edit</span>
            <span className="text-fg">{step.file}</span>
            <span className="ml-auto text-fg-subtle">+2 −2</span>
          </p>
          <div className="mt-1 overflow-hidden rounded-md border border-line">
            <p className="bg-rose/10 px-2 text-rose">-   if r &gt; unicode.MaxASCII {"{ continue }"}</p>
            <p className="bg-rose/10 px-2 text-rose">-   b = append(b, byte(r))</p>
            <p className="bg-mint/10 px-2 text-mint">+   r = unicode.ToLower(r)</p>
            <p className="bg-mint/10 px-2 text-mint">+   b = utf8.AppendRune(b, r)</p>
          </div>
        </div>
      );
    case "approval":
      return (
        <p className="anim-rise text-fg-subtle">
          <span className="text-sunset">?</span> approval{" "}
          {approvalPicked ? (
            <span className="text-fg-muted">
              allowed always by <span className="text-fg">user</span>
            </span>
          ) : (
            "waiting"
          )}
        </p>
      );
    case "assistant":
      return (
        <p className="anim-rise text-fg">
          {FINAL.slice(0, typed)}
          {typed < FINAL.length && <span className="caret ml-0.5 inline-block h-3 w-1.5 translate-y-0.5 bg-sunset" />}
        </p>
      );
  }
}
