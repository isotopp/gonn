// A text of the site that is edited as a whole: the moderators list, and the message of
// the day.

import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { ApiError } from "../logic/api";
import type { Edit } from "../logic/edit";
import { startOfLine, type SiteText } from "../logic/text";
import { Confirm } from "./confirm";
import { EditNotes, refusalOf, SaveButton } from "./edit";
import { Field } from "./field";
import { PageLink } from "./link";

/** A field with the number of each line. When gonn refuses the text for a line, `refused` is that error, and the field goes to the line. */
function LinesField({ label, hint, rows, value, error, refused, onInput }: {
  label: string; hint: string; rows: number; value: string; error: string | undefined; refused: ApiError | undefined; onInput: (value: string) => void;
}) {
  const field = useRef<HTMLTextAreaElement>(null);
  const numbers = useRef<HTMLDivElement>(null);
  const wrong = refused?.line;
  useLayoutEffect(() => {
    const area = field.current;
    if (!area || wrong === undefined) {
      return;
    }
    const start = startOfLine(value, wrong);
    const end = value.indexOf("\n", start);
    area.focus();
    area.setSelectionRange(start, end < 0 ? value.length : end);
    // All lines have the same height, since none is wrapped. Two of those before it show too.
    area.scrollTop = Math.max(wrong - 3, 0) * (parseFloat(getComputedStyle(area).lineHeight) || 0);
    area.scrollLeft = 0;
  }, [refused]);
  const all = value.split("\n").map((_, at) => at + 1);
  const from = wrong ?? all.length + 1;
  return (
    <Field label={label} hint={hint} error={error}>
      {(input) => (
        <div class="lines">
          <div ref={numbers} class="lines-numbers" aria-hidden="true">
            {all.slice(0, from - 1).join("\n")}
            {wrong !== undefined && <>{wrong > 1 && "\n"}<span class="lines-wrong">{wrong}</span>{wrong < all.length && "\n"}</>}
            {all.slice(from).join("\n")}
          </div>
          <textarea {...input} ref={field} class={`${input.class} lines-text`} rows={rows} wrap="off" autocomplete="off" autocapitalize="none" spellcheck={false}
            value={value} onInput={(event) => onInput(event.currentTarget.value)}
            onScroll={(event) => {
              numbers.current!.scrollTop = event.currentTarget.scrollTop;
            }} />
        </div>
      )}
    </Field>
  );
}

export interface TextWords {
  readonly label: string;
  readonly hint: string;
  /** What is said if there is no text. */
  readonly none: string;
  readonly save: string;
  readonly saved: string;
  readonly remove: string;
  /** The question before that, and what it costs. */
  readonly question: string;
  readonly cost: string;
  readonly removed: string;
}

/** The form for a text. `path` is that of its calls. */
export function TextForm({ edit, path, rows, words }: { edit: Edit<SiteText>; path: string; rows: number; words: TextWords }) {
  const [asked, setAsked] = useState(false);
  const [note, setNote] = useState("");
  const [empty, setEmpty] = useState(false);
  const [sent, setSent] = useState("");
  const { data, error, loadError } = edit.state;
  if (!data) {
    return <><EditNotes edit={edit} names={names} />{loadError === undefined && <p class="quiet">Loading…</p>}</>;
  }
  const text = edit.value("text", data.text);
  // It is about what was sent, and not about what is typed since then.
  const refused = refusalOf(error) !== undefined && text === sent ? error as ApiError : undefined;
  const save = async () => {
    setNote("");
    setEmpty(text.trim() === "");
    if (text.trim() === "") {
      return;
    }
    if (text === data.text) {
      setNote("gonn has this already.");
      return;
    }
    setSent(text);
    if (await edit.save("PUT", path, { text })) {
      setNote(words.saved);
    }
  };
  return (
    <>
      <EditNotes edit={edit} names={names} refusedAtField />
      {data.unloaded && (
        <section class="notice text-unread" aria-labelledby="unread-title">
          <h2 id="unread-title" class="notice-title">The file on the server is another one</h2>
          <p class="text-note">Somebody has changed it by hand, and gonn has not read that yet. This page shows what gonn uses. Until you reload the files, on the page <PageLink to="/settings">Settings</PageLink>, or undo that change, gonn saves nothing here.</p>
        </section>
      )}
      <form class="text-form" aria-label={words.label} onSubmit={(event) => {
        event.preventDefault();
        void save();
      }}>
        {!data.set && <p>{words.none}</p>}
        <LinesField label={words.label} hint={words.hint} rows={rows} value={text} refused={refused}
          error={refused?.message ?? (empty ? "There is nothing in it." : undefined)}
          onInput={(value) => {
            setNote("");
            setEmpty(false);
            edit.type("text", value);
          }} />
        <p class="text-actions">
          <SaveButton edit={edit}>{words.save}</SaveButton>
          {edit.isTyped && text !== data.text && <button type="button" class="button is-framed" onClick={(event) => {
            const { form } = event.currentTarget;
            edit.discard();
            setEmpty(false);
            form?.querySelector("textarea")?.focus(); // The button goes.
          }}>Discard what I typed</button>}
          {data.set && <button type="button" class="button is-framed is-danger" onClick={() => {
            setNote("");
            setAsked(true);
          }}>{words.remove}…</button>}
          <span class="quiet" role="status">{note}</span>
        </p>
      </form>
      {asked && (
        <Confirm title={words.question} action={words.remove} onConfirm={() => edit.change("POST", `${path}/clear`, {})} onClose={(done) => {
          setAsked(false);
          if (done) {
            setNote(words.removed);
          }
        }}>{words.cost}</Confirm>
      )}
    </>
  );
}

const names = { text: "Text", set: "There is one", unloaded: "Changed by hand and not read yet" };

export function TextPart({ title, children }: { title: string; children: ComponentChildren }) {
  return <section class="text-part" aria-label={title}><h2 class="text-title">{title}</h2>{children}</section>;
}
