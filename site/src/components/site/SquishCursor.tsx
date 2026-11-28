"use client";

import { useEffect, useRef } from "react";

/**
 * Velocity Squish cursor (after getlayers.ai custom-cursors "squish").
 * One circle eases toward the pointer; it rotates to its direction of travel
 * (atan2 of the per-frame delta) and stretches along it with speed.
 */
const SIZE = 34; // px
const EASE = 0.16; // follow factor per frame
const POWER = 0.72; // deform strength

export function SquishCursor() {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const fine = window.matchMedia("(pointer: fine)");
    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)");
    if (!fine.matches) return;

    const root = document.documentElement;
    root.classList.add("has-squish-cursor");

    let tx = -50;
    let ty = -50;
    let x = -50;
    let y = -50;
    let px = -50;
    let py = -50;
    let visible = false;
    let raf = 0;

    const onMove = (e: PointerEvent) => {
      if (e.pointerType !== "mouse" && e.pointerType !== "pen") return;
      tx = e.clientX;
      ty = e.clientY;
      if (!visible) {
        // Snap on first entry so it doesn't fly in from the corner.
        x = px = tx;
        y = py = ty;
        visible = true;
        el.style.opacity = "1";
      }
    };
    const onLeave = () => {
      visible = false;
      el.style.opacity = "0";
    };

    const frame = () => {
      const ease = reduced.matches ? 1 : EASE;
      x += (tx - x) * ease;
      y += (ty - y) * ease;
      const dx = x - px;
      const dy = y - py;
      px = x;
      py = y;
      const speed = Math.hypot(dx, dy);
      const v = reduced.matches ? 0 : Math.min(1, speed / 24) * POWER;
      const angle = speed > 0.5 ? Math.atan2(dy, dx) : 0;
      el.style.transform = `translate(${x - SIZE / 2}px, ${y - SIZE / 2}px) rotate(${angle}rad) scale(${1 + v}, ${1 - 0.6 * v})`;
      raf = requestAnimationFrame(frame);
    };

    window.addEventListener("pointermove", onMove, { passive: true });
    document.documentElement.addEventListener("pointerleave", onLeave);
    raf = requestAnimationFrame(frame);

    return () => {
      cancelAnimationFrame(raf);
      window.removeEventListener("pointermove", onMove);
      document.documentElement.removeEventListener("pointerleave", onLeave);
      root.classList.remove("has-squish-cursor");
    };
  }, []);

  return (
    <div
      ref={ref}
      aria-hidden
      className="pointer-events-none fixed left-0 top-0 z-[100] rounded-full bg-[#c084fc]/85 opacity-0 shadow-[0_0_24px_rgb(217_70_239_/_0.55)] transition-opacity duration-200 will-change-transform"
      style={{ width: SIZE, height: SIZE }}
    />
  );
}
