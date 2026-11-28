"use client";
import { useEffect, useRef } from "react";

/**
 * Neon ASCII "plasma burst": interfering plasma waves plus rings that burst
 * out from the center, rendered as characters on a canvas.
 */
const RAMP = " .·:;-=+*xo#%@";
// California sunset in neon: indigo → violet → magenta → pink → peach
const STOPS: [number, number, number][] = [
  [64, 36, 150],
  [139, 92, 246],
  [217, 70, 239],
  [244, 114, 182],
  [255, 176, 160],
];

function color(v: number) {
  const x = Math.min(0.999, Math.max(0, v)) * (STOPS.length - 1);
  const i = Math.floor(x);
  const f = x - i;
  const a = STOPS[i];
  const b = STOPS[i + 1];
  return `rgb(${a[0] + (b[0] - a[0]) * f | 0},${a[1] + (b[1] - a[1]) * f | 0},${a[2] + (b[2] - a[2]) * f | 0})`;
}

export function AsciiPlasma({ className = "" }: { className?: string }) {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;

    let w = 0;
    let h = 0;
    let cols = 0;
    let rows = 0;
    let cell = 14;
    const resize = () => {
      const rect = canvas.getBoundingClientRect();
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      w = rect.width;
      h = rect.height;
      cell = w < 640 ? 11 : 14;
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      const mono = getComputedStyle(document.documentElement).getPropertyValue("--font-geist-mono").trim();
      ctx.font = `600 ${cell}px ${mono ? `${mono}, ` : ""}ui-monospace, monospace`;
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      cols = Math.ceil(w / (cell * 0.62));
      rows = Math.ceil(h / cell);
    };
    resize();

    const draw = (time: number) => {
      const t = time / 1000;
      ctx.clearRect(0, 0, w, h);
      const cw = w / cols;
      const cx = cols / 2;
      const cy = rows * 0.42;
      const period = 4.2;
      const phase = (t % period) / period; // 0..1 burst cycle
      const R = phase * Math.max(cols, rows * 2) * 0.75;
      for (let y = 0; y < rows; y++) {
        for (let x = 0; x < cols; x++) {
          const dx = (x - cx) * 0.5; // characters are taller than wide
          const dy = y - cy;
          const d = Math.sqrt(dx * dx + dy * dy);
          let v =
            Math.sin(d * 0.28 - t * 2.1) +
            Math.sin(x * 0.07 + t * 0.9) +
            Math.sin((x * 0.04 + y * 0.09) - t * 0.6) +
            Math.sin(Math.sqrt((dx + 18 * Math.sin(t * 0.3)) ** 2 + (dy + 8 * Math.cos(t * 0.4)) ** 2) * 0.22);
          v = (v + 4) / 8; // 0..1
          const ring = Math.exp(-((d - R) ** 2) / 18) * (1 - phase);
          const core = Math.exp(-(d * d) / 60) * (0.6 + 0.4 * Math.sin(t * 3));
          const fall = Math.max(0, 1 - d / (Math.max(cols, rows) * 0.62));
          const intensity = Math.min(1, v * v * 0.9 * fall + ring * 0.9 + core * 0.5);
          if (intensity < 0.08) continue;
          const ch = RAMP[Math.min(RAMP.length - 1, Math.floor(intensity * RAMP.length))];
          ctx.globalAlpha = Math.min(1, intensity * 1.15);
          ctx.fillStyle = color(v * 0.7 + ring * 0.5);
          ctx.fillText(ch, x * cw + cw / 2, y * cell + cell / 2);
        }
      }
      ctx.globalAlpha = 1;
    };

    let raf = 0;
    let last = 0;
    let visible = true;
    const loop = (now: number) => {
      raf = requestAnimationFrame(loop);
      if (!visible || now - last < 33) return; // ~30fps
      last = now;
      draw(now);
    };
    if (reduced) draw(1800);
    else raf = requestAnimationFrame(loop);

    const io = new IntersectionObserver(([e]) => (visible = e.isIntersecting));
    io.observe(canvas);
    const ro = new ResizeObserver(() => {
      resize();
      if (reduced) draw(1800);
    });
    ro.observe(canvas);
    return () => {
      cancelAnimationFrame(raf);
      io.disconnect();
      ro.disconnect();
    };
  }, []);

  return (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      className={`pointer-events-none absolute inset-0 h-full w-full [filter:drop-shadow(0_0_6px_rgb(217_70_239_/_0.55))] ${className}`}
    />
  );
}
