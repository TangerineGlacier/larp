import type { Metadata } from "next";
import { LegalPage } from "@/components/site/LegalPage";

export const metadata: Metadata = { title: "Privacy", description: "What this site collects about you: nothing." };

export default function Privacy() {
  return (
    <LegalPage title="Privacy" updated="28 November 2026">
      <p>This site is static documentation for L.A.R.P. It sets no cookies, runs no analytics and has no forms, so it collects nothing about you.</p>
      <p>The site is hosted on Vercel, which may keep standard server logs such as IP addresses and request times to operate and protect the service. Fonts are served from the same domain.</p>
      <h3>The L.A.R.P. software</h3>
      <p>
        The larp binaries run on your machine. The TUI refreshes its model list from models.dev with a plain GET request that carries no key and nothing about you, and you can turn it off with LARP_NO_MODELS_FETCH=1. Your prompts go only to the model provider you choose.
      </p>
    </LegalPage>
  );
}
