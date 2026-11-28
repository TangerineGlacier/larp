import fs from "node:fs";
import path from "node:path";
import matter from "gray-matter";
import GithubSlugger from "github-slugger";
import { unified } from "unified";
import remarkParse from "remark-parse";
import remarkGfm from "remark-gfm";
import remarkRehype from "remark-rehype";
import rehypeStringify from "rehype-stringify";
import rehypePrettyCode from "rehype-pretty-code";
import { visit } from "unist-util-visit";
import type { Root, Element, ElementContent } from "hast";
import { REPO_URL } from "./site";

export type DocHeading = { depth: 3 | 4; text: string; id: string };

export type DocSection = {
  number: number;
  title: string; // display title, backticks stripped
  rawTitle: string; // as written, may contain `code`
  slug: string;
  group: string;
  markdown: string; // body without the h2
  headings: DocHeading[];
  summary: string;
};

export const GROUPS: { name: string; sections: number[] }[] = [
  { name: "Get started", sections: [1, 2, 3, 4, 5] },
  { name: "Use it", sections: [6, 7, 8, 9, 10] },
  { name: "Safety and decisions", sections: [11, 12, 13, 14, 15, 16] },
  { name: "Internals", sections: [17, 18, 19, 20] },
  { name: "Build on it", sections: [21, 22, 23, 24] },
  { name: "Project", sections: [25, 26, 27, 28, 29, 30, 31, 32, 33] },
];

const SLUG_OVERRIDES: Record<number, string> = {
  3: "quick-start",
  4: "cli",
  5: "tui",
  6: "models",
  7: "configuration",
  9: "prompt-and-skills",
  10: "tools",
  14: "routing",
  15: "context",
  16: "subagents",
  18: "agent-loop",
  20: "events",
  21: "rpc",
  22: "extensions",
  23: "go-api",
  24: "workstreams",
  28: "evals",
  29: "roadmap",
  30: "decisions",
  31: "deviations-from-pi",
  33: "documentation-map",
};

