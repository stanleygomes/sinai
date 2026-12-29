import { ENGINES } from "../data";
import { Prompt, Reveal, Title } from "./ui";

export function Databases() {
  return (
    <section id="databases" className="mx-auto max-w-6xl px-5 py-24 lg:py-32">
      <div className="grid gap-8 lg:grid-cols-2 lg:items-end">
        <Reveal>
          <Prompt cmd="sinai connections" />
          <Title>Eight databases, one mountain</Title>
        </Reveal>
        <Reveal>
          <p className="max-w-md text-lg leading-relaxed">
            Each statement is read before it runs. Then each database puts its own lock on the way to read, so one mistake is not enough to let a change through.
          </p>
        </Reveal>
      </div>
      <Reveal className="mt-12">
        <ul className="grid grid-cols-2 border-t border-l border-line sm:grid-cols-4">
          {ENGINES.map(([file, name, lock]) => (
            <li key={file} className="flex min-h-24 items-center gap-3 border-r border-b border-line px-4 font-medium text-ink sm:px-5">
              <span data-engine={file} className="grid size-10 shrink-0 place-items-center rounded-md bg-(--engine)">
                <img src={`/engines/${file}.svg`} alt="" width={26} height={26} loading="lazy" className="size-6.5 invert" />
              </span>
              <span>
                {name}
                <span className="block text-sm font-normal text-soft">{lock}</span>
              </span>
            </li>
          ))}
        </ul>
      </Reveal>
    </section>
  );
}
