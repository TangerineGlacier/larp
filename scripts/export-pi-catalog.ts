// Export pi's model catalog to core/catalog/models.json (CORE-082).
//
//   node scripts/export-pi-catalog.ts            # from the repository root
//
// pi generates its catalog at build time from live sources (models.dev, OpenRouter, Vercel), so a
// pi checkout has no catalog data. The published @earendil-works/pi-ai package does: this script
// downloads the pinned release, checks the npm sha512 below, extracts only
// package/dist/providers/data/*.json, checks every file against the release's own SHA-256 manifest,
// and keeps the chat models the way pi's flattenChatModelCatalog does (entries of type "chat",
// keyed by id). Nothing from the package is executed: it is read as data.
//
// To refresh: set PI_AI_VERSION and PI_AI_INTEGRITY to a newer release (`npm view
// @earendil-works/pi-ai@<v> dist.integrity`), run the script, review the diff, and run the Go tests.

import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

// The release closest to the pinned pi commit ab74d4624 (v1.5.2 is b4afdddf4, its parent release).
const PI_AI_VERSION = "1.5.2";
const PI_AI_INTEGRITY = "sha512-2tWPSnV3qzfiDIY3aWluBag3vC++Vs+VsXt/UquSU5onPMohPih72FUhIhaqmDdMYubOgB3Byl9uF4Vk40JLvQ==";
const OUT = "core/catalog/models.json";

// The fields larp keeps: pi's Model JSON as contract.ModelInfo reads it, plus baseUrl and the
// thinking-level map for later use.
const KEEP = ["id", "name", "api", "provider", "baseUrl", "reasoning", "input", "cost", "contextWindow", "maxTokens", "thinkingLevelMap"];

type Model = Record<string, unknown> & { id: string; provider: string; type?: string };

async function main(): Promise<void> {
	const url = `https://registry.npmjs.org/@earendil-works/pi-ai/-/pi-ai-${PI_AI_VERSION}.tgz`;
	const res = await fetch(url);
	if (!res.ok) throw new Error(`${url}: HTTP ${res.status}`);
	const tgz = Buffer.from(await res.arrayBuffer());
	const integrity = `sha512-${createHash("sha512").update(tgz).digest("base64")}`;
	if (integrity !== PI_AI_INTEGRITY) throw new Error(`integrity mismatch: got ${integrity}, pinned ${PI_AI_INTEGRITY}`);

	const dir = mkdtempSync(join(tmpdir(), "pi-ai-"));
	try {
		const archive = join(dir, "pi-ai.tgz");
		writeFileSync(archive, tgz);
		execFileSync("tar", ["-xzf", archive, "-C", dir, "package/dist/providers/data"]);
		const data = join(dir, "package/dist/providers/data");
		const manifest = JSON.parse(readFileSync(join(data, ".manifest.json"), "utf8")) as {
			generatedAt: string;
			files: Record<string, string>;
		};

		const models: Model[] = [];
		for (const file of readdirSync(data).filter((f) => f.endsWith(".json") && !f.startsWith(".")).sort()) {
			const raw = readFileSync(join(data, file));
			const sum = createHash("sha256").update(raw).digest("hex");
			if (manifest.files[file] !== sum) throw new Error(`${file}: SHA-256 ${sum} does not match the manifest`);
			const groups = JSON.parse(raw.toString("utf8")) as Record<string, Record<string, Model>>;
			const chat = new Map<string, Model>();
			for (const group of Object.values(groups)) {
				for (const m of Object.values(group)) {
					if (m.type === "chat") chat.set(m.id, m); // a later group wins, as in pi's Object.fromEntries
				}
			}
			for (const m of chat.values()) {
				models.push(Object.fromEntries(KEEP.filter((k) => k in m).map((k) => [k, m[k]])) as Model);
			}
		}
		models.sort((a, b) => a.provider.localeCompare(b.provider) || a.id.localeCompare(b.id));
		const out = {
			source: { package: "@earendil-works/pi-ai", version: PI_AI_VERSION, integrity: PI_AI_INTEGRITY, generatedAt: manifest.generatedAt },
			models,
		};
		writeFileSync(OUT, `${JSON.stringify(out, null, "\t")}\n`);
		console.log(`${OUT}: ${models.length} chat models from ${new Set(models.map((m) => m.provider)).size} providers`);
	} finally {
		rmSync(dir, { recursive: true, force: true });
	}
}

await main();
