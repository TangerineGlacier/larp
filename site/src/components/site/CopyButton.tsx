"use client";
import { useState } from "react";
import { CheckIcon, CopyIcon } from "@phosphor-icons/react/dist/ssr";

export function CopyButton({ text, label = "Copy command", className = "" }: { text: string; label?: string; className?: string }) {
  const [state, setState] = useState<"idle" | "copied" | "failed">("idle");
  return (
    <button
      type="button"
      aria-label={state === "copied" ? "Copied" : label}
      onClick={async () => {
        try {
          await navigator.clipboard.writeText(text);
          setState("copied");
        } catch {
          setState("failed");
        }
        setTimeout(() => setState("idle"), 1600);
      }}
      className={`relative grid size-8 place-items-center rounded-md text-fg-subtle transition-[color,background-color,transform] duration-300 ease-larp hover:bg-surface-4 hover:text-fg active:scale-[0.98] ${className}`}
    >
      {state === "copied" ? <CheckIcon className="size-4 text-mint anim-pop" weight="bold" /> : <CopyIcon className="size-4" />}
      <span className="sr-only" aria-live="polite">
        {state === "copied" ? "Copied to clipboard" : state === "failed" ? "Copy failed. Select the text and copy it by hand." : ""}
      </span>
    </button>
  );
}
