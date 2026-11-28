import Link from "next/link";
import { ArrowLeftIcon } from "@phosphor-icons/react/dist/ssr";

export function LegalPage({ title, updated, children }: { title: string; updated: string; children: React.ReactNode }) {
  return (
    <article className="mx-auto max-w-2xl px-4 pt-32 pb-24 md:px-6">
      <Link href="/" className="inline-flex items-center gap-2 caption-1 text-fg-subtle transition-colors duration-300 ease-larp hover:text-fg">
        <ArrowLeftIcon className="size-4" /> Back home
      </Link>
      <h1 className="mt-8 text-hero heading-3">{title}</h1>
      <p className="mt-2 caption-2 text-fg-subtle">Last updated {updated}</p>
      <div className="doc mt-8">{children}</div>
    </article>
  );
}
