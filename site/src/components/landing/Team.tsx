import { Reveal } from "../site/Reveal";
import { SectionHeader } from "./SectionHeader";

const TEAM = [
  { name: "Sreevatsan", tile: "#a78bfa" },
  { name: "Vyoman", tile: "#c084fc" },
  { name: "Nishumb", tile: "#e879f9" },
  { name: "Mikhail", tile: "#f472b6" },
  { name: "Tejas", tile: "#fda4af" },
];

function Avatar({ name, tile, i }: { name: string; tile: string; i: number }) {
  // a small ASCII mosaic seeded by the name, so every avatar is distinct
  const seed = [...name].reduce((a, c) => a * 31 + c.charCodeAt(0), 7);
  const ramp = " ·░▒▓";
  const rows = Array.from({ length: 6 }, (_, y) =>
    Array.from({ length: 10 }, (_, x) => {
      const v = Math.sin(x * 0.9 + seed * 0.13) + Math.cos(y * 1.1 + seed * 0.07) + Math.sin((x + y) * 0.5 + i);
      return ramp[Math.max(0, Math.min(ramp.length - 1, Math.floor(((v + 3) / 6) * ramp.length)))];
    }).join(""),
  );
  return (
    <div className="relative grid aspect-square w-full place-items-center overflow-hidden rounded-xl bg-ink">
      <pre
        aria-hidden="true"
        className="absolute inset-0 grid place-items-center font-mono text-base leading-6 opacity-50 transition-[opacity,transform] duration-500 ease-larp group-hover:scale-110 group-hover:opacity-80"
        style={{ color: tile }}
      >
        {rows.join("\n")}
      </pre>
      <span
        className="relative grid size-16 place-items-center rounded-full heading-5 text-black transition-transform duration-500 ease-larp group-hover:-translate-y-1"
        style={{ background: tile }}
      >
        {name[0]}
      </span>
    </div>
  );
}

export function Team() {
  return (
    <section id="team" aria-labelledby="team-title" className="border-t border-line px-4 py-24 md:px-6 md:py-32">
      <div className="mx-auto max-w-6xl">
        <SectionHeader
          id="team-title"
          eyebrow="Team"
          title={
            <>
              The people building
              <br />
              L.A.R.P.
            </>
          }
          body="Five people porting the ideas in pi to Go, one layer at a time."
        />
        <ul className="mt-16 grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
          {TEAM.map((m, i) => (
            <Reveal as="li" key={m.name} delay={i * 80}>
              <div className="group rounded-2xl border border-line bg-surface-2 p-3 transition-[border-color,transform] duration-500 ease-larp hover:-translate-y-1 hover:border-line-strong">
                <Avatar name={m.name} tile={m.tile} i={i} />
                <p className="mt-3 px-1 pb-1 title-3 text-fg">{m.name}</p>
              </div>
            </Reveal>
          ))}
        </ul>
      </div>
    </section>
  );
}
