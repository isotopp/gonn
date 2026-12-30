import { useEffect, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import type { App } from "../logic/app";
import type { Edit } from "../logic/edit";
import { groupPath, moderationBody, wrongName, type FoundGroups, type GroupState, type Moderation } from "../logic/groups";
import type { PageProps } from "../logic/pages";
import { typingPause } from "../logic/patterns";
import { addressOf } from "../logic/place";
import { EditNotes, SaveButton, useEdit } from "../views/edit";
import { Field } from "../views/field";
import { useLoaded } from "../views/load";
import { PageLink } from "../views/link";
import { Problem } from "../views/problem";
import { Table, type Column } from "../views/table";
import { DescriptionField, groupFields, ModerationField } from "./group";

const moderationText = ({ moderated, submission }: GroupState) => (moderated ? `moderated (${submission})` : "unmoderated");

/** On a phone, all is in the first column, and what most groups have is left out. */
const columns: Column<GroupState>[] = [
  { title: "Group", text: ({ name }) => name, show: (group) => (
    <>
      <PageLink to="/groups/:group" params={{ group: group.name }}>{group.name}</PageLink>
      <span class="group-below quiet"><bdi>{[group.moderated && moderationText(group), group.description].filter(Boolean).join(" · ")}</bdi></span>
    </>
  ) },
  { title: "Moderation", text: moderationText, wide: true },
  { title: "Description", text: ({ description }) => description ?? "", wide: true },
];

/** The filter and the first name of the page are in the address, so that the way back from a group leads to the same place. */
export function Groups({ app, query: { filter = "", after = "" } }: PageProps) {
  const adding = useEdit<GroupState>(app, "/groups", { isNew: true });
  // What was typed is there again after the end of a session.
  const [open, setOpen] = useState(adding.isTyped);
  const asked = useAsked(filter, after);
  const { data, error, loading, reload } = useLoaded<FoundGroups>(app, "/groups", { query: asked });
  const range = useRef<HTMLParagraphElement>(null);
  const shown = useRef(after);
  useEffect(() => {
    if (!loading && shown.current !== asked.after) {
      shown.current = asked.after;
      // The link that was pressed is below the list, and the next groups begin above it.
      if (document.activeElement?.id !== "group-filter") {
        range.current?.focus();
      }
    }
  }, [loading, asked]);
  const last = data?.groups.at(-1)?.name;
  return (
    <>
      {open ? <AddGroup app={app} edit={adding} onClose={() => {
        setOpen(false);
        setTimeout(() => document.getElementById("add-button")?.focus());
      }} />
        : <p class="group-actions"><button id="add-button" class="button is-framed" onClick={() => setOpen(true)}>Add a group…</button></p>}
      <Problem error={error} onRetry={() => void reload()} />
      <div class="table-filter">
        <label class="table-filter-label" for="group-filter">Filter</label>
        <input id="group-filter" class="field table-filter-field" type="search" autocomplete="off" autocapitalize="none" spellcheck={false}
          placeholder="Words of the name or description" value={filter} onInput={(event) => app.setQuery({ filter: event.currentTarget.value, after: "" })} />
      </div>
      <p ref={range} class="group-range quiet" tabIndex={-1} role="status">{data ? rangeText(data, asked.filter) : error === undefined && "Loading…"}</p>
      {data && (
        <div class={classes("groups", (loading || asked.filter !== filter) && "is-old")}>
          <Table label="Groups" columns={columns} rows={data.groups} rowId={({ name }) => name}
            empty={data.carried === 0 ? "This site carries no group yet." : data.found === 0 ? "No group matches the filter." : "There are no more groups."} />
        </div>
      )}
      {data && (data.before > 0 || data.before + data.groups.length < data.found) && (
        <nav class="group-pager" aria-label="Parts of the list">
          {data.before > 0 && <a class="button is-framed" href={addressOf("/groups", {}, { filter })}>From the start</a>}
          {last && data.before + data.groups.length < data.found && <a class="button is-framed" href={addressOf("/groups", {}, { filter, after: last })}>Next</a>}
        </nav>
      )}
    </>
  );
}

function rangeText({ groups, before, found, carried }: FoundGroups, filter: string): string {
  const count = (number: number) => number.toLocaleString("en");
  const of = filter.trim() === "" ? `${count(carried)}` : `${count(found)} that match, ${count(carried)} in all`;
  return groups.length === 0 ? `0 of ${of}` : `${count(before + 1)} to ${count(before + groups.length)} of ${of}`;
}

/** What to ask gonn for: the next page at once, and another filter after a pause in typing. */
function useAsked(filter: string, after: string): { filter: string; after: string } {
  const [asked, setAsked] = useState({ filter, after });
  useEffect(() => {
    if (asked.filter === filter && asked.after === after) {
      return undefined;
    }
    const timer = setTimeout(() => setAsked({ filter, after }), asked.filter === filter ? 0 : typingPause);
    return () => clearTimeout(timer);
  }, [filter, after, asked]);
  return asked;
}

function AddGroup({ app, edit, onClose }: { app: App; edit: Edit<GroupState>; onClose: () => void }) {
  const [wrong, setWrong] = useState<string>();
  const name = edit.value("name", "").trim();
  const there = edit.state.stale?.now?.name;
  const form = useRef<HTMLFormElement>(null);
  const focusName = () => form.current?.querySelector("input")?.focus();
  useEffect(() => {
    if (!edit.isTyped) { // Else it is back after a login, and the heading has the focus.
      focusName();
    }
  }, []);
  const add = async () => {
    const problem = wrongName(name);
    setWrong(problem);
    if (problem) {
      focusName();
      return;
    }
    const body = { ...moderationBody(edit.value<Moderation>("moderation", "unmoderated")), description: edit.value("description", "").trim() };
    if (await edit.save("POST", groupPath(name), body)) {
      app.go(addressOf("/groups/:group", { group: name }));
    }
  };
  return (
    <section class="group-form" aria-labelledby="add-title">
      <h2 id="add-title" class="group-heading">Add a group</h2>
      <EditNotes edit={edit} names={groupFields} />
      {there !== undefined && <p>Go to <PageLink to="/groups/:group" params={{ group: there }}>{there}</PageLink> to change it.</p>}
      <form ref={form} onSubmit={(event) => {
        event.preventDefault();
        void add();
      }}>
        <Field label="Name" hint="Such as local.test" error={wrong}>
          {(input) => (
            <input {...input} autocomplete="off" autocapitalize="none" spellcheck={false} value={edit.value("name", "")} onInput={(event) => {
              setWrong(undefined);
              edit.type("name", event.currentTarget.value);
            }} />
          )}
        </Field>
        <DescriptionField value={edit.value("description", "")} onInput={(value) => edit.type("description", value)} />
        <ModerationField value={edit.value<Moderation>("moderation", "unmoderated")} onInput={(value) => edit.type("moderation", value)} />
        <p class="group-actions">
          <SaveButton edit={edit}>Add the group</SaveButton>
          <button type="button" class="button is-framed" onClick={() => {
            edit.discard();
            onClose();
          }}>Cancel</button>
        </p>
      </form>
    </section>
  );
}
