// The search over all groups, its hits, and the whole thread of a hit. The
// place says what is searched and what is open, so that the browser's back
// button works; this keeps what gonn answered. Hits and the articles of a
// thread are read like the list of what is kept for later, one after the
// other, and one that was opened is read.

import { ApiError, type ArticleState, type FoundArticle, type GroupNumber, type Hit, type Thread } from "./api";
import type { App } from "./app";
import type { CommandId } from "./commands";
import { keyOf } from "./later";
import type { Place } from "./place";
import { hasWords, noQuery, optionsOf, sameQuery, type Query } from "./query";
import { texts } from "./texts";
import { ruleOfArticle } from "./rules";
import type { Change } from "./undo";

/** Why there is no answer. */
export interface Problem {
  readonly text: string;
  /** Whether the reader has to name a group. */
  readonly group?: boolean;
}

/** What gonn has answered so far to one question. */
interface Answered {
  readonly busy: boolean;
  readonly problem?: Problem | undefined;
  /** The only group that was searched, since gonn has no list of all articles now. */
  readonly onlyGroup?: string | undefined;
  /** The row of the cursor. */
  readonly cursor?: string | undefined;
}

export interface Results extends Answered {
  readonly query: Query;
  readonly hits: readonly Hit[];
  /** Names the next page. Only this tells whether there is more. */
  readonly next: string | null;
  /** Whether a page has arrived, if only one without hits. */
  readonly answered: boolean;
}

export interface WholeThread extends Answered {
  readonly of: GroupNumber;
  readonly thread?: Thread;
  /** Whether gonn left out what is far from the article. */
  readonly more: boolean;
}

export interface Searching {
  /** What is in the fields. */
  readonly form: Query;
  /** Why the fields cannot be sent. */
  readonly error: string;
  /** Whether the fields have the focus, and not the rows. */
  readonly typing: boolean;
  /** Whether a narrow window shows all fields. */
  readonly wide: boolean;
  /** The group where the reader began the search. The fields offer to search only that. */
  readonly from?: string | undefined;
  readonly results?: Results | undefined;
  readonly thread?: WholeThread | undefined;
}

export const notSearching: Searching = { form: noQuery, error: "", typing: false, wide: true };

export type SearchPlace = Extract<Place, { screen: "search" }>;

/** The requests on their way. */
export interface Asked {
  hits?: AbortController | undefined;
  thread?: AbortController | undefined;
}

const placeIn = (app: App) => (app.state.place.screen === "search" ? app.state.place : undefined);

function change(app: App, changes: Partial<Searching>): void {
  app.set({ searching: { ...app.state.searching, ...changes } });
}

// ---------- the rows ----------

/** The rows of the screen, or those that the open article is one of. */
export function rowsOf(app: App): readonly FoundArticle[] {
  const { results, thread } = app.state.searching;
  return placeIn(app)?.thread ? thread?.thread?.articles ?? [] : results?.hits ?? [];
}

const listOf = (app: App): Answered | undefined => app.state.searching[placeIn(app)?.thread ? "thread" : "results"];

/** The row of the cursor. Without one it is the first. */
export function cursorOf(app: App): string | undefined {
  const rows = rowsOf(app);
  const cursor = listOf(app)?.cursor;
  return rows.some((row) => keyOf(row) === cursor) ? cursor : rows[0] && keyOf(rows[0]);
}

export function setCursor(app: App, cursor: string | undefined): void {
  const { results, thread } = app.state.searching;
  if (listOf(app) && (listOf(app)!.cursor !== cursor || app.state.searching.typing)) {
    change(app, { typing: false, ...(placeIn(app)?.thread ? { thread: { ...thread!, cursor } } : { results: { ...results!, cursor } }) });
  }
}

function moveCursor(app: App, by: -1 | 1): void {
  const rows = rowsOf(app);
  const at = rows.findIndex((row) => keyOf(row) === cursorOf(app));
  const row = rows[Math.max(0, Math.min(rows.length - 1, at + by))];
  if (row) {
    setCursor(app, keyOf(row));
  }
}

