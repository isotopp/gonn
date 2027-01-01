import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef } from "preact/hooks";
import type { FoundArticle, Hit, ThreadArticle } from "../logic/api";
import type { App, State } from "../logic/app";
import { keyOf } from "../logic/later";
import type { Query } from "../logic/query";
import { changeForm, cursorOf, openRow, openThread, rowsOf, setCursor, showFields, submit, tryAgain, typeInForm, type SearchPlace, type Searching } from "../logic/search";
import { texts } from "../logic/texts";
import { age, ageInWords, fullDate } from "../logic/time";
import { classes } from "../../../shared/views/classes";
import { CommandButton } from "./command";
import { openPopup, PopupButton } from "./popup";

/** How far each list was scrolled, for when the reader comes back from an article. */
const scrolledTo = new WeakMap<object, number>();

/**
 * Puts the focus on the row of the cursor, or on the page if it has none,
 * unless the reader is in the fields. The list is where it was when he comes
 * back to it. `list` tells one list from another.
 */
function useRows(list: object | undefined, cursor: string | undefined, typing: boolean) {
  const page = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const main = document.getElementById("main")!;
    main.scrollTop = (list && scrolledTo.get(list)) ?? 0;
    const note = () => list && scrolledTo.set(list, main.scrollTop);
    main.addEventListener("scroll", note);
    return () => main.removeEventListener("scroll", note);
  }, [list]);
  useLayoutEffect(() => {
    if (!typing) {
      const row = page.current!.querySelector<HTMLElement>("[data-group][data-home]");
      (row ?? page.current)!.focus({ preventScroll: true });
      row?.closest("li")!.scrollIntoView({ block: "nearest" });
    }
  }, [cursor, typing]);
  return page;
}

export function SearchView({ app, state }: { app: App; state: State }) {
  const { searching } = state;
  const { results, typing } = searching;
  const cursor = cursorOf(app);
  const page = useRows(results?.query, cursor, typing);
  const hits = results?.hits ?? [];
  const now = Date.now();
  return (
    <div ref={page} class="page" role="group" aria-labelledby="title" tabIndex={-1} data-home={(!typing && cursor === undefined) || undefined}>
      <SearchForm app={app} state={state} searching={searching} />
      {/* It stays in the page, so that a screen reader hears each change. */}
      <p id="search-status" class="search-status quiet" role="status">{statusOf(searching)}</p>
      {hits.length > 0 && (
        <ul id="hits" class="hits" aria-label={texts.results} aria-busy={results!.busy}>
          {hits.map((hit) => <HitRow key={keyOf(hit)} app={app} hit={hit} current={keyOf(hit) === cursor} now={now} />)}
        </ul>
      )}
      <ProblemView app={app} problem={results?.problem?.text} group={results?.problem?.group === true} />
      {results?.next != null && !results.problem && (
        <p class="page-actions">
          <CommandButton app={app} id="moreHits" class="button is-framed">{results.busy ? texts.searching : hits.length > 0 ? texts.moreHits : texts.searchOn}</CommandButton>
        </p>
      )}
    </div>
  );
}

function statusOf({ results }: Searching): string {
  if (!results || (results.problem && !results.answered)) {
    return "";
  }
  const { hits, next, busy, answered, onlyGroup } = results;
  return busy ? texts.searching : !answered ? "" : [
    hits.length > 0 ? texts.hitsFound(hits.length, next !== null) : next !== null ? texts.noHitsYet : texts.noHits,
    onlyGroup !== undefined && texts.onlyGroup(onlyGroup),
  ].filter(Boolean).join(" ");
}

function ProblemView({ app, problem, group }: { app: App; problem: string | undefined; group: boolean }) {
  return (
    <div role="alert">
      {problem && (
        <p class="search-problem">
          <span id="search-problem" class="error">{problem}</span>{" "}
          {!group && <button class="button is-framed" onClick={() => tryAgain(app)}>{texts.tryAgain}</button>}
        </p>
      )}
    </div>
  );
}

