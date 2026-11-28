"use client";
import Link from "next/link";
import { usePathname } from "next/navigation";
import { useEffect, useState } from "react";
import { GithubLogoIcon, ArrowUpRightIcon } from "@phosphor-icons/react/dist/ssr";
import { Logo } from "./Logo";
import { NAV_LINKS, REPO_URL } from "@/lib/site";

export function Nav() {
  const pathname = usePathname();
  const [open, setOpen] = useState(false);
  const [hash, setHash] = useState("");
  const [scrolled, setScrolled] = useState(false);

  useEffect(() => setOpen(false), [pathname]);

  useEffect(() => {
    document.documentElement.style.overflow = open ? "hidden" : "";
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open]);

  // Which landing section is in view, without a scroll listener
  useEffect(() => {
    if (pathname !== "/") return;
    const ids = ["features", "how", "numbers", "team"];
    const els = ids.map((id) => document.getElementById(id)).filter(Boolean) as HTMLElement[];
    const io = new IntersectionObserver(
      (entries) => {
        for (const e of entries) if (e.isIntersecting) setHash(`#${e.target.id}`);
      },
      { rootMargin: "-45% 0px -50% 0px" },
    );
    els.forEach((el) => io.observe(el));
    const top = document.getElementById("top");
    const topIo = new IntersectionObserver(([e]) => {
      setScrolled(!e.isIntersecting);
      if (e.isIntersecting) setHash("");
    });
    if (top) topIo.observe(top);
    return () => {
      io.disconnect();
      topIo.disconnect();
    };
  }, [pathname]);

  const isActive = (href: string) => {
    if (href === "/docs") return pathname.startsWith("/docs");
    if (href.startsWith("/#")) return pathname === "/" && hash === href.slice(1);
    return pathname === href;
  };

  return (
    <>
      <header className="pointer-events-none fixed inset-x-0 top-0 z-50 flex justify-center px-4 pt-4">
        <nav
          aria-label="Main"
          className={`pointer-events-auto flex w-full max-w-max items-center gap-2 rounded-2xl border p-2 backdrop-blur-xl transition-[background-color,border-color] duration-500 ease-larp max-md:w-full max-md:max-w-none max-md:justify-between ${
            scrolled || pathname !== "/" ? "border-line-strong bg-[#181818]/75" : "border-line bg-[#181818]/50"
          }`}
        >
          <Link href="/" className="rounded-lg px-2 py-1" aria-label="L.A.R.P. home">
            <Logo />
          </Link>
          <ul className="hidden items-center md:flex">
            {NAV_LINKS.map((l) => (
              <li key={l.href}>
                <Link
                  href={l.href}
                  aria-current={isActive(l.href) ? "page" : undefined}
                  className={`relative block rounded-lg px-3 py-2 title-4 transition-colors duration-300 ease-larp hover:bg-surface-4 hover:text-fg ${
                    isActive(l.href) ? "text-fg" : "text-fg-muted"
                  }`}
                >
                  {l.label}
                  <span
                    className={`absolute inset-x-3 bottom-1 h-px origin-left bg-sunset transition-[transform,opacity] duration-500 ease-larp ${
                      isActive(l.href) ? "scale-x-100 opacity-100" : "scale-x-0 opacity-0"
                    }`}
                  />
                </Link>
              </li>
            ))}
          </ul>
          <div className="flex items-center gap-2">
            <a
              href={REPO_URL}
              target="_blank"
              rel="noreferrer"
              className="group inline-flex items-center gap-2 rounded-lg bg-fg px-3 py-2 button-sm text-black transition-[transform,background-color] duration-300 ease-larp hover:-translate-y-0.5 hover:bg-white active:scale-[0.98]"
            >
              <GithubLogoIcon className="size-4" weight="fill" />
              <span className="max-[360px]:sr-only">GitHub</span>
              <ArrowUpRightIcon className="size-3 transition-transform duration-300 ease-larp group-hover:-translate-y-0.5 group-hover:translate-x-0.5" weight="bold" />
            </a>
            <button
              type="button"
              className="relative grid size-10 place-items-center rounded-lg text-fg transition-colors duration-300 ease-larp hover:bg-surface-4 md:hidden"
              aria-expanded={open}
              aria-controls="mobile-menu"
              aria-label={open ? "Close menu" : "Open menu"}
              onClick={() => setOpen((o) => !o)}
            >
              <span
                className={`absolute h-0.5 w-4 rounded-full bg-current transition-transform duration-500 ease-larp ${
                  open ? "rotate-45" : "-translate-y-1"
                }`}
              />
              <span
                className={`absolute h-0.5 w-4 rounded-full bg-current transition-transform duration-500 ease-larp ${
                  open ? "-rotate-45" : "translate-y-1"
                }`}
              />
            </button>
          </div>
        </nav>
      </header>

      <div
        id="mobile-menu"
        className={`fixed inset-0 z-40 bg-black/90 backdrop-blur-2xl transition-opacity duration-500 ease-larp md:hidden ${
          open ? "opacity-100" : "pointer-events-none opacity-0"
        }`}
        aria-hidden={!open}
        inert={!open}
      >
        <ul className="flex h-full flex-col justify-center gap-2 px-6">
          {[{ href: "/", label: "Home" }, ...NAV_LINKS].map((l, i) => (
            <li
              key={l.href}
              className="transition-[transform,opacity] duration-500 ease-larp"
              style={{
                transitionDelay: open ? `${Math.min(i * 60, 400)}ms` : "0ms",
                transform: open ? "none" : "translateY(24px)",
                opacity: open ? 1 : 0,
              }}
            >
              <Link
                href={l.href}
                onClick={() => setOpen(false)}
                aria-current={(l.href === "/" ? pathname === "/" && !hash : isActive(l.href)) ? "page" : undefined}
                className="flex items-center justify-between rounded-xl px-3 py-3 heading-4 text-fg-muted transition-colors duration-300 ease-larp aria-[current=page]:text-fg hover:bg-surface-3 hover:text-fg"
              >
                {l.label}
                <span className="caption-4 font-mono text-fg-subtle">0{i + 1}</span>
              </Link>
            </li>
          ))}
        </ul>
      </div>
    </>
  );
}