export const rowOf = (app: App, key: string | undefined) => rowsOf(app).find((row) => keyOf(row) === key);

/** The place of the open article among the rows, or -1. */
export function atOf(app: App): number {
  const open = placeIn(app)?.open;
  return open ? rowsOf(app).findIndex((row) => keyOf(row) === keyOf(open)) : -1;
}

/** The open article and those after it. Before one is open, nobody knows which the reader wants. */
export function articlesAhead(app: App): readonly GroupNumber[] {
  const at = atOf(app);
  return at < 0 ? [] : rowsOf(app).slice(at, at + 5).map(({ group, number }) => ({ group, number }));
}

// ---------- places ----------

/** Shows the fields: those of the present search, or new ones for all groups. */
export function startSearch(app: App): void {
  const { place } = app.state;
  const from = place.screen === "search" ? app.state.searching.from : place.screen === "group" ? place.group : undefined;
  app.go({ screen: "search", query: place.screen === "search" ? place.query : noQuery });
  change(app, { typing: true, wide: true, from });
}

/** The reader has come to a place of the search. What is here already stays, with its cursor. */
export function arriveSearch(app: App, place: SearchPlace, login?: "fresh" | "back"): void {
  const { query, thread, open } = place;
  const { results, thread: known } = app.state.searching;
  const words = hasWords(query);
  if (login !== "back") {
    app.set({ visit: undefined, asking: undefined, peeks: [], ...(open ? {} : { charset: "" }) });
    change(app, { form: query, error: "", typing: !words, wide: !words });
  }
  if (!words) {
    stop(app);
    change(app, { results: undefined, thread: undefined });
  } else if (!results || !sameQuery(results.query, query) || (!results.answered && !results.busy)) {
    void askHits(app);
  }
  if (thread && (!known || keyOf(known.of) !== keyOf(thread) || (!known.thread && !known.busy))) {
    void askThread(app, thread);
  }
  if (open && login !== "back") {
    setCursor(app, keyOf(open));
    const at = atOf(app);
    if (at >= 0) {
      app.announce(placeText(app));
    }
    void app.showArticle(false);
  }
}

/** The reader goes elsewhere. Nobody waits for an answer any more. */
export function stop(app: App): void {
  const { results, thread } = app.state.searching;
  const { asked } = app.mine;
  asked.hits?.abort();
  asked.thread?.abort();
  app.mine.asked = {};
  if (results?.busy || thread?.busy) {
    change(app, { ...(results ? { results: { ...results, busy: false } } : {}), ...(thread ? { thread: { ...thread, busy: false } } : {}) });
  }
}

/** Where "back" leads from here. */
function above(place: SearchPlace): Place {
  const { query, thread, open } = place;
  return !open && !thread ? { screen: "groups" } : open && thread ? { screen: "search", query, thread } : { screen: "search", query };
}

export function goUp(app: App): void {
  app.goBack(above(placeIn(app)!));
}

export function openRow(app: App, key: string | undefined, instead = false): void {
  const row = rowOf(app, key);
  const place = placeIn(app);
  if (row && place) {
    setCursor(app, key);
    app.go({ ...place, open: { group: row.group, number: row.number } }, instead);
  }
}

/** Shows the whole thread of a row, or of the article on the screen. */
export function openThread(app: App, key?: string): void {
  const place = placeIn(app);
  if (!place) {
    return app.say(texts.threadOfHit);
  }
  if (place.thread) {
    return place.open ? goUp(app) : undefined; // This is the thread.
  }
  const of = place.open ? app.placeOfShown() : rowOf(app, key ?? cursorOf(app));
  if (of) {
    // Instead of the article, which is a row of the thread: "back" leads to the hits.
    app.go({ screen: "search", query: place.query, thread: { group: of.group, number: of.number } }, place.open !== undefined);
  }
}

