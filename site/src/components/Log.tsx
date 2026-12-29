import { useState } from "react";
import { type Entry, LOG } from "../data";
import { Pane, Prompt, Reveal, Title } from "./ui";

const TONE: Record<Entry["outcome"], string> = { done: "text-moss", pending: "text-warn", denied: "text-danger", started: "text-soft" };
const FILTERS: [name: string, flag: string, takes: (e: Entry) => boolean][] = [
  ["everything", "", () => true],
  ["denied", " --outcome denied", (e) => e.outcome === "denied"],
  ["from MCP", " --via mcp", (e) => e.via === "mcp"],
  ["request 5", " --request 5", (e) => !!e.note?.startsWith("#5")],
];

export function Log() {
  const [at, setAt] = useState(0);
  const [, flag, takes] = FILTERS[at];
  return (
    <section id="log" className="mx-auto max-w-6xl px-5 py-24 lg:py-32">
      <Reveal className="grid gap-8 lg:grid-cols-2 lg:items-end">
        <div>
          <Prompt cmd="sudo sinai log --follow" />
          <Title>It is written</Title>
        </div>
        <p className="max-w-md text-lg leading-relaxed">
          Every call leaves a line: who, from which program, the whole statement and how it ended. A change is written before it runs, and if it cannot be
          written, it does not run.
        </p>
      </Reveal>
      <Reveal className="mt-12">
        <div className="mb-4 flex flex-wrap gap-2">
          {FILTERS.map(([name], i) => (
            <button
              key={name}
              type="button"
              aria-pressed={i === at}
              onClick={() => setAt(i)}
              className="min-h-11 rounded-full border border-control bg-card px-4 text-[15px] text-ink transition-colors hover:bg-muted aria-pressed:border-ink aria-pressed:bg-ink aria-pressed:text-on-ink"
            >
              {name}
            </button>
          ))}
        </div>
        <Pane title={`sudo sinai log${flag}`} className="shadow-pop">
          <ul aria-live="polite" className="min-h-72 divide-y divide-line px-4 py-2">
            {LOG.filter(takes).map((e) => (
              <li key={e.time + e.action + e.outcome} className="flex animate-line flex-wrap gap-x-4 py-2 sm:grid sm:gap-x-5 sm:grid-cols-[5rem_4rem_5rem_9.5rem_1fr]">
                <span className="text-soft">{e.time}</span>
                <span className="text-soft">{e.via}</span>
                <span className="text-ink">{e.action}</span>
                <span className={TONE[e.outcome]}>
                  {e.outcome} {e.note}
                </span>
                <span className="w-full min-w-0 break-words text-body">{e.text}</span>
              </li>
            ))}
          </ul>
        </Pane>
      </Reveal>
    </section>
  );
}