/** One field is enough. A narrow window folds the others once something was searched. */
function SearchForm({ app, state, searching }: { app: App; state: State; searching: Searching }) {
  const { form, error, typing, wide, results } = searching;
  const fields = useRef<HTMLFormElement>(null);
  const needsGroup = results?.problem?.group === true;
  useLayoutEffect(() => {
    if (typing && !fields.current!.contains(document.activeElement)) {
      fields.current!.querySelector<HTMLElement>(needsGroup ? "#search-groups" : "#search-subject")!.focus();
    }
  }, [typing]);
  useLayoutEffect(() => {
    if (needsGroup) {
      fields.current!.querySelector<HTMLElement>("#search-groups")!.focus();
    }
  }, [needsGroup]);
  const all = !state.narrow || wide;
  const field = (name: keyof Query, label: string, more: { type?: "date"; describedby?: string; list?: string; placeholder?: string; home?: boolean } = {}) => (
    <>
      <label class="search-label" for={`search-${name}`}>{label}</label>
      <input id={`search-${name}`} class="field search-field" type={more.type ?? "text"} value={form[name]} maxLength={more.type ? undefined : 500}
        autocomplete="off" autocapitalize="none" spellcheck={false} enterkeyhint="search" list={more.list} placeholder={more.placeholder} aria-describedby={more.describedby}
        aria-invalid={(name === "groups" && needsGroup) || undefined} data-home={(more.home && typing) || undefined}
        onFocus={() => typeInForm(app)} onInput={(event) => changeForm(app, { [name]: event.currentTarget.value })} />
    </>
  );
  return (
    <form ref={fields} class="search" role="search" aria-label={texts.searchLabel} onSubmit={(event) => {
      event.preventDefault();
      submit(app);
    }}>
      <div class="search-words">
        <div class="search-part">{field("subject", texts.searchSubject, { describedby: "search-hint search-error", home: true })}</div>
        <button class="button is-framed" type="submit">{texts.search}</button>
      </div>
      {state.narrow && (
        <button class="button search-fold" type="button" aria-expanded={all} onClick={() => showFields(app, !wide)}>
          <span aria-hidden="true">{all ? "▾ " : "▸ "}</span><bdi>{texts.searchLimits(form.author, form.groups, form.first, form.last)}</bdi>
        </button>
      )}
      {all && (
        <div class="search-limits">
          <div class="search-part">{field("author", texts.searchAuthor, { describedby: "search-hint search-error" })}</div>
          <div class="search-part">
            {field("groups", texts.searchGroups, { describedby: needsGroup ? "search-problem" : "search-groups-hint", list: "search-names", placeholder: texts.allGroups })}
            <datalist id="search-names">{(state.groups?.groups ?? []).map(({ name }) => <option key={name} value={name} />)}</datalist>
            {(form.groups !== "" || searching.from !== undefined) && !needsGroup && (
              <button class="button search-all" type="button" onClick={() => {
                changeForm(app, { groups: form.groups === "" ? searching.from! : "" });
                fields.current!.querySelector<HTMLElement>("#search-subject")!.focus();
              }}><bdi class="search-all-text">{form.groups === "" ? texts.onlyIn(searching.from!) : texts.allGroups}</bdi></button>
            )}
          </div>
          <div class="search-part">{field("first", texts.searchFirst, { type: "date" })}</div>
          <div class="search-part">{field("last", texts.searchLast, { type: "date" })}</div>
          <span id="search-groups-hint" class="spoken">{texts.searchGroupsHint}</span>
        </div>
      )}
      <p id="search-error" class="error search-error" role="alert">{error}</p>
      {all && <p id="search-hint" class="search-hint quiet">{texts.searchHint}</p>}
    </form>
  );
}

const stateText = ({ state }: FoundArticle) => ({ read: texts.wasRead, later: texts.keptForLater, unread: texts.isUnread, selected: texts.isUnread })[state];

/** Unread articles have a dot, since colour alone does not tell everybody. */
const markOf = ({ state }: FoundArticle) => ({ read: "", later: "◷", unread: "●", selected: "●" })[state];

interface RowProps {
  app: App;
  row: FoundArticle;
  class: string;
  current: boolean;
  now: number;
  /** What a screen reader says between the state and the age. */
  name: readonly string[];
  title: ComponentChildren;
  /** The columns between the title and the age. */
  columns?: ComponentChildren;
  thread?: boolean;
}