// ---------- asking ----------

/** What the history entry keeps, so that the page finds its place again after a load. */
interface Recalled {
  readonly searched: { readonly hits: number; readonly cursor: string };
}

export function recallOf(app: App): Recalled | undefined {
  const { results } = app.state.searching;
  const place = placeIn(app);
  const cursor = cursorOf(app);
  return !place || place.open || place.thread || !results?.answered || results.busy || !sameQuery(results.query, place.query) || cursor === undefined
    ? undefined : { searched: { hits: results.hits.length, cursor } };
}

/** Another version of the app may have left something else. */
function recalledIn(value: unknown): Recalled["searched"] | undefined {
  const searched = (value as Partial<Recalled> | null)?.searched;
  return typeof searched?.hits === "number" && typeof searched.cursor === "string" ? searched : undefined;
}

/** So many pages are loaded at most to find a place again. */
const mostRecalled = 20;

/** Asks for the hits of the place, or for `more` of them. A question before it has no use any more. */
export async function askHits(app: App, more = false): Promise<void> {
  const { mine } = app;
  const { query } = placeIn(app)!;
  const { results } = app.state.searching;
  const before: Results = more && results ? results : { query, hits: [], next: null, busy: true, answered: false };
  const recalled = more ? undefined : recalledIn(app.ports.address.recall());
  mine.asked.hits?.abort();
  const { signal } = (mine.asked.hits = new AbortController());
  change(app, { results: { ...before, busy: true, problem: undefined } });
  try {
    await mine.outbox.settled(); // Or the hits would not have the last marks.
    let page = before.next;
    for (let pages = 1; !signal.aborted; pages++) {
      const answer = await mine.api.search({ ...optionsOf(query), ...(page === null ? {} : { page }) }, signal);
      if (signal.aborted) {
        return;
      }
      const now = app.state.searching.results!;
      const known = new Set(now.hits.map(keyOf));
      const added = answer.hits.filter((hit) => !known.has(keyOf(hit)));
      const hits = [...now.hits, ...added];
      const place = placeIn(app);
      const open = place?.thread ? undefined : place?.open;
      const cursor = open ? keyOf(open) : recalled?.cursor ?? (more ? added[0] && keyOf(added[0]) : undefined) ?? now.cursor;
      page = answer.next;
      const goesOn = page !== null && recalled !== undefined && hits.length < recalled.hits && pages < mostRecalled;
      change(app, { results: { ...now, hits, next: page, cursor, onlyGroup: answer.onlyGroup, answered: true, busy: goesOn } });
      if (!goesOn) {
        return seeOpened(app);
      }
    }
  } catch (error) {
    if (!signal.aborted) {
      change(app, { results: { ...app.state.searching.results!, busy: false } });
      failed(app, error, (problem) => change(app, { results: { ...app.state.searching.results!, problem }, ...(problem.group ? { typing: true, wide: true } : {}) }));
    }
  }
}

export async function askThread(app: App, of: GroupNumber): Promise<void> {
  const { mine } = app;
  mine.asked.thread?.abort();
  const { signal } = (mine.asked.thread = new AbortController());
  const asked: WholeThread = { of, more: false, busy: true, cursor: keyOf(placeIn(app)?.open ?? of) };
  change(app, { thread: asked });
  try {
    await mine.outbox.settled();
    if (signal.aborted) {
      return;
    }
    const { thread, more, onlyGroup } = await mine.api.thread(of.group, of.number, signal);
    if (!signal.aborted) {
      change(app, { thread: { ...asked, cursor: app.state.searching.thread!.cursor, thread, more, onlyGroup, busy: false } });
      seeOpened(app);
    }
  } catch (error) {
    if (!signal.aborted) {
      change(app, { thread: { ...asked, busy: false } });
      failed(app, error, (problem) => change(app, { thread: { ...asked, busy: false, problem } }));
    }
  }
}

