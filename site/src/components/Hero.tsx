import { useEffect, useRef } from "react";
import { INSTALL, REPO } from "../data";
import { useCopy } from "../hooks";
import { Mountain } from "./Mountain";
import { btnPrimary, btnSecondary, Cursor, Pane } from "./ui";

/** A janela deita no começo e fica em pé conforme a página rola. */
function useTilt() {
  const ref = useRef<HTMLDivElement>(null);
  useEffect(() => {
    let frame = 0;
    const update = () => {
      frame = 0;
      ref.current?.style.setProperty("--tilt", String(Math.max(0, 1 - scrollY / 420)));
    };
    const onScroll = () => {
      frame ||= requestAnimationFrame(update);
    };
    update();
    addEventListener("scroll", onScroll, { passive: true });
    return () => {
      cancelAnimationFrame(frame);
      removeEventListener("scroll", onScroll);
    };
  }, []);
  return ref;
}

export function Hero() {
  const tilt = useTilt();
  const text = useRef<HTMLDivElement>(null);
  const { state, copy } = useCopy();
  return (
    <section id="mountain" className="relative overflow-hidden px-5 pt-28 pb-20 sm:pt-32">
      <Mountain text={text} />
      <div ref={text} className="relative mx-auto max-w-3xl text-center">
        <h1 className="animate-rise font-display text-5xl leading-[0.98] font-medium tracking-tight text-balance text-ink [animation-delay:900ms] sm:text-8xl">
          Where the tables came down
          <Cursor />
        </h1>
        <p className="mx-auto mt-7 max-w-xl animate-rise text-lg leading-relaxed text-pretty [animation-delay:1100ms]">
          Give your AI agent the database, not the password. It reads what you allow, asks before it changes anything, and everything is written down.
        </p>
        <div className="mt-8 flex animate-rise flex-col justify-center gap-3 [animation-delay:1300ms] sm:flex-row">
          <a className={btnSecondary} href={REPO}>
            Read the source
          </a>
          <button type="button" className={btnPrimary} onClick={() => copy(INSTALL)}>
            <span aria-live="polite">
              {state === "copied" ? "Copied. Paste it in a terminal" : state === "failed" ? "Copy failed, see Install below" : "Copy the install command"}
            </span>
          </button>
        </div>
      </div>
      <div className="relative mx-auto mt-14 max-w-4xl animate-rise [animation-delay:1500ms]">
        <div ref={tilt} className="tilt">
          <Pane title="your agent" right={<span className="pr-3 text-xs">a real session, with invented data</span>} className="shadow-window">
            <div className="space-y-5 p-5 text-left leading-7 sm:p-8 sm:text-base">
              <p className="rounded bg-muted px-3 py-1 text-ink">
                <span className="text-soft">❯</span> Which customers have no city in the shop database? Set the city of Davi Rocha to Faro.
              </p>
              <p className="px-3 text-soft">Called sinai 5 times</p>
              <p className="px-3">
                <span className="text-ink">●</span> Davi Rocha (id 4) is the only customer missing a city, and my change to Faro waits as request 5 until someone
                runs <span className="text-accent">sudo sinai approve 5</span>.
              </p>
              <p className="px-3">
                <span className="text-moss">●</span> Davi Rocha's city is now set to Faro. Request 5 was approved and updated exactly one row.
                <Cursor />
              </p>
            </div>
          </Pane>
        </div>
      </div>
    </section>
  );
}
