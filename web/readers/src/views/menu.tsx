import { useLayoutEffect, useRef } from "preact/hooks";
import type { MenuArticle } from "../logic/api";
import type { App } from "../logic/app";
import { texts } from "../logic/texts";
import { age, ageInWords, fullDate } from "../logic/time";
import { hiddenThreads, pageNumber, rowsOf, type Found, type Row, type Visit } from "../logic/visit";
import { classes } from "../../../shared/views/classes";
import { CommandButton } from "./command";
import { openPopup, PopupButton } from "./popup";

/**
 * The menu is a treegrid: rows with a button in them, of which many can be
 * selected and some opened. Its aria-selected knows only yes and no, so a
 * thread that is partly selected says "2 of 5 selected" in its text, right
 * after the label. The focus is on the row of the cursor, so that a screen
 * reader reads the row after each key.
 */
export function MenuView({ app, visit }: { app: App; visit: Visit }) {
  const menu = useRef<HTMLDivElement>(null);
  const ruler = useRef<HTMLDivElement>(null);
  const rows = rowsOf(visit);
  const { page, pages } = pageNumber(visit);
  const now = Date.now();

  useLayoutEffect(() => {
    const measure = () => {
      const height = ruler.current?.offsetHeight;
      if (menu.current && height) {
        app.measure(Math.floor(menu.current.clientHeight / height));
      }
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(menu.current!);
    return () => observer.disconnect();
  }, [visit.menu]);

  useLayoutEffect(() => {
    if (!visit.found?.typing) {
      menu.current?.querySelector<HTMLElement>("[data-home]")?.focus();
    }
  }, [visit.menu, page, visit.cursor, visit.open, visit.found?.typing, !visit.found]);

  return (
    <div class="menu-view">
    {visit.found && <FindView app={app} found={visit.found} group={visit.menu.group} of={visit.menu.threads.length} />}
    <div ref={menu} class="menu-space">
      <div ref={ruler} class="menu-ruler" aria-hidden="true" />
      {rows.length === 0 ? visit.found ? <p class="menu-empty" tabIndex={-1} data-home={!visit.found.typing || undefined}>{texts.foundThreads(0, 0)}</p> : (
        <p class="menu-empty" tabIndex={-1} data-home>{texts.emptyMenu}{hiddenThreads(visit) > 0 && ` ${texts.hidden(hiddenThreads(visit))}.`}</p>
      ) : (
        <div id="menu" class="menu" role="treegrid" aria-multiselectable="true" aria-label={`${texts.menuOf(visit.menu.group)}, ${texts.page(page, pages)}`}>
          {rows.map((row, at) => <RowView key={`${row.thread}/${row.article}`} app={app} row={row} at={at} current={at === visit.cursor} now={now} />)}
        </div>
      )}
    </div>
    </div>
  );
}

/** The field above the rows. Enter or the arrow down leads to them. */
function FindView({ app, found, group, of }: { app: App; found: Found; group: string; of: number }) {
  const field = useRef<HTMLInputElement>(null);
  useLayoutEffect(() => {
    if (found.typing) {
      field.current?.focus();
    }
  }, [found.typing]);
  return (
    <div class="find" role="search">
      <label class="spoken" for="find">{texts.findLabel(group)}</label>
      <input ref={field} id="find" class="field find-field" type="text" placeholder={texts.findLabel(group)} autocomplete="off" autocapitalize="none" spellcheck={false}
        enterkeyhint="search" aria-describedby="find-count" value={found.query} data-home={found.typing || undefined}
        onFocus={() => !found.typing && app.find(found.query)} onInput={(event) => app.find(event.currentTarget.value)} />
      <span id="find-count" class="find-count quiet" role="status">{texts.foundThreads(found.threads.size, of)}</span>
      {found.threads.size > 0 && <CommandButton app={app} id="chooseFound" class="button">{app.allFoundChosen ? texts.releaseFound : texts.selectFound}</CommandButton>}
      <CommandButton app={app} id="endFind" class="button">{texts.close}</CommandButton>
    </div>
  );
}

function RowView({ app, row, at, current, now }: { app: App; row: Row; at: number; current: boolean; now: number }) {
  const child = row.article !== undefined;
  const single = row.open === undefined;
  return (
    <div
      role="row"
      class={classes(
        child ? "article-row" : "thread", row.chosen === "all" && "is-selected", row.chosen === "some" && "is-partly-selected", row.byRule && "is-by-rule", row.hidden && "is-hidden",
        row.read && "is-read", row.later && "is-later", current && "is-current",
      )}
      aria-level={child ? 2 : 1}
      aria-selected={row.chosen === "all"}
      aria-expanded={single ? undefined : row.open}
      aria-label={rowName(app, row, now)}
      tabIndex={current ? 0 : -1}
      data-home={(current && !app.state.visit?.found?.typing) || undefined}
      onContextMenu={(event) => openPopup(app, { kind: "row", at }, event)}
      onClick={(event) => (event.shiftKey ? app.chooseTo(at) : app.toggleRow(at))}
    >
      <span role="gridcell" class="thread-state">
        {labelled(app) && <span class="thread-label">{row.label}</span>}
        <span class="thread-mark" aria-hidden="true" title={signsOf(app, row).find(([sign]) => sign === "★")?.[1]}>{row.byRule ? (row.chosen === "all" ? "★" : "☆") : row.chosen === "all" ? "✓" : row.chosen === "some" ? "–" : ""}</span>
        {row.chosen === "some" && <span class="spoken">{texts.someSelected(row.chosenCount, row.numbers.length)}</span>}
        {row.read && <span class="spoken">{texts.wasRead}</span>}
      </span>
      <span role="gridcell" class="thread-title">
        {single ? <span class="thread-open" /> : (
          <button
            class="thread-open"
            tabIndex={-1}
            aria-label={row.open ? texts.closeThread : texts.openThread(row.source.articles.length)}
            title={row.open ? texts.closeThread : texts.openThread(row.source.articles.length)}
            onClick={(event) => {
              event.stopPropagation();
              app.openRow(at, !row.open);
            }}
          >
            <span aria-hidden="true">{row.open ? "▾" : "▸"}</span>
          </button>
        )}
        {/* The mark has the star already. */}
        <SignView signs={signsOf(app, row).filter(([sign]) => sign !== "★")} />
        {child ? <ChildTitle row={row} at={at} /> : <bdi class="thread-subject">{row.source.subject}</bdi>}
        {single && (
          <button
            class="thread-show"
            tabIndex={-1}
            aria-label={texts.showArticle}
            title={texts.showArticle}
            onClick={(event) => {
              event.stopPropagation();
              app.peekRow(at);
            }}
          >
            <svg class="symbol" viewBox="0 0 24 24" aria-hidden="true"><path d="M2 12s4-7 10-7 10 7 10 7-4 7-10 7S2 12 2 12Z" /><circle cx="12" cy="12" r="3" /></svg>
          </button>
        )}
      </span>
      {!child && <span role="gridcell" class="thread-author"><bdi>{row.first.from}</bdi></span>}
      <span role="gridcell" class="thread-count">
        {!single && <><span aria-hidden="true">{row.source.articles.length}</span><span class="spoken">{texts.articles(row.source.articles.length)}</span></>}
      </span>
      <span role="gridcell" class="thread-age" title={fullDate(row.first.date)}>
        <span aria-hidden="true">{age(row.first.date, now)}</span>
        <span class="spoken">{ageInWords(row.first.date, now)}</span>
      </span>
      <span role="gridcell" class="thread-more">
        <PopupButton app={app} popup={{ kind: "row", at }} name={child ? row.first.from : row.source.subject} />
      </span>
    </div>
  );
}

/** A narrow window has no labels: they help only with a keyboard, and the subject needs the room. */
const labelled = (app: App) => app.singleKeys && !app.state.narrow;

/** What a screen reader says for a row: its texts without the names of the buttons. */
function rowName(app: App, row: Row, now: number): string {
  const { subject, articles } = row.source;
  const child = row.article !== undefined;
  return [
    labelled(app) && row.label,
    row.chosen === "some" && texts.someSelected(row.chosenCount, row.numbers.length),
    row.read && texts.wasRead,
    ...signsOf(app, row).map(([, text]) => text),
    !child && subject,
    row.first.from,
    child ? texts.lines(row.first.lines) : articles.length > 1 && texts.articles(articles.length),
    ageInWords(row.first.date, now),
  ].filter(Boolean).join(", ");
}

/** At the top of a page, an article says again which thread it belongs to. */
function ChildTitle({ row, at }: { row: Row; at: number }) {
  return (
    <span class={classes("article-row-title", depthClass(row.first))}>
      <bdi class="article-row-author">{row.first.from}</bdi>
      <span class="article-row-lines quiet">{texts.lines(row.first.lines)}</span>
      {at === 0 && <bdi class="article-row-thread quiet">{row.source.subject}</bdi>}
    </span>
  );
}

const depthClass = ({ depth }: MenuArticle) => `is-depth-${Math.min(depth, 6)}`;

/** A rule is named, so that the reader can tell why, and change it. */
function signsOf(app: App, { why, later, hidden, byRule }: Row): [sign: string, text: string][] {
  const signs: [string, string][] = [];
  if (later) {
    signs.push(["◷", texts.keptForLater]);
  }
  if (why?.answersOwn) {
    signs.push(["↩", texts.answersYou]);
  }
  if (why?.rule && (hidden || byRule)) {
    signs.push(hidden ? ["⊘", `${texts.hiddenByRule}: ${app.ruleText(why.rule)}`] : ["★", `${texts.byRule}: ${app.ruleText(why.rule)}`]);
  }
  return signs;
}

function SignView({ signs }: { signs: readonly [sign: string, text: string][] }) {
  return (
    <>
      {signs.map(([sign, text]) => (
        <span key={text} class="thread-sign" title={text}>
          <span aria-hidden="true">{sign}</span>
          <span class="spoken">{text}</span>
        </span>
      ))}
    </>
  );
}
