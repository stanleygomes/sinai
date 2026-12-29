import { INSTALL, REPO } from "../data";
import { useCopy } from "../hooks";
import { btnPrimary, Prompt, Reveal, Title } from "./ui";

const link = "font-semibold text-ink underline decoration-line underline-offset-4 hover:decoration-current";

export function Install() {
  const { state, copy } = useCopy();
  return (
    <section id="install" className="border-t border-line bg-card px-5 pt-24 pb-32 lg:pt-32">
      <div className="mx-auto max-w-6xl">
        <Reveal>
          <Prompt cmd="cd /mount/sinai" />
          <Title className="text-ink sm:text-8xl">Come on up</Title>
          <p className="mt-6 max-w-xl text-lg leading-relaxed">It asks for root, because it creates the user that keeps your passwords. Read the script before you run it.</p>
          <div className="mt-10 flex flex-col gap-3 rounded-lg border border-control bg-balloon p-3 sm:flex-row sm:items-center">
            <code tabIndex={0} aria-label="Install command" className="min-w-0 grow overflow-x-auto px-3 py-2 font-mono whitespace-nowrap text-ink">
              <span className="text-accent select-none">❯ </span>
              {INSTALL}
            </code>
            <button type="button" className={btnPrimary} onClick={() => copy(INSTALL)}>
              <span aria-live="polite">{state === "copied" ? "Copied" : state === "failed" ? "Select and copy" : "Copy"}</span>
            </button>
          </div>
        </Reveal>
        <Reveal className="mt-10 grid gap-6 sm:grid-cols-2">
          <p className="max-w-md">
            You need Linux with systemd, on x86_64 or arm64. Run it again to update: your connections, passwords and history stay.
          </p>
          <p className="max-w-md">
            Sinai is in alpha. Expect rough edges, and please{" "}
            <a className={link} href={`${REPO}/issues`}>
              report them
            </a>
            .
          </p>
        </Reveal>
        <footer className="mt-24 flex flex-wrap justify-between gap-x-10 gap-y-3 border-t border-line pt-6 text-sm text-soft">
          <p className="max-w-xl">Built with Go. The data shown here is made up. Database names and logos belong to their owners.</p>
          <p>
            <a className={link} href={REPO}>
              GitHub
            </a>{" "}
            · MIT
          </p>
        </footer>
      </div>
    </section>
  );
}
