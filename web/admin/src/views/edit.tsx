import type { ComponentChildren } from "preact";
import { useLayoutEffect, useMemo, useRef } from "preact/hooks";
import { useApp } from "../../../shared/views/use";
import { ApiError } from "../logic/api";
import type { App } from "../logic/app";
import { differences, Edit, type Difference, type Editing } from "../logic/edit";
import { focusHeading } from "./confirm";
import { Problem } from "./problem";
import { Table, type Column } from "./table";

/**
 * A form for the thing that `path` answers with, or for a new one. It is loaded once and
 * after each change, since a form must not change under the hands of who fills it in.
 */
export function useEdit<S>(app: App, path: string, { isNew = false }: { isNew?: boolean } = {}): Edit<S> {
  const edit = useMemo(() => new Edit<S>(app, path, isNew), [app, path, isNew]);
  useLayoutEffect(() => {
    edit.start();
    return () => edit.stop();
  }, [edit]);
  useApp(edit);
  return edit;
}

/** Names for the fields of a state, such as `{ "limits.posts": "Posts per hour" }`. */
export type FieldNames = Readonly<Record<string, string>>;

/** gonn's reason for not taking what was typed, for a form that shows it at its field. */
export function refusalOf(error: unknown): string | undefined {
  return error instanceof ApiError && error.code === "refused" ? error.message : undefined;
}

/**
 * All that a form has to say about its thing: what went wrong, and what somebody else
 * changed. It stands above the fields. `refusedAtField` is for a form that shows
 * refusalOf(edit.state.error) itself.
 */
export function EditNotes<S>({ edit, names, refusedAtField = false }: { edit: Edit<S>; names: FieldNames; refusedAtField?: boolean }) {
  const { loadError, error, stale } = edit.state;
  return (
    <>
      <Problem error={loadError} onRetry={() => void edit.reload()} />
      <Problem error={refusedAtField && refusalOf(error) !== undefined ? undefined : error} onRetry={edit.retry} />
      {stale && <Stale stale={stale} names={names} onDiscard={edit.isTyped ? () => {
        edit.discard();
        focusHeading(); // The button goes with the notice.
      } : undefined} />}
    </>
  );
}

/** The button of a form. While it saves, it is not `disabled`, since a browser takes the focus from such a button. Edit.save ignores a second press. */
export function SaveButton<S>({ edit, children }: { edit: Edit<S>; children: ComponentChildren }) {
  return <button class="button is-main" aria-disabled={edit.state.saving}>{edit.state.saving ? "Working…" : children}</button>;
}

/** A long value breaks anywhere, so that both stand beside each other on a phone. */
const value = (text: string) => <bdi class="stale-value">{text || "–"}</bdi>;

/** Says that a thing is no longer as it was shown. EditNotes has it for a form; a page without one shows it itself. */
export function Stale({ stale, names, onDiscard }: { stale: NonNullable<Editing<unknown>["stale"]>; names: FieldNames; onDiscard: (() => void) | undefined }) {
  const { before, now } = stale;
  const notice = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    // After a dialog, which gives the focus back to its button when it closes.
    const timer = setTimeout(() => notice.current?.focus());
    return () => clearTimeout(timer);
  }, [stale]);
  const columns: Column<Difference>[] = [
    { title: "Field", text: ({ field }) => names[field] ?? field.replace(/[._]/g, " ") },
    ...(before === null ? [] : [{ title: "Before", text: (each: Difference) => each.before || "–", show: (each: Difference) => value(each.before) }]),
    { title: "Now", text: ({ now }) => now || "–", show: ({ now }) => value(now) },
  ];
  const [title, text] = now === null ? ["This is gone", "It was removed after this page showed it."]
    : before === null ? ["There is one already", "Nothing was made or changed."]
    : ["This was changed meanwhile", "Nothing of yours was saved. Look at what is different, and try again if it is still right."];
  return (
    <section ref={notice} class="notice stale" tabIndex={-1} aria-labelledby="stale-title">
      <h2 id="stale-title" class="notice-title">{title}</h2>
      <p class="stale-text">{text}{onDiscard && " What you typed is still in the form."}</p>
      {now !== null && <Table label="What is different" columns={columns} rows={differences(before, now)} rowId={({ field }) => field} empty="Nothing that this page shows." />}
      {onDiscard && now !== null && before !== null && <button class="button is-framed" onClick={onDiscard}>Discard what I typed</button>}
    </section>
  );
}
