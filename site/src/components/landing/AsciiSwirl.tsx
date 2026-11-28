"use client";
import { useEffect, useRef } from "react";

/**
 * Mosaic "cream swirl": a liquid, domain warped flow drawn as block
 * characters, in cream fading into the sunset purples and pinks.
 */
const RAMP = " ·░▒▓█";
const STOPS: [number, number, number][] = [
  [76, 44, 150], // dusk purple
  [167, 139, 250], // lavender
  [244, 114, 182], // pink
  [255, 196, 186], // peach
  [255, 241, 222], // cream
];

function color(v: number) {
  const x = Math.min(0.999, Math.max(0, v)) * (STOPS.length - 1);
  const i = Math.floor(x);
  const f = x - i;
  const a = STOPS[i];
  const b = STOPS[i + 1];
  return `rgb(${(a[0] + (b[0] - a[0]) * f) | 0},${(a[1] + (b[1] - a[1]) * f) | 0},${(a[2] + (b[2] - a[2]) * f) | 0})`;
}

export function AsciiSwirl({ className = "" }: { className?: string }) {
  const ref = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = ref.current;
    const ctx = canvas?.getContext("2d");
    if (!canvas || !ctx) return;
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    let w = 0, h = 0, cols = 0, rows = 0, cell = 14;

    const resize = () => {
      const r = canvas.getBoundingClientRect();
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      w = r.width;
      h = r.height;
      cell = w < 640 ? 10 : 13;
      canvas.width = Math.round(w * dpr);
      canvas.height = Math.round(h * dpr);
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      const mono = getComputedStyle(document.documentElement).getPropertyValue("--font-geist-mono").trim();
      ctx.font = `${cell}px ${mono ? `${mono}, ` : ""}ui-monospace, monospace`;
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
      for (let y = 0; y < rows; y++) {
        for (let x = 0; x < cols; x++) {
          // normalized coords, aspect corrected
          let u = (x / cols - 0.5) * (w / h) * 1.6;
          let v = (y / rows - 0.5) * 1.6;
          // swirl: rotate by an angle that falls off with radius and turns over time
          const r = Math.sqrt(u * u + v * v);
          const a = 2.4 * Math.exp(-r * 1.2) * Math.sin(t * 0.35) + t * 0.15;
          const cu = Math.cos(a), su = Math.sin(a);
          [u, v] = [u * cu - v * su, u * su + v * cu];
          // two passes of domain warping for a liquid look
          const q1 = Math.sin(u * 2.1 + t * 0.6) + Math.cos(v * 2.7 - t * 0.4);
          const q2 = Math.cos(u * 1.7 - t * 0.5) + Math.sin(v * 2.3 + t * 0.7);
          const p = Math.sin((u + 0.6 * q1) * 3.1 + Math.cos((v + 0.6 * q2) * 2.6 - t * 0.8) * 1.4 + t * 0.3);
          const val = (p + 1) / 2; // 0..1
          const edge = Math.min(1, y / rows + 0.15); // fade in toward the bottom
          const intensity = val * edge;
          if (intensity < 0.12) continue;
          const ch = RAMP[Math.min(RAMP.length - 1, Math.floor(intensity * RAMP.length))];
          ctx.globalAlpha = Math.min(1, 0.25 + intensity * 0.85);
          ctx.fillStyle = color(val * 0.85 + (1 - edge) * 0.1);
          ctx.fillText(ch, x * cw + cw / 2, y * cell + cell / 2);
        }
      }
      ctx.globalAlpha = 1;
    };

    let raf = 0, last = 0, visible = false;
    const loop = (now: number) => {
      raf = requestAnimationFrame(loop);
      if (!visible || now - last < 40) return;
      last = now;
      draw(now);
    };
    const io = new IntersectionObserver(([e]) => {
      visible = e.isIntersecting;
      if (visible && reduced) draw(2400);
    });
    io.observe(canvas);
    if (!reduced) raf = requestAnimationFrame(loop);
    const ro = new ResizeObserver(() => {
      resize();
      draw(reduced ? 2400 : performance.now());
    });
    ro.observe(canvas);
    return () => {
      cancelAnimationFrame(raf);
      io.disconnect();
      ro.disconnect();
    };
  }, []);

  return <canvas ref={ref} aria-hidden="true" className={`pointer-events-none absolute inset-0 h-full w-full ${className}`} />;
}
