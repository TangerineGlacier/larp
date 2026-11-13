// A module-resolution hook for check.mjs. Pi's session manager imports two runtime values from
// "@earendil-works/pi-ai" (getCurrentSystemMessage, uuidv7); everything else it needs is a Node
// built-in or a file in the pi checkout. Rather than installing pi's whole workspace, this maps
// that one specifier to the two source files that define them.
import path from "node:path";
import { pathToFileURL } from "node:url";

const SHIM = "larp-pi-compat:pi-ai";

export async function resolve(specifier, context, next) {
  if (specifier === "@earendil-works/pi-ai") return { url: SHIM, shortCircuit: true };
  return next(specifier, context);
}

export async function load(url, context, next) {
  if (url !== SHIM) return next(url, context);
  const src = pathToFileURL(path.join(process.env.PI_DIR, "packages/ai/src")).href;
  return {
    format: "module",
    shortCircuit: true,
    source:
      `export { getCurrentSystemMessage } from "${src}/utils/transcript.ts";\n` +
      `export { uuidv7 } from "${src}/utils/uuid.ts";\n`,
  };
}
