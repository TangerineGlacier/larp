import Link from "next/link";
import { notFound } from "next/navigation";
import type { Metadata } from "next";
import { ArrowLeftIcon, ArrowRightIcon, GithubLogoIcon } from "@phosphor-icons/react/dist/ssr";
import { getSection, getSections, renderMarkdown } from "@/lib/docs";
import { Toc } from "@/components/docs/Toc";
import { REPO_URL } from "@/lib/site";

export function generateStaticParams() {
  return getSections().map((s) => ({ slug: s.slug }));
}


export async function generateMetadata({ params }: PageProps<"/docs/[slug]">): Promise<Metadata> {
  const { slug } = await params;
  const s = getSection(slug);
  if (!s) return {};
  return {
    title: s.title,
    description: s.summary || `L.A.R.P. documentation: ${s.title}.`,
    alternates: { canonical: `/docs/${s.slug}` },
  };
}

export default async function DocPage({ params }: PageProps<"/docs/[slug]">) {
  "use cache";
  const { slug } = await params;
  const section = getSection(slug);
  if (!section) notFound();
  const all = getSections();
  const idx = all.findIndex((s) => s.slug === slug);
  const prev = all[idx - 1];
  const next = all[idx + 1];
  const { html, headings } = await renderMarkdown(section.markdown, `/docs/${slug}`);

  return (
    <div className="flex gap-12">
      <article className="min-w-0 max-w-3xl flex-1">
        <nav aria-label="Breadcrumb" className="flex items-center gap-2 caption-4 text-fg-subtle">
          <Link href="/docs" className="transition-colors duration-300 ease-larp hover:text-fg">
            Docs
          </Link>
          <span>/</span>
          <span>{section.group}</span>
        </nav>
        <p className="mt-6 font-mono caption-4 text-sunset">§ {String(section.number).padStart(2, "0")}</p>
        <h1 className="mt-2 text-hero heading-4 md:heading-3">{section.title}</h1>
        <div className="doc mt-8" dangerouslySetInnerHTML={{ __html: html }} />

        <div className="mt-16 flex items-center justify-between gap-4 border-t border-line pt-6">
          <a
            href={`${REPO_URL}/blob/main/docs/DOCUMENTATION.md`}
            target="_blank"
            rel="noreferrer"
            className="inline-flex items-center gap-2 caption-1 text-fg-subtle transition-colors duration-300 ease-larp hover:text-fg"
          >
            <GithubLogoIcon className="size-4" /> Source on GitHub
          </a>
        </div>
        <nav aria-label="Pager" className="mt-6 grid gap-4 sm:grid-cols-2">
          {prev ? (
            <Link href={`/docs/${prev.slug}`} className="group rounded-2xl border border-line p-4 transition-[border-color,background-color] duration-300 ease-larp hover:border-line-strong hover:bg-surface-2">
              <span className="flex items-center gap-2 caption-4 text-fg-subtle">
                <ArrowLeftIcon className="size-3 transition-transform duration-300 ease-larp group-hover:-translate-x-0.5" /> Previous
              </span>
              <span className="mt-1 block title-3 text-fg">{prev.title}</span>
            </Link>
          ) : (
            <span />
          )}
          {next && (
            <Link href={`/docs/${next.slug}`} className="group rounded-2xl border border-line p-4 text-right transition-[border-color,background-color] duration-300 ease-larp hover:border-line-strong hover:bg-surface-2">
              <span className="flex items-center justify-end gap-2 caption-4 text-fg-subtle">
                Next <ArrowRightIcon className="size-3 transition-transform duration-300 ease-larp group-hover:translate-x-0.5" />
              </span>
              <span className="mt-1 block title-3 text-fg">{next.title}</span>
            </Link>
          )}
        </nav>
      </article>
      <Toc headings={headings} />
    </div>
  );
}
