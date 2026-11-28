import { Hero } from "@/components/landing/Hero";
import { Providers } from "@/components/landing/Providers";
import { Problem } from "@/components/landing/Problem";
import { TaglineReveal } from "@/components/landing/TaglineReveal";
import { Features } from "@/components/landing/Features";
import { HowItWorks } from "@/components/landing/HowItWorks";
import { Surfaces } from "@/components/landing/Surfaces";
import { Numbers } from "@/components/landing/Numbers";
import { Team } from "@/components/landing/Team";
import { Faq } from "@/components/landing/Faq";
import { FinalCta } from "@/components/landing/FinalCta";

export default function Home() {
  return (
    <>
      <Hero />
      <Providers />
      <Problem />
      <Features />
      <TaglineReveal />
      <HowItWorks />
      <Surfaces />
      <Numbers />
      <Team />
      <Faq />
      <FinalCta />
    </>
  );
}