function failed(app: App, error: unknown, tell: (problem: Problem) => void): void {
  const { code = "" } = error instanceof ApiError ? error : {};
  const known = { group_needed: texts.groupNeeded, not_found: texts.articleGone }[code];
  app.failed(error, (text) => tell({ text: known ?? text, group: code === "group_needed" }));
}

/** Asks again for what did not come. */
export function tryAgain(app: App): void {
  const { results, thread } = app.state.searching;
  const place = placeIn(app);
  if (results?.problem && !results.problem.group) {
    void askHits(app, results.answered);
  }
  if (place?.thread && thread?.problem) {
    void askThread(app, place.thread);
  }
}

// ---------- the fields ----------

export function changeForm(app: App, changes: Partial<Query>): void {
  change(app, { form: { ...app.state.searching.form, ...changes }, error: "" });
}

export function typeInForm(app: App): void {
  if (!app.state.searching.typing) {
    change(app, { typing: true });
  }
}

export function showFields(app: App, wide: boolean): void {
  change(app, { wide });
}

/** Whether the fields have something else than the search whose hits show. */
export function isChanged({ form, results }: Searching): boolean {
  return !results || !sameQuery(form, results.query);
}

/** Searches for what is in the fields. The same again shows what has arrived since. */
export function submit(app: App): void {
  const place = placeIn(app);
  const { form } = app.state.searching;
  if (!place) {
    return;
  }
  const error = !hasWords(form) ? texts.needWord : form.first && form.last && form.first > form.last ? texts.daysReversed : "";
  if (error) {
    return change(app, { error, typing: true });
  }
  if (sameQuery(form, place.query)) {
    app.ports.address.remember(null); // A new search begins at its start.
    change(app, { typing: false, wide: false });
    void askHits(app);
  } else {
    app.go({ screen: "search", query: form });
  }
}

/** Leaves the fields for the rows, if there are any. */
export function toRows(app: App): boolean {
  const cursor = cursorOf(app);
  if (cursor !== undefined) {
    setCursor(app, cursor);
  }
  return cursor !== undefined;
}

// ---------- marks ----------

/** Something was marked, here or elsewhere. An article has the same mark in all its groups. */
export function follow(app: App, group: string, marks: ReadonlyMap<number, ArticleState>): void {
  const { results, thread } = app.state.searching;
  const hits = results?.hits ?? [];
  const articles = thread?.thread?.articles ?? [];
  const changed = new Map<string, ArticleState>();
  const look = ({ messageId }: FoundArticle, places: readonly GroupNumber[]) => {
    const state = places.map((place) => (place.group === group ? marks.get(place.number) : undefined)).find((state) => state !== undefined);
    if (state !== undefined) {
      changed.set(messageId, state);
    }
  };
  hits.forEach((hit) => look(hit, hit.groups));
  articles.forEach((article) => look(article, [article]));
  if (changed.size === 0) {
    return;
  }
  const marked = <Row extends FoundArticle>(rows: readonly Row[]) => rows.map((row) => ({ ...row, state: changed.get(row.messageId) ?? row.state }));
  change(app, {
    ...(results ? { results: { ...results, hits: marked(hits) } } : {}),
    ...(thread?.thread ? { thread: { ...thread, thread: { ...thread.thread, articles: marked(articles) } } } : {}),
  });
}

function mark(app: App, { group, number, state }: FoundArticle, to: ArticleState): void {
  const changes: readonly Change[] = [{ group, before: new Map([[number, state]]), after: new Map([[number, to]]) }];
  app.record({ changes });
  app.mark(changes);
}

/** The article of a row is on the screen, so it is read now, unless it is kept for later. */
export function wasOpened(app: App): void {
  const row = rowsOf(app)[atOf(app)];
  if (row && (row.state === "unread" || row.state === "selected")) {
    mark(app, row, "read");
  }
}

