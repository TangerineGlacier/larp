import type { MetadataRoute } from "next";
import { getSections } from "@/lib/docs";
import { SITE_URL } from "@/lib/site";

export default function sitemap(): MetadataRoute.Sitemap {
  return [
    { url: SITE_URL, priority: 1 },
    { url: `${SITE_URL}/docs`, priority: 0.9 },
    ...getSections().map((s) => ({ url: `${SITE_URL}/docs/${s.slug}`, priority: 0.7 })),
    { url: `${SITE_URL}/privacy`, priority: 0.2 },
    { url: `${SITE_URL}/terms`, priority: 0.2 },
  ];
}
