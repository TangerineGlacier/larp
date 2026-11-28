import Link from "next/link";
import { ArrowLeftIcon, BookOpenIcon } from "@phosphor-icons/react/dist/ssr";

export default function NotFound() {
  return (
    <section className="mx-auto flex min-h-[80dvh] max-w-2xl flex-col items-center justify-center px-4 pt-24 text-center">
      <div className="w-full rounded-2xl border border-line bg-surface-2 p-6 text-left font-mono caption-5 sm:text-sm">
        <p className="text-fg-subtle">› open the page you asked for</p>
        <p className="mt-2"><span className="text-rose">✕</span> <span className="text-sky">read</span> <span className="text-fg">this/page</span></p>
        <p className="mt-1 pl-4 text-fg-muted">no such file. the path may have moved, or the link is out of date.</p>
        <p className="mt-2 text-fg-subtle">agent_end · reason <span className="text-sunset">not_found</span></p>
      </div>
      <h1 className="mt-12 text-hero heading-3">This page isn&apos;t here</h1>
      <p className="mt-4 body-3 text-fg-muted">Every tool call gets an answer, and this one is a 404.</p>
      <div className="mt-8 flex flex-col gap-3 sm:flex-row">
        <Link href="/" className="inline-flex items-center justify-center gap-2 rounded-lg bg-sunset px-3 py-2 button-md text-black transition-transform duration-300 ease-larp hover:-translate-y-0.5 active:scale-[0.98]">
          <ArrowLeftIcon className="size-4" weight="bold" /> Back home
        </Link>
        <Link href="/docs" className="inline-flex items-center justify-center gap-2 rounded-lg bg-surface-4 px-3 py-2 button-md text-fg transition-transform duration-300 ease-larp hover:-translate-y-0.5 active:scale-[0.98]">
          <BookOpenIcon className="size-4" /> Open the docs
        </Link>
      </div>
    </section>
  );
}
