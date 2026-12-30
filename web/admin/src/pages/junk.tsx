import { useRef, useState } from "preact/hooks";
import { Dialog } from "../../../shared/views/dialog";
import { copyText, junked, splitPatterns, type JunkList } from "../logic/junk";
import type { PageProps } from "../logic/pages";
import { briefly, type ListAnswer } from "../logic/unknown";
import { Field } from "../views/field";
import { PageLink } from "../views/link";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { Table } from "../views/table";

export function JunkListPage({ app }: PageProps) {
  const { data, error: loadError, reload } = useLoaded<JunkList>(app, "/junk-list");
  const filter = useQuery(app, "filter");
  const [text, setText] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  /** What was done last, in gonn's words. */
  const [done, setDone] = useState("");
  /** The proposals that the patterns in the field cover, for the question about them. */
  const [covered, setCovered] = useState<readonly string[]>();
  const result = useRef<HTMLParagraphElement>(null);

  const change = async (work: () => Promise<{ readonly text: string } | undefined>) => {
    if (busy) {
      return;
    }
    setBusy(true);
    setError(undefined);
    setDone("");
    try {
      const answer = await work();
      if (answer) {
        setDone(briefly(answer.text));
        await reload();
      }
    } catch (reason) {
      setError(reason);
      await reload(); // Somebody else may have changed the list.
    } finally {
      setBusy(false);
    }
  };
  const send = async () => {
    const answer = await app.change<{ text: string }>("POST", "/junk-list/add", { patterns: text });
    setText("");
    return answer;
  };
  const add = () => change(async () => {
    const [now, { groups }] = await Promise.all([app.get<JunkList>("/junk-list"), app.get<ListAnswer>("/unknown")]);
    const names = junked([...now.patterns, ...splitPatterns(text)], groups.map(({ name }) => name));
    if (names.length === 0) {
      return send();
    }
    setCovered(names);
    return undefined;
  });
  const remove = (pattern: string) => change(async () => {
    const answer = await app.change<{ text: string }>("POST", "/junk-list/remove", { patterns: pattern });
    result.current?.focus(); // The button goes with its row.
    return answer;
  });

  return (
    <>
      <p class="unknown-intro quiet">gonn keeps no article that is only for groups on this list, and does not propose them. It never affects a group that the site carries. <PageLink to="/unknown">To the unknown groups</PageLink></p>
      <form class="group-form" aria-label="Add patterns" onSubmit={(event) => {
        event.preventDefault();
        if (text.trim() !== "") {
          void add();
        }
      }}>
        <Field label="Add group patterns" hint="Such as alt.example.*, or !alt.example.good for an exception. A comma separates two.">
          {(input) => <input {...input} autocomplete="off" autocapitalize="none" spellcheck={false} value={text} onInput={(event) => setText(event.currentTarget.value)} />}
        </Field>
        <button class="button is-main" aria-disabled={busy}>{busy ? "Working…" : "Add"}</button>
      </form>
      <p ref={result} class="unknown-done" role="status" tabIndex={-1}><bdi>{done}</bdi></p>
      <Problem error={error} />
      <Problem error={loadError} onRetry={() => void reload()} />
      {!data && loadError === undefined && <p class="quiet">Loading…</p>}
      {data && (
        <>
          <Table label="Patterns" rows={data.patterns} rowId={(pattern) => pattern} empty="The junk list is empty." {...(data.patterns.length > 0 ? { filter } : {})} columns={[
            { title: "Pattern", text: (pattern) => pattern },
            { title: "", text: () => "", show: (pattern) => (
              <button class="button is-framed" aria-disabled={busy} onClick={() => void remove(pattern)}>Remove<span class="spoken"> <bdi>{pattern}</bdi></span></button>
            ) },
          ]} />
          {data.subscription !== "" && <Subscription text={data.subscription} />}
        </>
      )}
      {covered && (
        <Dialog id="ask" title={covered.length === 1 ? "Junk this proposal too?" : `Junk these ${covered.length.toLocaleString("en")} proposals too?`} onClose={() => setCovered(undefined)}>
          <p class="dialog-text">The patterns cover groups that wait for a decision, and every new group that matches later:</p>
          <ul class="unknown-names" tabIndex={0} aria-label="Groups that this is about">{covered.map((name) => <li key={name}><bdi>{name}</bdi></li>)}</ul>
          <p class="dialog-actions">
            <button class="button is-main" autofocus onClick={() => setCovered(undefined)}>Cancel</button>
            <button class="button is-framed is-danger" onClick={() => {
              setCovered(undefined);
              void change(send);
            }}>Add the patterns</button>
          </p>
        </Dialog>
      )}
    </>
  );
}

function Subscription({ text }: { text: string }) {
  const field = useRef<HTMLTextAreaElement>(null);
  const [said, setSaid] = useState("");
  return (
    <section class="junk-subscription" aria-labelledby="junk-subscription">
      <h2 id="junk-subscription" class="group-heading">For the subscription at a peer</h2>
      <p>A peer still sends what is on this list. To save the transfer, these exclusions go to the end of the subscription that the peer has for this site. Groups that the site carries although an exclusion covers them are named at the end.</p>
      <textarea ref={field} class="field junk-text" readOnly rows={4} aria-label="Exclusions" value={text} />
      <p class="group-actions">
        <button class="button is-framed" onClick={() => {
          setSaid("");
          void copyText(text, field.current!).then((copied) => setSaid(copied ? "Copied." : "The browser did not allow it. The text is selected: copy it with Ctrl+C or Cmd+C."));
        }}>Copy</button>
        <span class="quiet" role="status">{said}</span>
      </p>
    </section>
  );
}
