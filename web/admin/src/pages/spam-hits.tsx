import { useEffect, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import type { App } from "../logic/app";
import { visible } from "../logic/control";
import type { PageProps } from "../logic/pages";
import { addressOf, type Params } from "../logic/place";
import { findsText } from "../logic/spam";
import {
  articleAddress, countText, earlierText, floodText, foundByText, fromTheStart, groupsText, hitFilters, hitQuery, isFiltered, messageIdOf, rangeText, resultText, rowResultText,
  subjectText, type Hit, type HitPage, type HitRow,
} from "../logic/spam-hits";
import { clock } from "../logic/time";
import { sourceText } from "../logic/words";
import { Field } from "../views/field";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { FoundArticle } from "./spam-article";

/**
 * What the filter found, the latest first. The filters, the place in the list and the open
 * flood are in the address, so the way back from an article leads to the same view. It does
 * not load again by itself, so that nothing moves under the hand of who reads.
 */
export function SpamHitsPage({ app, query }: PageProps) {
  const { about = "" } = query;
  return (
    <>
      <Search app={app} about={about} />
      {about ? <FoundArticle app={app} id={about} /> : <Hits app={app} query={query} />}
    </>
  );
}

function Search({ app, about }: { app: App; about: string }) {
  const [draft, setDraft] = useState({ about, text: about });
  const text = draft.about === about ? draft.text : about;
  return (
    <form class="spam-search" role="search" onSubmit={(event) => {
      event.preventDefault();
      const id = messageIdOf(text);
      setDraft({ about: id, text: id });
      if (id !== about) {
        app.go(addressOf("/spam/hits", {}, { about: id }));
      }
    }}>
      <Field label="What became of an article?" hint="Its Message-ID, such as <a1@example.net>">
        {(input) => <input {...input} type="search" value={text} autocomplete="off" autocapitalize="none" spellcheck={false} onInput={(event) => setDraft({ about, text: event.currentTarget.value })} />}
      </Field>
      <button class="button is-framed">Look it up</button>
      {about && <a class="link" href={addressOf("/spam/hits")}>All hits</a>}
    </form>
  );
}

function Hits({ app, query }: { app: App; query: Params }) {
  const { data, error, loading, reload } = useLoaded<HitPage>(app, "/spam/hits", { query: hitQuery(query) });
  const range = useRef<HTMLParagraphElement>(null);
  const place = query.next ?? "";
  const shown = useRef(place);
  useEffect(() => {
    if (!loading && shown.current !== place) {
      shown.current = place;
      // The link that was pressed is below the list, and the next hits begin above it.
      range.current?.focus();
    }
  }, [loading, place]);
  return (
    <>
      <Filters app={app} query={query} choices={data?.choices} />
      <Problem error={error} onRetry={() => void reload()} />
      <div class="spam-range">
        <p ref={range} class="group-range quiet" tabIndex={-1} role="status">{data ? rangeText(data, isFiltered(query)) : error === undefined && "Loading…"}</p>
        {data && !place && <button class="button is-framed" onClick={() => query.until || query.open ? app.setQuery(fromTheStart) : void reload()}>Look for new ones</button>}
      </div>
      {data && data.rows.length > 0 && (
        <ul class={classes("hits", loading && "is-old")} aria-label="Hits, the latest first" aria-busy={loading}>
          {data.rows.map((row) => <Row key={row.id} app={app} query={query} row={row} until={data.until} />)}
        </ul>
      )}
      {data && (place || data.next > 0) && (
        <nav class="group-pager" aria-label="Parts of the list">
          {place && <a class="button is-framed" href={addressOf("/spam/hits", {}, { ...query, ...fromTheStart })}>The latest</a>}
          {data.next > 0 && <a class="button is-framed" href={addressOf("/spam/hits", {}, { ...query, open: "", until: String(data.until), next: String(data.next) })}>Older</a>}
        </nav>
      )}
      <p class="spam-text quiet">gonn keeps 10,000 hits, for 30 days at most. Of these, at most 100 are of the same text, sender or author, 100 of the same rule, and 100 of “crosspost” or “binary” from the same sender.</p>
    </>
  );
}

const names = { check: "Check", rule: "Rule", peer: "Peer", account: "Reader", action: "Says" } as const;

function Filters({ app, query, choices }: { app: App; query: Params; choices: HitPage["choices"] | undefined }) {
  const values: Record<(typeof hitFilters)[number], readonly string[]> = {
    check: choices ? [...choices.checks, "rule"] : [], rule: choices?.rules ?? [], peer: choices?.peers ?? [], account: choices?.accounts ?? [], action: ["report", "drop"],
  };
  const textOf = (name: string, value: string) => (name !== "check" ? value : value === "rule" ? "all rules" : `${value}: ${findsText(value)}`);
  return (
    <section class="journal-filters" aria-label="Filters">
      {hitFilters.map((name) => {
        const value = query[name] ?? "";
        // One from the address can be gone from the list.
        const all = value && !values[name].includes(value) ? [value, ...values[name]] : values[name];
        return (
          <Field key={name} label={names[name]}>
            {(input) => (
              <select {...input} value={value} onChange={(event) => app.setQuery({ ...fromTheStart, [name]: event.currentTarget.value })}>
                <option value="">All</option>
                {all.map((each) => <option key={each} value={each}>{textOf(name, each)}</option>)}
              </select>
            )}
          </Field>
        );
      })}
      {isFiltered(query) && (
        <button class="button is-framed journal-clear" onClick={(event) => {
          // It goes away with the filters.
          event.currentTarget.closest("section")?.querySelector("select")?.focus();
          app.setQuery({ ...fromTheStart, ...Object.fromEntries(hitFilters.map((name) => [name, ""])) });
        }}>Clear filters</button>
      )}
    </section>
  );
}

function Row({ app, query, row, until }: { app: App; query: Params; row: HitRow; until: number }) {
  const isFlood = row.hits > 1;
  const list = `hits-${row.id}`;
  return (
    <li class="hit-row">
      <Line hit={row} result={rowResultText(row)} />
      {(isFlood || row.earlier > 0) && (
        <p class="hit-flood">
          {isFlood && (
            // The place in the list stays with what is open, so that a new hit does not take the flood elsewhere.
            <button class="button is-framed" aria-expanded={row.opened !== undefined} aria-controls={row.opened ? list : undefined}
              onClick={() => app.setQuery(row.opened ? { open: "" } : { open: String(row.id), until: String(until) })}>
              <span aria-hidden="true">{row.opened ? "▾" : "▸"}</span> {floodText(row, Date.now())}
            </button>
          )}
          {row.earlier > 0 && <span class="quiet">{earlierText(row, query)}</span>}
        </p>
      )}
      {row.opened && <ul id={list} class="hits is-inner" aria-label={`Hits of this flood`}>{row.opened.map((hit) => <li key={hit.id} class="hit-row"><Line hit={hit} result={resultText(hit)} /></li>)}</ul>}
    </li>
  );
}

function Line({ hit, result }: { hit: Hit; result: string }) {
  const [groups, count] = [groupsText(hit), countText(hit)];
  return (
    <div class="hit">
      <time class="hit-time" dateTime={hit.time}>{clock(Date.parse(hit.time), Date.now())}</time>
      <div class="hit-what">
        <a class={classes("link hit-subject", hit.subject === null && "is-gone")} href={articleAddress(hit.message_id)}><bdi>{subjectText(hit)}</bdi></a>
        {hit.sender !== null ? <span class="hit-line"><bdi>{visible(hit.sender)}</bdi></span> : <span class="hit-line quiet code"><bdi>{visible(hit.message_id)}</bdi></span>}
        {groups && <span class="hit-line quiet"><bdi>{groups}</bdi></span>}
      </div>
      <div class="hit-found">
        <bdi>{foundByText(hit)}</bdi>
        {count && <span class="hit-line quiet">{count}</span>}
        <span class="hit-line quiet">from <bdi>{sourceText(hit)}</bdi></span>
      </div>
      <div class="hit-result">
        <span class={classes((hit.result === "dropped" || hit.result === "refused") && "hit-dropped")}>{result}</span>
        <span class="hit-line quiet">says {hit.action}</span>
      </div>
    </div>
  );
}
