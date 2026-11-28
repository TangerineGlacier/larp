import { ImageResponse } from "next/og";

export const alt = "L.A.R.P. — the coding agent that shows its work";
export const size = { width: 1200, height: 630 };
export const contentType = "image/png";

const RAMP = " .:-=+*#%@";

export default function OG() {
  // a static ASCII plasma for the card background
  const rows: string[] = [];
  for (let y = 0; y < 24; y++) {
    let line = "";
    for (let x = 0; x < 80; x++) {
      const dx = (x - 40) * 0.5;
      const dy = y - 10;
      const d = Math.sqrt(dx * dx + dy * dy);
      const v = (Math.sin(d * 0.6) + Math.sin(x * 0.15) + Math.sin((x + y) * 0.1) + 3) / 6;
      const fall = Math.max(0, 1 - d / 26);
      line += RAMP[Math.min(RAMP.length - 1, Math.floor(v * fall * RAMP.length * 1.2))];
    }
    rows.push(line);
  }
  return new ImageResponse(
    (
      <div style={{ width: "100%", height: "100%", background: "#000", display: "flex", flexDirection: "column", justifyContent: "flex-end", padding: 72, position: "relative" }}>
        <div style={{ position: "absolute", top: 0, left: 0, right: 0, display: "flex", flexDirection: "column", color: "#d946ef", opacity: 0.45, fontSize: 18, lineHeight: "22px", fontFamily: "monospace", whiteSpace: "pre" }}>
          {rows.map((r, i) => (
            <div key={i} style={{ display: "flex" }}>{r}</div>
          ))}
        </div>
        <div style={{ display: "flex", alignItems: "center", gap: 16 }}>
          <div style={{ width: 56, height: 56, borderRadius: 14, background: "#C084FC", display: "flex", alignItems: "center", justifyContent: "center", color: "#000", fontSize: 30, fontWeight: 700 }}>›_</div>
          <div style={{ color: "#ededed", fontSize: 36, fontWeight: 600 }}>L.A.R.P.</div>
        </div>
        <div style={{ marginTop: 32, fontSize: 72, fontWeight: 600, color: "#ffffff", letterSpacing: -2, lineHeight: 1.05, display: "flex", flexDirection: "column" }}>
          <span>The coding agent</span>
          <span style={{ color: "#f0abfc" }}>that shows its work</span>
        </div>
        <div style={{ marginTop: 24, fontSize: 28, color: "#a3a3a3" }}>A minimal, extensible agent harness in Go on the Charm ecosystem</div>
      </div>
    ),
    size,
  );
}
