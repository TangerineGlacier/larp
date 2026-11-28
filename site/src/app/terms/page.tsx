import type { Metadata } from "next";
import { LegalPage } from "@/components/site/LegalPage";
import { REPO_URL } from "@/lib/site";

export const metadata: Metadata = { title: "Terms", description: "Terms for using this documentation site." };

export default function Terms() {
  return (
    <LegalPage title="Terms" updated="28 November 2026">
      <p>This site documents L.A.R.P. and is provided as is, without warranty of any kind. The documentation describes the software at the time of writing and may lag behind the code.</p>
      <p>
        Use of the software itself is governed by the terms published in the <a href={REPO_URL} target="_blank" rel="noreferrer">repository</a>. The permission layer is not a sandbox: an allowed tool call runs with your privileges, so review what you allow.
      </p>
      <p>Model providers named on this site are trademarks of their owners and are listed only to describe compatibility.</p>
    </LegalPage>
  );
}
