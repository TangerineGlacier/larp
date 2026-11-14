// Opens a session file with pi's own SessionManager and prints what pi makes of it as JSON, so a
// test can compare it with what larp makes of the same file.
//
//   PI_DIR=/path/to/pi node --import ./register.mjs check.mjs session.jsonl
//
// Needs Node >= 22.19 (TypeScript stripping is on by default there). See README.md.
import path from "node:path";
import { pathToFileURL } from "node:url";

const piDir = process.env.PI_DIR;
const file = process.argv[2];
if (!piDir || !file) {
  console.error("usage: PI_DIR=<pi checkout> node --import ./register.mjs check.mjs <session.jsonl>");
  process.exit(2);
}

const { SessionManager } = await import(
  pathToFileURL(path.join(piDir, "packages/coding-agent/src/core/session-manager.ts")).href
);

const text = (content) =>
  typeof content === "string"
    ? content
    : (content ?? [])
        .filter((b) => b.type === "text")
        .map((b) => b.text)
        .join("");

// One short string per message. The Go test builds the same strings from larp's messages.
function describe(m) {
  switch (m.role) {
    case "system":
      return `system:${Object.keys(m.sections ?? {}).join(",")}|${(m.toolsAdded ?? []).map((t) => t.name).join(",")}`;
    case "compactionSummary":
    case "branchSummary":
      return `${m.role}:${m.summary}`;
    case "bashExecution":
      return `bashExecution:${m.command}`;
    default:
      return `${m.role}:${text(m.content)}`;
  }
}

const sm = SessionManager.open(file);
const ctx = sm.buildSessionContext();
const header = sm.getHeader();
console.log(
  JSON.stringify({
    version: header?.version ?? null,
    entryCount: sm.getEntryCount(),
    name: sm.getSessionName() ?? null,
    thinkingLevel: ctx.thinkingLevel,
    model: ctx.model,
    messages: ctx.messages.map(describe),
  }),
);
