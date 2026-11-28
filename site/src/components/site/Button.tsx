import Link from "next/link";
import type { ComponentProps, ReactNode } from "react";

const base =
  "inline-flex items-center justify-center gap-2 rounded-lg px-3 py-2 whitespace-nowrap transition-[transform,background-color,color,opacity] duration-300 ease-larp hover:-translate-y-0.5 active:scale-[0.98] active:translate-y-0";

const variants = {
  primary: "bg-sunset text-black hover:bg-[#f78fc6]",
  secondary: "bg-surface-4 text-fg hover:bg-surface-5",
  ghost: "text-fg-muted hover:text-fg hover:bg-surface-3",
};

type Props = { variant?: keyof typeof variants; size?: "md" | "sm"; children: ReactNode; className?: string } & (
  | ({ href: string } & Omit<ComponentProps<typeof Link>, "href" | "className">)
  | ({ href?: undefined } & ComponentProps<"button">)
);

export function Button({ variant = "primary", size = "md", className = "", children, ...rest }: Props) {
  const cls = `${base} ${variants[variant]} ${size === "md" ? "button-md" : "button-sm"} ${className}`;
  if ("href" in rest && rest.href) {
    const { href, ...linkRest } = rest;
    const external = /^https?:/.test(href);
    return (
      <Link href={href} className={cls} {...(external ? { target: "_blank", rel: "noreferrer" } : {})} {...linkRest}>
        {children}
      </Link>
    );
  }
  return (
    <button className={cls} {...(rest as ComponentProps<"button">)}>
      {children}
    </button>
  );
}
