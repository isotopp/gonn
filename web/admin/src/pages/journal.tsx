import type { ComponentChildren } from "preact";
import { useId, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { useApp } from "../../../shared/views/use";
import { areas, logins, wordsFor } from "../logic/actions";
import type { App } from "../logic/app";
import { endOf, filterNames, filterOf, Journal as Entries, kinds, loginText, pageSize, spans, whoOf, type Entry, type Filter } from "../logic/journal";
import { dayOf, fromField, offsetAt, timeOf, toField, zone } from "../logic/local";
import type { PageProps } from "../logic/pages";
import { Field, type FieldInput } from "../views/field";
import { Problem } from "../views/problem";

export function Journal({ app, query }: PageProps) {
  const filter = filterOf(query);
  const journal = useJournal(app, filter);
  const { entries, stale, more, arrived, error, loadingOlder, olderError } = useApp(journal);
  const [list, end] = [useRef<HTMLDivElement>(null), useRef<HTMLDivElement>(null)];
  const filtered = Object.keys(filter).length > 0;

  const showArrived = () => {
    journal.showArrived();
    // The button is gone now.
    list.current?.focus({ preventScroll: true });
    list.current?.scrollIntoView();
  };
  const showOlder = async () => {
    await journal.showOlder();
    if (!journal.state.more) {
      end.current?.focus({ preventScroll: true });
    }
  };

  return (
    <>
      <Filters app={app} filter={filter} entries={entries} />
      <Problem error={error} onRetry={() => void journal.reload()} />
      <div class="journal-bar">
        <span class="journal-count" role="status">
          {!stale && <span class="quiet">{countText(entries.length, more)}</span>}
          {arrived > 0 && <button class="button is-main journal-arrived" onClick={showArrived}>{arrivedText(arrived)}</button>}
        </span>
        <span class="quiet">Times: <bdi>{zone(new Date())}</bdi></span>
      </div>
      <div ref={list} class="journal-list" tabIndex={-1} role="group" aria-label="Entries, the latest first" aria-busy={stale}>
        {daysOf(entries).map(({ day, key, entries }) => (
          <section key={key} aria-label={day}>
            <h2 class="journal-day">{day}</h2>
            <ul class="journal-entries">{entries.map((entry) => <Line key={entry.id} entry={entry} />)}</ul>
          </section>
        ))}
      </div>
      {entries.length === 0 && error === undefined && (
        <p class="quiet">{stale ? "Loading…" : filtered ? "No entry matches the filters." : "Nothing has been changed yet."}</p>
      )}
      <Problem error={olderError} />
      <div ref={end} class="journal-end" tabIndex={-1}>
        {!stale && more && <button class="button is-framed" aria-busy={loadingOlder} onClick={() => void showOlder()}>{loadingOlder ? "Loading…" : "Show older entries"}</button>}
        {!stale && !more && entries.length > pageSize && <p class="quiet">These are all. gonn keeps the last 10,000 changes, and logins for 90 days.</p>}
      </div>
    </>
  );
}

/** The entries for a filter. Those of the one before stay until there are others. */
function useJournal(app: App, filter: Filter): Entries {
  const last = useRef<Entries>(undefined);
  const journal = useMemo(() => new Entries(app, filter, last.current?.state.entries), [app, JSON.stringify(filter)]);
  last.current = journal;
  useLayoutEffect(() => {
    journal.start();
    return () => journal.stop();
  }, [journal]);
  return journal;
}

function countText(count: number, more: boolean): string {
  return more ? `The latest ${count} entries` : count === 1 ? "1 entry" : `${count} entries`;
}

function arrivedText(count: number): string {
  // Short enough for the line on a phone.
  return count > pageSize ? `Over ${pageSize} new entries` : count === 1 ? "1 new entry" : `${count} new entries`;
}

/** The entries by day. If the clock was put back, a day comes twice, since the order is that of the changes. */
function daysOf(entries: readonly Entry[]): { day: string; key: string; entries: Entry[] }[] {
  const now = offsetAt(new Date());
  const days: { day: string; key: string; entries: Entry[] }[] = [];
  for (const entry of entries) {
    const time = new Date(entry.time);
    const offset = offsetAt(time);
    // In summer, the times of a winter day are not those of the zone now.
    const day = offset === now ? dayOf(time) : `${dayOf(time)} (${offset})`;
    if (days.at(-1)?.day !== day) {
      days.push({ day, key: `${day} ${days.filter((other) => other.day === day).length}`, entries: [] });
    }
    days.at(-1)!.entries.push(entry);
  }
  return days;
}

function Line({ entry }: { entry: Entry }) {
  const { action, about, about_count: count, details, error } = entry;
  const end = endOf(entry);
  const time = new Date(entry.time);
  const words = wordsFor(action);
  const others = count - about.length;
  const login = loginText(entry, timeOf);
  return (
    <li class={classes("journal-entry", end === "Failed" && "is-failed")}>
      <time class="journal-time" dateTime={entry.time} title={`${dayOf(time)}, ${timeOf(time)} ${offsetAt(time)}; in UTC ${entry.time}`}>{timeOf(time)}</time>
      <span class="journal-by">{entry.by !== "" && <span class="spoken">by </span>}<bdi title={entry.user === undefined ? undefined : "The command said who ran it. gonn cannot check that."}>{whoOf(entry)}</bdi></span>
      <div class="journal-what">
        <p class="journal-action">
          <strong><bdi>{words ?? action}</bdi></strong>
          {about.length > 0 && ": "}
          {about.map((name, at) => <>{at > 0 && ", "}<bdi>{name}</bdi></>)}
          {others > 0 && ` and ${others} more`}
        </p>
        <p class="journal-details quiet code">
          {words && <bdi>{action}</bdi>}
          {details && <bdi>{details}</bdi>}
        </p>
        {login && <p class="journal-details"><bdi>{login}</bdi></p>}
        {(entry.old !== undefined || entry.new !== undefined) && (
          <dl class="journal-values">
            {entry.old !== undefined && <><dt class="quiet">Before</dt><dd class="journal-value code"><bdi>{entry.old}</bdi></dd></>}
            {entry.new !== undefined && <><dt class="quiet">After</dt><dd class="journal-value code"><bdi>{entry.new}</bdi></dd></>}
          </dl>
        )}
        {error !== undefined && <p class={classes("journal-reason", end === "Failed" && "error")}><bdi>{error}</bdi></p>}
      </div>
      <span class="journal-result">{end}</span>
    </li>
  );
}

const spanTexts: Record<keyof typeof spans, string> = { "1h": "Last hour", "24h": "Last 24 hours", "7d": "Last 7 days", "30d": "Last 30 days" };

function Filters({ app, filter, entries }: { app: App; filter: Filter; entries: readonly Entry[] }) {
  // The names that were seen here help with typing.
  const seen = useRef({ by: new Set(["command", app.state.session?.name ?? "command"]), about: new Set<string>() });
  for (const entry of entries) {
    if (entry.by !== "") {
      seen.current.by.add(whoOf(entry));
    }
    entry.about.forEach((name) => seen.current.about.add(name));
  }
  const { kind = "", action = "", time = "", from = "", to = "" } = filter;
  const wrongOrder = time === "between" && from !== "" && to !== "" && from >= to;
  return (
    <section class="journal-filters" aria-label="Filters">
      <Field label="Show">
        {(input) => (
          <Choice input={input} value={kind} onChange={(kind) => app.setQuery({ kind })}>
            <option value="">All changes</option>
            {Object.entries(kinds).map(([name, text]) => <option key={name} value={name}>{text}</option>)}
          </Choice>
        )}
      </Field>
      <Field label="Who">
        {(input) => <Exact input={input} value={filter.by} seen={seen.current.by} placeholder="Anyone" onChange={(by) => app.setQuery({ by })} />}
      </Field>
      <div class="journal-kind">
        <Field label="What">
          {(input) => (
            <Choice input={input} value={action} onChange={(action) => app.setQuery({ action })}>
              <option value="">Everything</option>
              {action && !wordsFor(action) && <option value={action}>{action}</option>}
              {[...areas, { title: "Logins", actions: logins }].map(({ title, actions }) => (
                <optgroup key={title} label={title}>
                  {Object.entries(actions).map(([name, words]) => <option key={name} value={name}>{words}</option>)}
                </optgroup>
              ))}
            </Choice>
          )}
        </Field>
      </div>
      <Field label="About">
        {(input) => <Exact input={input} value={filter.about} seen={seen.current.about} placeholder="Anything" onChange={(about) => app.setQuery({ about })} />}
      </Field>
      <Field label="When">
        {(input) => (
          <Choice input={input} value={time} onChange={(time) => app.setQuery({ time, from: "", to: "" })}>
            <option value="">Any time</option>
            {Object.keys(spans).map((span) => <option key={span} value={span}>{spanTexts[span]}</option>)}
            <option value="between">Between…</option>
          </Choice>
        )}
      </Field>
      {time === "between" && (
        <>
          <div class="journal-moment">
            <Field label="From">{(input) => <Moment input={input} value={from} onChange={(from) => app.setQuery({ from })} />}</Field>
          </div>
          <div class="journal-moment">
            <Field label="Until" error={wrongOrder ? "This is not after the beginning." : undefined}>
              {(input) => <Moment input={input} value={to} onChange={(to) => app.setQuery({ to })} />}
            </Field>
          </div>
        </>
      )}
      {Object.keys(filter).length > 0 && (
        <button class="button is-framed journal-clear" onClick={(event) => {
          // It goes away with the filters.
          event.currentTarget.closest("section")?.querySelector("select")?.focus();
          app.setQuery(Object.fromEntries(filterNames.map((name) => [name, ""])));
        }}>Clear filters</button>
      )}
    </section>
  );
}

function Choice({ input, value, onChange, children }: { input: FieldInput; value: string; onChange: (value: string) => void; children: ComponentChildren }) {
  return <select {...input} value={value} onChange={(event) => onChange(event.currentTarget.value)}>{children}</select>;
}

/** What is typed, and the value that it began with. Another value from outside replaces it. */
function useDraft(value: string, text: string) {
  const [draft, setDraft] = useState({ value, text });
  return [draft.value === value ? draft.text : text, (value: string, text: string) => setDraft({ value, text })] as const;
}

/** How many names the browser gets to offer. */
const offered = 200;

/** A field for a whole name. It counts when it is one of those seen, or finished with Enter or by leaving the field. */
function Exact({ input, value = "", seen, placeholder, onChange }: {
  input: FieldInput; value?: string | undefined; seen: ReadonlySet<string>; placeholder: string; onChange: (value: string) => void;
}) {
  const id = useId();
  const [text, setDraft] = useDraft(value, value);
  const take = (typed: string, finished: boolean) => {
    const name = typed.trim();
    const counts = finished || name === "" || seen.has(name);
    setDraft(counts ? name : value, typed);
    if (counts && name !== value) {
      onChange(name);
    }
  };
  return (
    <>
      <input {...input} list={id} value={text} placeholder={placeholder} autocomplete="off" autocapitalize="none" spellcheck={false}
        onInput={(event) => take(event.currentTarget.value, false)} onChange={(event) => take(event.currentTarget.value, true)} />
      <datalist id={id}>{[...seen].slice(0, offered).map((name) => <option key={name} value={name} />)}</datalist>
    </>
  );
}

/** A field for a date and time in the browser's zone. The value is in UTC. */
function Moment({ input, value, onChange }: { input: FieldInput; value: string; onChange: (value: string) => void }) {
  const [text, setDraft] = useDraft(value, toField(value));
  return (
    <input {...input} type="datetime-local" value={text} onInput={(event) => {
      const typed = event.currentTarget.value;
      const time = fromField(typed);
      setDraft(time ?? value, typed);
      if (time !== undefined && time !== value) {
        onChange(time);
      }
    }} />
  );
}
