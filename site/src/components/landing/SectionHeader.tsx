import { Reveal } from "../site/Reveal";

export function SectionHeader({
  eyebrow,
  title,
  body,
  id,
  align = "left",
}: {
  eyebrow: string;
  title: React.ReactNode;
  body?: React.ReactNode;
  id?: string;
  align?: "left" | "center";
}) {
  return (
    <Reveal className={align === "center" ? "mx-auto max-w-[680px] text-center" : "max-w-[680px]"}>
      <p className="flex items-center gap-2 font-mono caption-4 uppercase tracking-widest text-sunset max-md:justify-start" style={align === "center" ? { justifyContent: "center" } : undefined}>
        <span className="size-1 rounded-full bg-sunset" />
        {eyebrow}
      </p>
      <h2 id={id} className="mt-4 heading-4 text-fg md:heading-2">
        {title}
      </h2>
      {body && <p className="mt-4 body-3 text-fg-muted md:title-2 md:font-normal">{body}</p>}
    </Reveal>
  );
}
