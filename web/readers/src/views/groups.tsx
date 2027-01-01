import { useLayoutEffect, useRef, useState } from "preact/hooks";
import type { Group } from "../logic/api";
import type { App, State } from "../logic/app";
import { shownGroups } from "../logic/app";
import { texts } from "../logic/texts";
import { classes } from "../../../shared/views/classes";
import { CommandButton } from "./command";
import { openPopup, PopupButton } from "./popup";

/** Moves the focus to the row of the cursor when a key has moved that. */
export function useCursor(cursor: string | undefined, order: string) {
  const list = useRef<HTMLUListElement>(null);
  useLayoutEffect(() => {
    if (cursor !== undefined) {
      const row = [...(list.current?.querySelectorAll<HTMLElement>("[data-group]") ?? [])].find((item) => item.dataset.group === cursor);
      if (row && !row.parentElement?.contains(document.activeElement)) {
        row.focus();
      }
    }
  }, [cursor, order]);
  return list;
}

export function GroupsView({ app, state }: { app: App; state: State }) {
  const groups = state.groups?.groups ?? [];
  const list = useCursor(state.cursor, groups.map((group) => group.name).join());
  const [dragged, setDragged] = useState<string>();
  const [over, setOver] = useState<string>();
  const current = state.cursor ?? groups[0]?.name;
  const { done } = app;
  // Not on a group, since Space would press that instead of going on.
  const home = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    if (state.cursor === undefined) {
      home.current?.focus();
    }
  }, []);
  const stop = () => {
    setDragged(undefined);
    setOver(undefined);
  };
  return (
    <div ref={home} class="page" role="group" aria-labelledby="title" tabIndex={-1} data-home>
      {done && (
        <div class="done">
          <h2 class="done-title">{texts.done}</h2>
          <p class="done-text quiet">{done}</p>
        </div>
      )}
      <ul ref={list} id="groups" class="groups" aria-label={texts.myGroups}>
        {groups.map((group, at) => (
          <li
            key={group.name}
            class={classes("group", group.unread > 0 && "has-news", over === group.name && dragged !== group.name && "is-target")}
            draggable={!state.narrow}
            onContextMenu={(event) => openPopup(app, { kind: "group", name: group.name }, event)}
            onFocusIn={() => app.setCursor(group.name)}
            onDragStart={(event) => {
              event.dataTransfer!.setData("text/plain", group.name);
              event.dataTransfer!.effectAllowed = "move";
              setDragged(group.name);
            }}
            onDragOver={(event) => {
              if (dragged !== undefined) {
                event.preventDefault();
                setOver(group.name);
              }
            }}
            onDrop={(event) => {
              event.preventDefault();
              if (dragged !== undefined && dragged !== group.name) {
                // Dropped from above it comes after this one, from below before it.
                const from = groups.findIndex((other) => other.name === dragged);
                app.moveGroupBefore(dragged, from < at ? (groups[at + 1]?.name ?? null) : group.name);
              }
              stop();
            }}
            onDragEnd={stop}
          >
            <GroupRow app={app} group={group} current={group.name === current} />
          </li>
        ))}
      </ul>
      <p class="page-actions">
        <button class="button is-framed" onClick={() => app.run("findGroups")}>{texts.findGroups}</button>
        {state.narrow && <CommandButton app={app} id="search" class="button is-framed">{texts.searchAllGroups}</CommandButton>}
        <CommandButton app={app} id="laterList" class="button is-framed">{texts.laterTitle}</CommandButton>
        <CommandButton app={app} id="rules" class="button is-framed">{texts.rulesList}</CommandButton>
        <CommandButton app={app} id="catchUp" class="button is-framed">{texts.catchUp}</CommandButton>
      </p>
    </div>
  );
}

// Only the row of the cursor is in the order of Tab; arrows lead to the others.
function GroupRow({ app, group, current }: { app: App; group: Group; current: boolean }) {
  const tab = current ? 0 : -1;
  return (
    <>
      <button data-group={group.name} tabIndex={tab} class="group-open" onClick={() => app.go({ screen: "group", group: group.name })}>
        <span class="group-text">
          <bdi class="group-name">{group.name}</bdi>
          <bdi class="group-description quiet">{group.description}</bdi>
        </span>
        <span class="group-count" aria-hidden="true">{group.unread > 0 ? group.unread.toLocaleString("en") : "–"}</span>
        <span class="spoken">{group.unread > 0 ? texts.unread(group.unread) : texts.nothingNew}</span>
      </button>
      <span class="group-actions">
        <button tabIndex={tab} class="button" aria-label={texts.moveUp(group.name)} title={texts.moveUp(group.name)} onClick={() => app.moveGroup(group.name, -1)}>↑</button>
        <button tabIndex={tab} class="button" aria-label={texts.moveDown(group.name)} title={texts.moveDown(group.name)} onClick={() => app.moveGroup(group.name, 1)}>↓</button>
        <button tabIndex={tab} class="button" aria-label={texts.unsubscribeFrom(group.name)} onClick={() => app.unsubscribe(group.name)}>{texts.unsubscribe}</button>
      </span>
      <PopupButton app={app} popup={{ kind: "group", name: group.name }} name={group.name} />
    </>
  );
}

export function AllGroupsView({ app, state }: { app: App; state: State }) {
  const found = app.found;
  const shown = found.slice(0, shownGroups);
  // Stays until the page is left, or the rows would jump at the first click.
  const [first] = useState(state.groups?.groups.length === 0);
  const list = useCursor(state.cursor, "");
  const filter = useRef<HTMLInputElement>(null);
  // Also when the key for this list is pressed on a row.
  const inField = state.cursor === undefined;
  useLayoutEffect(() => {
    if (inField) {
      filter.current?.focus();
    }
  }, [inField]);
  return (
    <div class="page">
      {first && <p class="first-visit">{texts.firstVisit}</p>}
      <label class="filter-label" for="filter">{texts.filterGroups}</label>
      <input ref={filter} id="filter" class="field filter" type="search" autocomplete="off" autocapitalize="none" spellcheck={false}
        value={state.filter} onInput={(event) => app.setFilter(event.currentTarget.value)} aria-describedby="found" />
      <p id="found" class="found quiet" role="status">
        {state.all === undefined ? texts.starting : state.all.length === 0 ? texts.noGroups : found.length === 0 ? texts.noMatch : texts.found(found.length, shown.length)}
      </p>
      <ul ref={list} id="all-groups" class="groups" aria-label={texts.allGroups}>
        {shown.map((group) => (
          <li key={group.name} class={classes("group", group.subscribed && "is-subscribed")} onFocusIn={() => app.setCursor(group.name)}>
            <button
              data-group={group.name}
              class="group-open"
              aria-pressed={group.subscribed}
              onClick={() => (group.subscribed ? app.unsubscribe(group.name) : app.subscribeTo(group))}
            >
              <span class="group-text">
                <bdi class="group-name">{group.name}</bdi>
                <bdi class="group-description quiet">{group.description}{group.posting !== "open" && ` (${texts.moderated})`}</bdi>
              </span>
              <span class="group-mark" aria-hidden="true">{group.subscribed ? `✓ ${texts.subscribed}` : texts.subscribe}</span>
            </button>
          </li>
        ))}
      </ul>
    </div>
  );
}
