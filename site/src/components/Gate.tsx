import type { ReactNode } from "react";
import { Prompt, Reveal, Title } from "./ui";

const Box = ({ name, who, children, strong }: { name: string; who: string; children: ReactNode; strong?: boolean }) => (
  <div className={`rounded-lg border p-5 ${strong ? "border-accent bg-balloon shadow-pop" : "border-line bg-card"}`}>
    <p className="font-display text-2xl font-medium text-ink">{name}</p>
    <p className="font-mono text-sm text-soft">{who}</p>
    <div className="mt-4 space-y-1.5 text-[15px] leading-relaxed">{children}</div>
  </div>
);

/** O fio entre as caixas: deitado no computador, em pé no celular. */
const Wire = ({ label }: { label: string }) => (
  <div aria-hidden="true" className="flex items-center justify-center gap-2 font-mono text-xs text-soft lg:flex-col">
    {label}
    <span className="text-lg text-accent lg:hidden">↓</span>
    <span className="hidden text-lg text-accent lg:block">⟶</span>
  </div>
);

export function Gate() {
  return (
    <section id="gate" className="mx-auto max-w-6xl px-5 py-24 lg:py-32">
      <Reveal className="grid gap-8 lg:grid-cols-2 lg:items-end">
        <div>
          <Prompt cmd="ls -l /run/sinai" />
          <Title>No one touches the mountain</Title>
        </div>
        <p className="max-w-md text-lg leading-relaxed">
          An agent runs as you, so it can open whatever you can. Sinai keeps the passwords and the rules under another Linux user, behind a service.
        </p>
      </Reveal>
      <Reveal className="mt-14 grid gap-4 lg:grid-cols-[1fr_6rem_1.2fr_6rem_1fr] lg:items-stretch">
        <Box name="Your agent" who="user ana">
          <p>Uses MCP or the command line.</p>
          <p>A changed copy of sinai gets the same answers.</p>
        </Box>
        <Wire label="agent.sock" />
        <Box name="Sinai" who="user sinai" strong>
          <p>Holds the vault, the rules and the history.</p>
          <p>Asks the kernel who is calling. Opens no port.</p>
          <p>Takes orders only from root, on a socket of its own.</p>
        </Box>
        <Wire label="one login" />
        <Box name="Your database" who="user reader">
          <p>Best with a login that can only read, and another for changes.</p>
        </Box>
      </Reveal>
    </section>
  );
}
