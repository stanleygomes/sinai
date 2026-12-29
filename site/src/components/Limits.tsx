import { LIMITS, REPO } from "../data";
import { Prompt, Reveal, Title } from "./ui";

export function Limits() {
  return (
    <section id="limits" className="mx-auto max-w-6xl px-5 py-24 lg:py-32">
      <Reveal>
        <Prompt cmd="sinai doctor" />
        <Title>Where the mountain ends</Title>
        <p className="mt-6 max-w-xl text-lg leading-relaxed">
          A guard that hides its limits is worse than none. These are ours, and{" "}
          <a className="font-semibold text-ink underline decoration-line underline-offset-4 hover:decoration-current" href={`${REPO}/blob/master/docs/SECURITY.md`}>
            the full account
          </a>{" "}
          has the attacks we test.
        </p>
      </Reveal>
      <Reveal className="mt-12">
        <dl className="grid gap-x-12 gap-y-10 sm:grid-cols-2">
          {LIMITS.map(([name, text]) => (
            <div key={name} className="border-t border-line pt-5">
              <dt className="font-display text-2xl font-medium text-ink">{name}</dt>
              <dd className="mt-2 max-w-md leading-relaxed">{text}</dd>
            </div>
          ))}
        </dl>
      </Reveal>
    </section>
  );
}