/** After a load of the page, the article can be here before its row is. */
function seeOpened(app: App): void {
  const open = placeIn(app)?.open;
  if (open && app.slot(open)?.status === "ready") {
    wasOpened(app);
  }
}

export function markRow(app: App, key: string, to: "read" | "unread"): void {
  const row = rowOf(app, key);
  if (row && row.state !== to) {
    mark(app, row, to);
    app.say((to === "read" ? texts.articlesMarked : texts.markedUnread)(1), true);
  }
}

/** Keeps the article of a row for later, or releases it. */
export function keepRow(app: App, key: string | undefined): void {
  const row = rowOf(app, key);
  if (row) {
    const on = row.state !== "later";
    mark(app, row, on ? "later" : "unread");
    app.say((on ? texts.kept : texts.released)(1), true);
  }
}

// ---------- going on ----------

/** Goes to the next article of the rows or the one before. After the last one the rows show again. */
export function advance(app: App, by: -1 | 1): void {
  const at = atOf(app);
  const row = at < 0 ? undefined : rowsOf(app)[at + by];
  if (row) {
    openRow(app, keyOf(row), true);
  } else if (by > 0) {
    goUp(app);
  }
}

export const hasNext = (app: App) => atOf(app) >= 0 && atOf(app) + 1 < rowsOf(app).length;

export function backText(app: App): string {
  return placeIn(app)?.open && placeIn(app)?.thread ? texts.backToThread : texts.backToHits;
}

/** Where the reader is, for the top of the page. */
export function placeText(app: App): string {
  const place = placeIn(app)!;
  const { results, thread } = app.state.searching;
  const more = !place.thread && results?.next != null;
  const rows = rowsOf(app);
  if (place.open) {
    const at = atOf(app);
    return at < 0 ? "" : place.thread ? texts.laterPlace(at + 1, rows.length) : texts.hitPlace(at + 1, rows.length, more);
  }
  return place.thread ? (thread?.thread ? texts.articles(rows.length) : "") : results?.answered ? texts.hits(rows.length, more) : "";
}

/** What the main button does on the screens of the search. */
function next(app: App): { readonly text: string; readonly run: () => void } {
  const { searching } = app.state;
  const list = listOf(app);
  const cursor = cursorOf(app);
  if (!placeIn(app)?.thread && isChanged(searching)) {
    return { text: texts.search, run: () => submit(app) };
  }
  return cursor !== undefined && !list?.problem ? { text: texts.readThis, run: () => openRow(app, cursor) }
    : list?.busy ? { text: texts.starting, run: () => undefined }
    : list?.problem ? (list.problem.group ? { text: texts.changeSearch, run: () => startSearch(app) } : { text: texts.tryAgain, run: () => tryAgain(app) })
    : placeIn(app)?.thread ? { text: texts.backToHits, run: () => goUp(app) }
    : searching.results?.next != null ? { text: texts.searchOn, run: () => void askHits(app, true) }
    : { text: texts.changeSearch, run: () => startSearch(app) };
}

export const goText = (app: App) => next(app).text;

export const goOn = (app: App) => next(app).run();

export function runInSearch(app: App, command: CommandId): void {
  const { results } = app.state.searching;
  const cursor = cursorOf(app);
  switch (command) {
    case "go":
      return goOn(app);
    case "up":
      return moveCursor(app, -1);
    case "down":
      return moveCursor(app, 1);
    case "open":
      return openRow(app, cursor);
    case "thread":
      return openThread(app);
    case "later":
      return keepRow(app, cursor);
    case "rowMenu":
      return cursor === undefined ? undefined : app.openPopup({ kind: "hit", key: cursor });
    case "moreHits":
      return results?.next != null && !results.busy ? void askHits(app, true) : app.say(texts.noMoreHits);
    case "rule": {
      const row = rowOf(app, cursor);
      return row && void ruleOfArticle(app, row);
    }
    case "back":
    case "myGroups":
      return goUp(app);
  }
}
