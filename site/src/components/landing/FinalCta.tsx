import { ArrowRightIcon, GithubLogoIcon } from "@phosphor-icons/react/dist/ssr";
import { Button } from "../site/Button";
import { AsciiSwirl } from "./AsciiSwirl";
import { LogoMark } from "../site/Logo";
import { Reveal } from "../site/Reveal";
import { REPO_URL } from "@/lib/site";

export function FinalCta() {
  return (
    <section aria-labelledby="cta-title" className="px-4 pb-24 md:px-6 md:pb-32">
      <Reveal className="relative mx-auto max-w-6xl overflow-hidden rounded-3xl border border-line bg-ink px-6 py-24 text-center md:py-40">
        <AsciiSwirl className="opacity-70" />
        <div aria-hidden="true" className="absolute top-1/2 left-1/2 h-96 w-[min(44rem,100%)] -translate-x-1/2 -translate-y-1/2 rounded-full bg-black/70 blur-3xl" />
        <div className="relative flex flex-col items-center">
          <span className="[animation:float-y_5s_var(--ease-larp)_infinite]">
            <LogoMark className="size-12" />
          </span>
          <h2 id="cta-title" className="mt-8 max-w-[680px] text-hero heading-4 md:heading-2">
            Give it a task
            <br />
            and watch every step
          </h2>
          <p className="mt-4 max-w-[680px] body-3 text-fg-muted">
            Build it in one command and run it on a local model with no API key. Every hook starts in shadow mode, so nothing acts until you turn it on.
          </p>
          <div className="mt-8 flex w-full flex-col items-center justify-center gap-3 sm:flex-row">
            <Button href="/docs/quick-start" className="max-sm:w-full">
              Install L.A.R.P.
              <ArrowRightIcon className="size-4" weight="bold" />
            </Button>
            <Button href={REPO_URL} variant="secondary" className="max-sm:w-full">
              <GithubLogoIcon className="size-4" weight="fill" />
              View on GitHub
            </Button>
          </div>
        </div>
      </Reveal>
    </section>
  );
}