/** The button has all that the row says as its name. A click anywhere on the row does the same. */
function Row({ app, row, class: name, current, now, name: parts, title, columns, thread }: RowProps) {
  const key = keyOf(row);
  return (
    <li class={classes(name, row.state === "read" && "is-read", row.state === "later" && "is-later", current && "is-current")}
      onContextMenu={(event) => openPopup(app, { kind: "hit", key }, event)} onClick={() => openRow(app, key)}>
      <span class="thread-state"><span class="thread-mark" aria-hidden="true" title={stateText(row)}>{markOf(row)}</span></span>
      <span class="thread-title">
        <button class="hit-open" data-group={key} data-home={(current && !app.state.searching.typing) || undefined} tabIndex={current ? 0 : -1}
          aria-label={[stateText(row), ...parts, ageInWords(row.date, now)].filter(Boolean).join(", ")}
          onFocus={() => setCursor(app, key)}
          onClick={(event) => {
            event.stopPropagation();
            openRow(app, key);
          }}>{title}</button>
        {thread && (
          <button class="thread-show" tabIndex={-1} aria-label={texts.wholeThread} title={texts.wholeThread} onClick={(event) => {
            event.stopPropagation();
            openThread(app, key);
          }}>
            <svg class="symbol" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 5h16M9 12h11M9 19h11M5 9v10" /></svg>
          </button>
        )}
      </span>
      {columns}
      <span class="thread-age" title={fullDate(row.date)} aria-hidden="true">{age(row.date, now)}</span>
      <span class="thread-more"><PopupButton app={app} popup={{ kind: "hit", key }} name={parts[0]!} /></span>
    </li>
  );
}

function HitRow({ app, hit, current, now }: { app: App; hit: Hit; current: boolean; now: number }) {
  // The one where it opens comes first.
  const groups = [hit.group, ...hit.groups.map(({ group }) => group).filter((group) => group !== hit.group)].join(", ");
  return (
    <Row app={app} row={hit} class="thread hit" current={current} now={now} thread name={[hit.subject, hit.from, groups]}
      title={<bdi class="thread-subject">{hit.subject}</bdi>}
      columns={<>
        <span class="thread-author" aria-hidden="true"><bdi>{hit.from}</bdi></span>
        <span class="hit-groups" aria-hidden="true" title={groups}><bdi>{groups}</bdi></span>
      </>} />
  );
}

/** The whole thread of a hit, with the articles as its rows. */
export function ThreadView({ app, state, place }: { app: App; state: State; place: SearchPlace }) {
  const whole = state.searching.thread;
  const { thread, busy = true, problem, more, onlyGroup } = whole ?? {};
  const cursor = cursorOf(app);
  const page = useRows(whole?.of, cursor, false);
  const articles = rowsOf(app) as readonly ThreadArticle[];
  const now = Date.now();
  return (
    <div ref={page} class="page" role="group" aria-labelledby="title" tabIndex={-1} data-home={cursor === undefined || undefined}>
      <h2 class="whole-title"><bdi>{thread?.subject}</bdi></h2>
      <p class="search-status quiet" role="status">
        {busy ? texts.starting : thread && [
          texts.articlesInThread(articles.length), thread.startMissing && texts.threadStartMissing, more && texts.threadMore(articles.length), onlyGroup !== undefined && texts.onlyGroupThread(onlyGroup),
        ].filter(Boolean).join(" ")}
      </p>
      <ProblemView app={app} problem={problem?.text} group={false} />
      <ul id="whole-thread" class="hits" aria-label={texts.wholeThreadTitle}>
        {articles.map((article) => {
          const elsewhere = article.group !== place.thread!.group && article.group;
          return (
            <Row key={keyOf(article)} app={app} row={article} class="article-row" current={keyOf(article) === cursor} now={now}
              name={[article.from, elsewhere || "", texts.lines(article.lines)]}
              title={
                <span class={classes("article-row-title", `is-depth-${Math.min(article.depth, 6)}`)}>
                  <bdi class="article-row-author">{article.from}</bdi>
                  <span class="article-row-lines quiet">{texts.lines(article.lines)}</span>
                  {elsewhere && <bdi class="article-row-thread quiet">{elsewhere}</bdi>}
                </span>
              } />
          );
        })}
      </ul>
    </div>
  );
}
