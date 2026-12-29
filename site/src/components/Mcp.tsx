import { useState } from "react";
import { CONNECT, TOOLS } from "../data";
import { useCopy } from "../hooks";
import { Pane, Prompt, Reveal, Title } from "./ui";

function Connect() {
  const [client, setClient] = useState(0);
  const { state, copy } = useCopy();
  const [, cmd] = CONNECT[client];
  return (
    <Pane
      title={CONNECT.map(([name], i) => (
        <button
          key={name}
          type="button"
          aria-pressed={i === client}
          onClick={() => setClient(i)}
          className="min-h-11 px-1.5 underline-offset-4 transition-colors -outline-offset-4 hover:text-ink aria-pressed:font-medium aria-pressed:text-ink aria-pressed:underline"
        >
          {name}
        </button>
      ))}
      right={
        <button type="button" onClick={() => copy(cmd)} className="min-h-11 rounded-md px-3 font-medium text-accent transition-colors hover:bg-muted">
          <span aria-live="polite">{state === "copied" ? "Copied" : state === "failed" ? "Select it" : "Copy"}</span>
        </button>
      }
    >
      <p className="overflow-x-auto p-4 leading-6 whitespace-nowrap text-ink">
        <span className="text-accent select-none">❯ </span>
        {cmd}
      </p>
    </Pane>
  );
}

export function Mcp() {
  return (
    <section id="mcp" className="border-t border-line py-24 lg:py-32">
      <div className="mx-auto grid max-w-6xl gap-12 px-5 lg:grid-cols-2 lg:gap-16">
        <Reveal className="min-w-0">
          <Prompt cmd="sinai mcp" />
          <Title>Bring your own agent</Title>
          <p className="mt-6 max-w-md text-lg leading-relaxed">
            Any agent that speaks MCP can use Sinai. It gets six tools, and none of them takes a password, shows a host or approves a change.
          </p>
          <div className="mt-8">
            <Connect />
          </div>
        </Reveal>
        <Reveal>
          <dl className="border-t border-line">
            {TOOLS.map(([name, text, asks]) => (
              <div key={name} className="border-b border-line py-4">
                <dt className="flex items-center justify-between gap-2 font-mono text-[15px] font-medium text-ink">
                  {name}
                  {asks && <span className="rounded-full bg-warn-bg px-2.5 py-0.5 text-xs text-warn">may wait for you</span>}
                </dt>
                <dd className="mt-1 text-[15px] leading-relaxed">{text}</dd>
              </div>
            ))}
          </dl>
        </Reveal>
      </div>
    </section>
  );
}
