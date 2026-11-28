import Link from "next/link";
import { ArrowRightIcon } from "@phosphor-icons/react/dist/ssr";
import { Reveal } from "../site/Reveal";
import { SectionHeader } from "./SectionHeader";
import { CountUp } from "./CountUp";
import { BakeoffChart } from "./BarChart";

const stats = [
  { value: 6.1, decimals: 1, suffix: "M", unit: "events per second", note: "Event bus with three subscribers. The enforced budget is 50k.", cmd: "BenchmarkBus" },
  { value: 1.2, decimals: 1, suffix: " ms", unit: "per streaming frame", note: "TUI in a 2,000 message session, down from 176 ms.", cmd: "BenchmarkStreamFrame" },
  { value: 0.19, decimals: 2, suffix: " s", unit: "for a million lines of bash", note: "In 14 MB of memory, with the full output saved to a temp file.", cmd: "TestBashMillionLines" },
  { value: 90, decimals: 0, suffix: " ms", unit: "to read the end of 100 MB", note: "Streamed through a 64 KB buffer with a 3 MB peak heap.", cmd: "TestReadNearEndOf100MBFile" },
];

export function Numbers() {
  return (
    <section id="numbers" aria-labelledby="numbers-title" className="px-4 py-24 md:px-6 md:py-32">
      <div className="mx-auto max-w-6xl">
        <SectionHeader
          id="numbers-title"
          eyebrow="Measured, not promised"
          title={
            <>
              Budgets that fail the build
              <br />
              when they slip
            </>
          }
          body="Measured on an Apple M4. The enforced budgets run in the test suite, and every number below has a command next to it in the docs."
        />

        <div className="mt-16 grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {stats.map((s, i) => (
            <Reveal key={s.cmd} delay={i * 80} className="flex flex-col rounded-2xl border border-line bg-surface-2 p-6">
              <p className="heading-3 text-fg">
                <CountUp to={s.value} decimals={s.decimals} suffix={s.suffix} />
              </p>
              <p className="mt-2 title-4 text-fg">{s.unit}</p>
              <p className="mt-2 flex-1 body-6 text-fg-muted">{s.note}</p>
              <p className="mt-6 truncate font-mono caption-5 text-fg-subtle">{s.cmd}</p>
            </Reveal>
          ))}
        </div>

        <div className="mt-4 grid gap-4 lg:grid-cols-[1.4fr_1fr]">
          <Reveal className="rounded-2xl border border-line bg-surface-2 p-6">
            <h3 className="title-2 text-fg">Auto mode backend bake off</h3>
            <p className="mt-1 body-6 text-fg-muted">
              Tier accuracy over 51 hand labelled calls that reached the classifier.
            </p>
            <div className="mt-6">
              <BakeoffChart />
            </div>
          </Reveal>
          <Reveal delay={100} className="flex flex-col rounded-2xl border border-line bg-surface-2 p-6">
            <p className="heading-1 text-mint">
              <CountUp to={0} />
            </p>
            <h3 className="mt-4 title-2 text-fg">destructive calls let through, in every setup</h3>
            <p className="mt-2 body-6 text-fg-muted">
              Over 233 separate labelled calls, the recommended gate allowed no destructive call and asked nothing you had
              asked for. In the routing eval, the full router matched frontier only on 11 of 12 tasks.
            </p>
            <Link
              href="/docs/evals"
              className="group mt-auto inline-flex w-fit items-center gap-2 pt-6 button-sm text-fg transition-colors duration-300 ease-larp hover:text-sunset"
            >
              Read the eval reports
              <ArrowRightIcon className="size-4 transition-transform duration-300 ease-larp group-hover:translate-x-0.5" weight="bold" />
            </Link>
          </Reveal>
        </div>
      </div>
    </section>
  );
}
