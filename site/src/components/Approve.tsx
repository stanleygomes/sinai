import { type ReactNode, useState } from "react";
import { btn, btnPrimary, btnSecondary, Pane, Prompt, Reveal, Title } from "./ui";

type Step = "start" | "refused" | "asked" | "reading" | "ran" | "rejected";
const btnDanger = `${btn} border-danger bg-danger text-on-ink hover:opacity-90`;

const Line = ({ who, children }: { who: "agent" | "you"; children: ReactNode }) => (
  <p className="animate-line text-ink">
    <span className={who === "you" ? "text-accent" : "text-moss"}>{who} ❯</span> {children}
  </p>
);
const Out = ({ children, tone = "text-body" }: { children: ReactNode; tone?: string }) => <p className={`animate-line whitespace-pre-wrap ${tone}`}>{children}</p>;

const SAYS: Record<Step, string> = {
  start: "You are the agent. You want the cancelled orders gone.",
  refused: "The way to read does not write. There is another way in.",
  asked: "Nothing changed. Now you are the person.",
  reading: "This is the whole statement, and it runs once, exactly like this.",
  ran: "It ran, and the agent got the result.",
  rejected: "Nothing changed, and the agent was told.",
};

/** O caminho de uma mudança, com as frases do programa. Não há banco aqui. */
export function Approve() {
  const [step, setStep] = useState<Step>("start");
  const after = (...steps: Step[]) => steps.includes(step);
  const go = (label: string, to: Step, style = btnSecondary) => (
    <button key={label} type="button" className={style} onClick={() => setStep(to)}>
      {label}
    </button>
  );
  const actions: Record<Step, ReactNode> = {
    start: go("Delete with query", "refused", btnDanger),
    refused: go("Use execute", "asked", btnDanger),
    asked: go("sudo sinai approve 7", "reading", btnPrimary),
    reading: [go("yes", "ran", btnDanger), go("reject", "rejected")],
    ran: go("Start over", "start"),
    rejected: go("Start over", "start"),
  };
  return (
    <section id="approve" className="mx-auto grid max-w-6xl items-center gap-12 px-5 py-24 lg:grid-cols-[5fr_6fr] lg:py-32">
      <Reveal>
        <Prompt cmd="sudo sinai approve 7" />
        <Title>Thou shalt not drop production</Title>
        <p className="mt-6 max-w-md text-lg leading-relaxed">
          A change becomes a request with a number. You read the statement, and your own password lets it run. There is no --yes to be found.
        </p>
        <p className="mt-5 max-w-md text-[15px] leading-relaxed">
          Requests expire in 15 minutes, and die if you change the connection or the permission.
        </p>
      </Reveal>
      <Reveal>
        <Pane
          className="shadow-pop !border-danger/60"
          title={<span className="text-ink">shop</span>}
          right={
            <span className="mr-3 flex items-center gap-2 text-xs text-danger">
              <span aria-hidden="true" className="size-2 rounded-full bg-danger" /> Production
            </span>
          }
        >
          <div className="min-h-80 space-y-3 p-4 leading-6">
            {step === "start" && <Out tone="text-soft">{"6 rows in orders\n1 of them is cancelled"}</Out>}
            {after("refused", "asked", "reading", "ran", "rejected") && (
              <>
                <Line who="agent">query: delete from orders where status = 'cancelled'</Line>
                <Out tone="text-danger">query only reads, and this does more (change); to change data, use execute</Out>
              </>
            )}
            {after("asked", "reading", "ran", "rejected") && (
              <>
                <Line who="agent">execute: delete from orders where status = 'cancelled'</Line>
                <Out tone="text-warn">Request 7 is pending: nothing changed yet.</Out>
              </>
            )}
            {after("reading", "ran") && (
              <>
                <Line who="you">sudo sinai approve 7</Line>
                <Out>{"Request 7, from ana (zsh > claude)\nOn shop, PRODUCTION\n\n    delete from orders where status = 'cancelled'\n\nRun it? Type yes:"}</Out>
              </>
            )}
            {step === "ran" && <Out tone="text-moss">done, 1 row</Out>}
            {step === "rejected" && (
              <>
                <Line who="you">sudo sinai reject 7</Line>
                <Out>Request 7 refused.</Out>
              </>
            )}
          </div>
          <div aria-live="polite" className="flex min-h-20 flex-wrap items-center justify-between gap-3 border-t border-line bg-balloon p-4 font-sans">
            <p className="max-w-60 text-[15px] text-ink">{SAYS[step]}</p>
            <span className="flex flex-wrap gap-3">{actions[step]}</span>
          </div>
        </Pane>
      </Reveal>
    </section>
  );
}
