import { useEffect, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { errorText } from "../logic/api";
import type { App } from "../logic/app";
import type { PageProps } from "../logic/pages";
import { typingPause } from "../logic/patterns";
import type { SiteText } from "../logic/text";
import { useEdit } from "../views/edit";
import { Fact } from "../views/fact";
import { Field } from "../views/field";
import { JobPanel, useJob } from "../views/jobs";
import { PageLink } from "../views/link";
import { TextForm, TextPart, type TextWords } from "../views/text";

const words: TextWords = {
  label: "List", hint: "One <patterns>:<address> in each line, such as local.*:news@example.net. The first line that matches a group counts. %s stands for the group's name with dashes for dots, and %% for a percent sign. A line that starts with # is a comment.",
  none: "There is no list, so gonn cannot pass on posts to moderated groups.",
  save: "Save the list", saved: "Saved. It holds for the next post.",
  remove: "Remove the list", question: "Remove the moderators list?",
  cost: "gonn then has no address for any moderated group, and refuses the posts of readers to them. The text is lost, with its comments.",
  removed: "Removed.",
};

/** The addresses of the moderators, what a group gets from them, and the mail server that takes the posts there. */
export function ModeratorsPage({ app }: PageProps) {
  const edit = useEdit<SiteText>(app, "/moderators");
  const { data } = edit.state;
  const text = data && edit.value("text", data.text);
  return (
    <>
      <p>A post to a moderated group goes to its moderator by mail. This list says to which address. Readers can see all of it.</p>
      <TextForm edit={edit} path="/moderators" rows={16} words={words} />
      {data && <Address app={app} present={data.text} edited={text === data.text ? undefined : text} />}
      <MailCheck app={app} />
    </>
  );
}

interface Found {
  /** The address, or why there is none. */
  readonly text: string;
  readonly failed: boolean;
  /** Something else is typed by now. */
  readonly old: boolean;
}

/** Asks for the address of a group in a list, or in the one that gonn uses. `present` is that one: when it changes, the answer may too. */
function useAddress(app: App, group: string, list: string | undefined, present: string): Found | undefined {
  const [found, setFound] = useState<Found>();
  useEffect(() => {
    if (group === "") {
      setFound(undefined);
      return;
    }
    setFound((before) => before && { ...before, old: true });
    const request = new AbortController();
    const show = (text: string, failed: boolean) => !request.signal.aborted && setFound({ text, failed, old: false });
    const timer = setTimeout(() => {
      app.ask<{ text: string }>("/moderators/address", list === undefined ? { group } : { group, text: list }, request.signal)
        .then(({ text }) => show(text.trim(), false), (error: unknown) => show(errorText(error), true));
    }, typingPause);
    return () => {
      clearTimeout(timer);
      request.abort();
    };
  }, [app, group, list, present]);
  return found;
}

function Address({ app, present, edited }: { app: App; present: string; edited: string | undefined }) {
  const [typed, setTyped] = useState("");
  const group = typed.trim();
  const now = useAddress(app, group, undefined, present);
  const then = useAddress(app, edited === undefined ? "" : group, edited, present);
  return (
    <TextPart title="Where does a group's post go?">
      <Field label="Group" hint="Such as local.review. The site need not carry it.">
        {(input) => <input {...input} autocomplete="off" autocapitalize="none" spellcheck={false} value={typed} onInput={(event) => setTyped(event.currentTarget.value)} />}
      </Field>
      <div role="status">
        {now && (
          <dl class="facts">
            <Fact name="With the list in use" value={<Answer found={now} />} />
            {edited !== undefined && <Fact name="With what you typed" value={then ? <Answer found={then} /> : "…"} />}
          </dl>
        )}
      </div>
    </TextPart>
  );
}

function Answer({ found: { text, failed, old } }: { found: Found }) {
  return <bdi class={classes("address", failed && "error", old && "is-old")}>{text}</bdi>;
}

/** The same as gonn mail check, with an address as with --to. */
function MailCheck({ app }: { app: App }) {
  const run = useJob<never, { text: string }>(app, "mail.check");
  const [to, setTo] = useState("");
  const { job, starting } = run.state;
  const busy = starting || job?.state === "running";
  return (
    <TextPart title="Does the mail server take our mail?">
      <p>gonn logs in to its mail server as it does for a post. If that fails, it says at which step. The server and the login are in the <PageLink to="/settings">settings</PageLink>, and only the commands change them.</p>
      <form onSubmit={(event) => {
        event.preventDefault();
        if (!busy) {
          run.begin("/mail/check", { to: to.trim() });
        }
      }}>
        <Field label="Send a test message to" hint="An address of yours. Without one, gonn only logs in and sends nothing.">
          {(input) => <input {...input} type="email" inputMode="email" autocomplete="off" autocapitalize="none" spellcheck={false} value={to} onInput={(event) => setTo(event.currentTarget.value)} />}
        </Field>
        <p class="text-actions"><button class="button is-framed" aria-disabled={busy}>{busy ? "Working…" : "Check the mail server"}</button></p>
      </form>
      <div class="text-job">
        <JobPanel app={app} run={run}>{({ answer }) => answer && <p class="job-text"><bdi>{answer.text.trim()}</bdi></p>}</JobPanel>
      </div>
    </TextPart>
  );
}