/** Plain text of a markdown heading, approximating hast-util-to-string. */
function headingText(md: string) {
  return md
    .replace(/\[([^\]]*)\]\([^)]*\)/g, "$1")
    .replace(/`([^`]*)`/g, "$1")
    .replace(/\*\*([^*]*)\*\*/g, "$1")
    .replace(/\*([^*]*)\*/g, "$1")
    .replace(/\\(.)/g, "$1")
    .trim();
}

type Parsed = {
  intro: string;
  sections: DocSection[];
  /** full document slug -> href on this site */
  anchors: Map<string, string>;
};

let cache: Parsed | null = null;

function parse(): Parsed {
  if (cache) return cache;
  const file = fs.readFileSync(path.join(process.cwd(), "content/documentation.md"), "utf8");
  const { content } = matter(file);
  const lines = content.split("\n");

  const globalSlugger = new GithubSlugger();
  const anchors = new Map<string, string>();
  const sections: DocSection[] = [];
  let intro: string[] = [];
  let current: { header: string; lines: string[] } | null = null;
  const chunks: { header: string; lines: string[] }[] = [];
  let inFence = false;

  for (const line of lines) {
    if (/^\s*```/.test(line)) inFence = !inFence;
    if (!inFence && /^## /.test(line)) {
      current = { header: line.slice(3), lines: [] };
      chunks.push(current);
      continue;
    }
    if (current) current.lines.push(line);
    else intro.push(line);
  }

  // drop the top-level h1 from the intro, and the trailing rule
  intro = intro.filter((l) => !/^# /.test(l));
  // the intro's links: the h1 consumes a slug in the full doc
  globalSlugger.slug(headingText("L.A.R.P. Documentation"));

  for (const chunk of chunks) {
    const fullSlug = globalSlugger.slug(headingText(chunk.header));
    const m = chunk.header.match(/^(\d+)\.\s+(.*)$/);
    if (!m) continue; // "Contents" — replaced by our own navigation
    const number = Number(m[1]);
    const rawTitle = m[2];
    const title = headingText(rawTitle);
    const slug = SLUG_OVERRIDES[number] ?? new GithubSlugger().slug(title);
    const href = `/docs/${slug}`;
    anchors.set(fullSlug, href);

    const localSlugger = new GithubSlugger();
    const headings: DocHeading[] = [];
    let fence = false;
    for (const line of chunk.lines) {
      if (/^\s*```/.test(line)) fence = !fence;
      if (fence) continue;
      const h = line.match(/^(#{3,6})\s+(.*)$/);
      if (!h) continue;
      const text = headingText(h[2]);
      const g = globalSlugger.slug(text);
      const local = localSlugger.slug(text);
      anchors.set(g, `${href}#${local}`);
      const depth = h[1].length;
      if (depth === 3 || depth === 4) headings.push({ depth, text, id: local });
    }

    // strip trailing horizontal rule separators
    const body = chunk.lines.join("\n").replace(/\n-{3,}\s*$/m, "").trim();
    const firstPara = body
      .split(/\n\s*\n/)
      .find((p) => p.trim() && !/^[|#`>-]/.test(p.trim()) && !/^\d+\./.test(p.trim()));
    const summary = firstPara
      ? headingText(firstPara.replace(/\n/g, " ")).replace(/\s+/g, " ").slice(0, 180)
      : "";

    const group = GROUPS.find((g) => g.sections.includes(number))?.name ?? "Project";
    sections.push({ number, title, rawTitle, slug, group, markdown: body, headings, summary });
  }

  cache = { intro: intro.join("\n").replace(/-{3,}\s*$/m, "").trim(), sections, anchors };
  return cache;
}

export function getSections() {
  return parse().sections;
}

export function getSection(slug: string) {
  return parse().sections.find((s) => s.slug === slug);
}

export function getIntro() {
  return parse().intro;
}

/* ---------------- rendering ---------------- */

function resolveRepoPath(href: string) {
  // links in the doc are relative to docs/
  const [p, hash] = href.split("#");
  const parts = ["docs", ...p.split("/")];
  const out: string[] = [];
  for (const part of parts) {
    if (part === "..") out.pop();
    else if (part && part !== ".") out.push(part);
  }
  const isDir = p.endsWith("/");
  return `${REPO_URL}/${isDir ? "tree" : "blob"}/main/${out.join("/")}${hash ? `#${hash}` : ""}`;
}

function rehypeDocs(options: { anchors: Map<string, string>; currentHref: string; collect: DocHeading[] }) {
  return (tree: Root) => {
    const local = new GithubSlugger();
    visit(tree, "element", (node: Element, index, parent) => {
      // heading ids, matching the slugs computed in parse()
      if (/^h[3-6]$/.test(node.tagName)) {
        const text = textOf(node);
        const id = local.slug(text);
        node.properties = { ...node.properties, id };
        if (node.tagName === "h3" || node.tagName === "h4") {
          options.collect.push({ depth: node.tagName === "h3" ? 3 : 4, text, id });
        }
        node.children = [
          {
            type: "element",
            tagName: "a",
            properties: { href: `#${id}`, className: ["heading-anchor"] },
            children: node.children,
          },
        ];
        return "skip";
      }
      if (node.tagName === "a") {
        const href = String(node.properties?.href ?? "");
        if (href.startsWith("#")) {
          const target = options.anchors.get(href.slice(1));
          if (target) {
            node.properties!.href = target.startsWith(options.currentHref + "#")
              ? target.slice(options.currentHref.length)
              : target;
          }
        } else if (/^https?:/.test(href)) {
          node.properties!.target = "_blank";
          node.properties!.rel = ["noreferrer"];
        } else if (href) {
          node.properties!.href = resolveRepoPath(href);
          node.properties!.target = "_blank";
          node.properties!.rel = ["noreferrer"];
        }
      }
      if (node.tagName === "table" && parent && typeof index === "number") {
        const wrap: Element = {
          type: "element",
          tagName: "div",
          properties: { className: ["table-wrap"] },
          children: [node],
        };
        (parent.children as ElementContent[])[index] = wrap;
        return "skip";
      }
    });
  };
}

function textOf(node: ElementContent | Element): string {
  if (node.type === "text") return node.value;
  if (node.type === "element") return node.children.map((c) => textOf(c)).join("");
  return "";
}

export async function renderMarkdown(markdown: string, currentHref: string) {
  const { anchors } = parse();
  const collect: DocHeading[] = [];
  const file = await unified()
    .use(remarkParse)
    .use(remarkGfm)
    .use(remarkRehype)
    .use(rehypeDocs, { anchors, currentHref, collect })
    .use(rehypePrettyCode, {
      theme: "dracula",
      keepBackground: false,
      defaultLang: { block: "plaintext", inline: "plaintext" },
      bypassInlineCode: true,
    })
    .use(rehypeStringify)
    .process(markdown);
  return { html: String(file), headings: collect };
}

export async function highlight(code: string, lang: string) {
  const { html } = await renderMarkdown("```" + lang + "\n" + code + "\n```", "/");
  return html;
}
