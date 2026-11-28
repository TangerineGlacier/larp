import { highlight } from "@/lib/docs";
import { SectionHeader } from "./SectionHeader";
import { SurfaceTabs } from "./SurfaceTabs";
import { Reveal } from "../site/Reveal";

const SURFACES = [
  {
    id: "tui",
    label: "Terminal UI",
    blurb: "Markdown replies, syntax highlighted code, edits as diffs, folded thinking, and a footer with context, cost and cache hit ratio. Built on Bubble Tea.",
    lang: "bash",
    href: "/docs/tui",
    code: `larp
/model sonnet:high          # pick a model
/permissions auto           # or shift+tab to cycle
/fork                       # branch from an earlier message
!go vet ./...               # run it yourself, the model sees it
/export                     # save the conversation as Markdown`,
  },
  {
    id: "print",
    label: "Print and JSON",
    blurb: "Non interactive runs for scripts and CI. JSON mode prints every event as a line, and the last line of each run is agent_end.",
    lang: "bash",
    href: "/docs/cli",
    code: `larp -p "fix the failing test"
larp -p --model sonnet:high --mode json "…" | jq .type
larp -p --approve-tty "bump the module to go 1.27"
larp decisions <session>     # decision records as JSON lines
larp replay <session> --policy hooks.json`,
  },
  {
    id: "rpc",
    label: "JSON lines RPC",
    blurb: "Drive the engine from any language over stdin and stdout. Commands follow pi's shape, and approvals arrive as extension_ui_request lines.",
    lang: "json",
    href: "/docs/rpc",
    code: `← {"type":"ready","contractVersion":"2.0.0","capabilities":["prompt","steer","follow_up","abort"]}
→ {"id":"1","type":"prompt","message":"fix the failing test"}
← {"type":"response","id":"1","command":"prompt","success":true,"data":{"disposition":"started","runId":"run_01"}}
← {"type":"agent_start","seq":1,"ts":1792000000001,"runId":"run_01"}
← {"type":"agent_end","seq":57,"reason":"completed"}`,
  },
  {
    id: "go",
    label: "Go API",
    blurb: "Embed the agent in your own program. Every snippet in the docs is a runnable Example test, so it cannot drift from the code.",
    lang: "go",
    href: "/docs/go-api",
    code: `reg := tool.NewRegistry(builtin.All(builtin.Options{})...)
env, _ := execenv.NewLocal(dir)

a, err := agent.New(agent.Options{
    Provider: provider, Tools: reg,
    Env: env, CWD: env.CWD(), Files: execenv.NewTracker(),
})
run, err := a.PromptText(ctx, "Fix the failing test.")
for ev := range run.Events() { /* render */ }
res := run.Wait() // res.Reason, res.FinalMessage, res.Usage`,
  },
];

export async function Surfaces() {
  "use cache";
  const tabs = await Promise.all(SURFACES.map(async (s) => ({ ...s, html: await highlight(s.code, s.lang) })));
  return (
    <section aria-labelledby="surfaces-title" className="px-4 py-24 md:px-6 md:py-32">
      <div className="mx-auto max-w-6xl">
        <SectionHeader
          id="surfaces-title"
          eyebrow="Four ways in"
          title={
            <>
              One engine behind
              <br />
              every surface
            </>
          }
          body="Front ends never assemble agents. app.Open does, so the TUI, print mode, the RPC server and your Go program share the same permission and decision layers."
        />
        <Reveal delay={100} className="mt-12">
          <SurfaceTabs tabs={tabs.map(({ id, label, blurb, html, href }) => ({ id, label, blurb, html, href }))} />
        </Reveal>
      </div>
    </section>
  );
}
