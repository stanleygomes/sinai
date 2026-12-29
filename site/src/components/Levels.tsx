import { useState } from "react";
import { type Level, LEVELS, STATEMENTS, type Verdict } from "../data";
import { Prompt, Reveal, Title } from "./ui";

const LOOK: Record<Verdict, [mark: string, text: string, style: string]> = {
  runs: ["✓", "runs", "text-moss"],
  waits: ["…", "waits for you", "text-warn"],
  denied: ["✕", "denied", "text-danger"],
};

export function Levels() {
  const [level, setLevel] = useState<Level>("approval");
  return (
    <section id="levels" className="border-y border-line bg-card py-24 lg:py-32">
      <div className="mx-auto grid max-w-6xl gap-12 px-5 lg:grid-cols-[5fr_7fr] lg:gap-16">
        <Reveal>
          <Prompt cmd={`sudo sinai allow ana shop ${level}`} />
          <Title>How high may it climb?</Title>
          <p className="mt-6 max-w-md text-lg leading-relaxed">You choose a level for each user on each connection. What nobody allowed does not even show up.</p>
          <div className="mt-8 space-y-3">
            {LEVELS.map(([name, text]) => (
              <button
                key={name}
                type="button"
                aria-pressed={name === level}
                onClick={() => setLevel(name)}
                className="block w-full rounded-md border border-line bg-page px-5 py-3.5 text-left transition-colors hover:border-control aria-pressed:border-accent aria-pressed:bg-balloon"
              >
                <span className="font-mono font-medium text-ink">{name}</span>
                <span className="block text-[15px]">{text}</span>
              </button>
            ))}
          </div>
        </Reveal>
        <Reveal>
          <ul aria-live="polite" className="border-t border-line font-mono text-sm sm:text-[15px]">
            {STATEMENTS.map(([sql, verdicts]) => {
              const [mark, text, style] = LOOK[verdicts[level]];
              return (
                <li key={sql} className="flex min-h-20 flex-wrap items-center justify-between gap-x-6 gap-y-1 border-b border-line py-4">
                  <span className="text-ink">{sql}</span>
                  <span key={level} className={`animate-line font-medium ${style}`}>
                    {mark} {text}
                  </span>
                </li>
              );
            })}
          </ul>
          <p className="mt-6 text-[15px] leading-relaxed">
            No WHERE means every row, so that delete counts as destructive. A statement Sinai does not recognize is never taken as a read.
          </p>
        </Reveal>
      </div>
    </section>
  );
}
