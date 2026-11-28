import { GROUPS, getSections } from "@/lib/docs";
import { Sidebar } from "@/components/docs/Sidebar";

export default function DocsLayout({ children }: LayoutProps<"/docs">) {
  const sections = getSections();
  const groups = GROUPS.map((g) => ({
    name: g.name,
    items: sections.filter((s) => g.sections.includes(s.number)).map(({ number, title, slug }) => ({ number, title, slug })),
  }));
  return (
    <div className="mx-auto flex max-w-7xl gap-12 px-4 pt-24 pb-24 md:px-6 lg:pt-32">
      <Sidebar groups={groups} />
      <div className="min-w-0 flex-1">{children}</div>
    </div>
  );
}
