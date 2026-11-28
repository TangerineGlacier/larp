import { ArrowRightIcon, CheckCircleIcon } from "@phosphor-icons/react/dist/ssr";
import { Button } from "../site/Button";
import { CopyButton } from "../site/CopyButton";
import { AsciiPlasma } from "./AsciiPlasma";
import { TerminalDemo } from "./TerminalDemo";

const CLONE = "git clone https://github.com/TangerineGlacier/larp";

export function Hero() {
  return (
    <section id="top" className="relative overflow-hidden px-4 pt-32 pb-24 md:px-6 md:pt-40">
      <div className="absolute inset-x-0 top-0 h-[44rem] opacity-60 md:h-[48rem]">
        <AsciiPlasma className="[mask-image:radial-gradient(ellipse_at_50%_35%,black_15%,transparent_70%)]" />
      </div>
      {/* keeps the headline readable over the plasma */}
      <div aria-hidden="true" className="absolute top-24 left-1/2 h-80 w-[min(48rem,100%)] -translate-x-1/2 rounded-full bg-black/60 blur-3xl" />
      <div className="relative mx-auto flex max-w-6xl flex-col items-center text-center">
        <a
          href="/docs/project-status"
          className="anim-rise group inline-flex items-center gap-2 rounded-full border border-line bg-surface-2 py-1 pr-3 pl-1 caption-4 text-fg-muted transition-colors duration-300 ease-larp hover:border-line-strong hover:text-fg"
        >
          <span className="rounded-full bg-sunset-soft px-2 py-0.5 caption-3 text-sunset">v1.0.0 rc.1</span>
          Contract 2.0.0, subagents and auto mode
          <ArrowRightIcon className="size-3 transition-transform duration-300 ease-larp group-hover:translate-x-0.5" weight="bold" />
        </a>

        <h1 className="anim-rise mt-8 max-w-[680px] text-hero heading-3 sm:heading-2 md:heading-1 [animation-delay:80ms]">
          The coding agent
          <br />
          <span className="text-sunset">that shows its work</span>
        </h1>
        <p className="anim-rise mt-6 max-w-[680px] body-3 text-fg-muted md:title-2 md:font-normal [animation-delay:160ms]">
          L.A.R.P. is a minimal agent harness written in Go. It reads, edits and runs your code, asks before
          anything risky, and streams every step as one typed event stream.
        </p>

        <div className="anim-rise mt-8 flex w-full flex-col items-center justify-center gap-3 sm:flex-row [animation-delay:240ms]">
          <Button href="/docs/quick-start" className="max-sm:w-full">
            Install L.A.R.P.
            <ArrowRightIcon className="size-4" weight="bold" />
          </Button>
          <div className="flex max-w-full items-center gap-2 rounded-lg border border-line bg-surface-2 py-0.5 pr-0.5 pl-3 max-sm:w-full">
            <span className="text-fg-subtle font-mono caption-5">$</span>
            <code className="min-w-0 flex-1 truncate text-left font-mono caption-5 text-fg-muted">{CLONE}</code>
            <CopyButton text={CLONE} label="Copy the clone command" />
          </div>
        </div>

        <p className="anim-rise mt-6 flex items-center gap-2 caption-2 text-fg-subtle [animation-delay:320ms]">
          <CheckCircleIcon className="size-4 shrink-0 text-mint" weight="fill" />
          Tested in CI on Linux, macOS and Windows with the race detector
        </p>

        <div className="anim-pop relative mt-16 w-full max-w-4xl text-left [animation-delay:400ms]">
          <FloatingChip className="-left-24 top-16 [animation-delay:0ms]" dot="bg-iris">
            <b className="text-fg">decision</b> auto: exec, allowed <span className="text-fg-subtle">p=0.93</span>
          </FloatingChip>
          <FloatingChip className="-right-20 top-40 [animation-delay:1.2s]" dot="bg-mint">
            <b className="text-fg">tool_execution_end</b> bash <span className="text-fg-subtle">412ms</span>
          </FloatingChip>
          <FloatingChip className="-left-12 bottom-16 [animation-delay:2.1s]" dot="bg-sunset">
            <b className="text-fg">approval_request</b> go test ./...
          </FloatingChip>
          <TerminalDemo />
        </div>
      </div>
    </section>
  );
}

function FloatingChip({ children, className, dot }: { children: React.ReactNode; className: string; dot: string }) {
  return (
    <div
      aria-hidden="true"
      className={`absolute z-10 hidden items-center gap-2 rounded-lg border border-line-strong bg-[#181818]/90 px-3 py-2 font-mono caption-5 text-fg-muted backdrop-blur-md [animation:float-y_6s_var(--ease-larp)_infinite] xl:flex ${className}`}
    >
      <span className={`size-2 rounded-full ${dot}`} />
      {children}
    </div>
  );
}
