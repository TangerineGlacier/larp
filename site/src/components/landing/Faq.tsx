import { PlusIcon } from "@phosphor-icons/react/dist/ssr";
import { Reveal } from "../site/Reveal";
import { SectionHeader } from "./SectionHeader";
import { FAQ } from "./faqData";

export function Faq() {
  const schema = {
    "@context": "https://schema.org",
    "@type": "FAQPage",
    mainEntity: FAQ.map((f) => ({ "@type": "Question", name: f.q, acceptedAnswer: { "@type": "Answer", text: f.a } })),
  };
  return (
    <section id="faq" aria-labelledby="faq-title" className="border-t border-line px-4 py-24 md:px-6 md:py-32">
      <script type="application/ld+json" dangerouslySetInnerHTML={{ __html: JSON.stringify(schema) }} />
      <div className="mx-auto grid max-w-6xl gap-12 lg:grid-cols-[1fr_1.5fr]">
        <SectionHeader
          id="faq-title"
          eyebrow="FAQ"
          title={
            <>
              Questions people ask
              <br />
              before the first run
            </>
          }
          body="If yours is missing, the documentation covers every flag, file and event."
        />
        <div className="space-y-2">
          {FAQ.map((f, i) => (
            <Reveal key={f.q} delay={Math.min(i * 40, 240)}>
              <details className="group rounded-xl border border-line bg-surface-2 transition-colors duration-300 ease-larp open:border-line-strong hover:border-line-strong">
                <summary className="flex cursor-pointer list-none items-center justify-between gap-4 rounded-xl p-4 title-3 text-fg [&::-webkit-details-marker]:hidden">
                  {f.q}
                  <PlusIcon className="size-4 shrink-0 text-fg-subtle transition-transform duration-500 ease-larp group-open:rotate-45" weight="bold" />
                </summary>
                <p className="px-4 pb-4 body-6 text-fg-muted group-open:anim-rise">{f.a}</p>
              </details>
            </Reveal>
          ))}
        </div>
      </div>
    </section>
  );
}
