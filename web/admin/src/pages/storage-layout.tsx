import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import type { App } from "../logic/app";
import {
  buffersState, countText, fillText, junk, keepsText, ruleRows, sizeText, stagedSpace, trash, troublesOf,
  type Buffer, type Metabuf, type RuleRow, type Rules, type StagedSpace, type StorageAnswer,
} from "../logic/storage";
import { duration } from "../logic/time";
import { refresh } from "../views/charts";
import { KeepsText } from "../views/keeps";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { Table, type Column } from "../views/table";
import { BufferActions, JobPanels, MetabufRemoval, NewBuffer, NewMetabuf, RuleForm, Said, StagedActions, useOpenForm, useStorageJobs } from "./storage-changes";

/** What the buttons in the tables open. */
interface Openers {
  form(form: string): void;
  buffer(name: string): void;
  removal(metabuf: string): void;
}

/** The metabufs with their buffers, the rules, what is staged for them, and all that changes them. It needs full access. */
export function StorageLayout({ app }: { app: App }) {
  const { data, error, reload } = useLoaded<StorageAnswer>(app, "/storage", { every: refresh });
  const load = () => void reload();
  const jobs = useStorageJobs(app, load);
  const [what, name, open] = useOpenForm(app);
  /** The buffer or metabuf in a dialog. If it had changed, the page says that instead, until something else is asked. */
  const [asking, setAsking] = useState<{ readonly buffer?: string; readonly metabuf?: string; readonly at: number }>();
  /** What was done last, in words. `at` tells two of the same apart. */
  const [said, setSaid] = useState<{ readonly text: string; readonly at: number }>();
  const say = (text: string | undefined) => {
    setSaid((last) => (text === undefined ? undefined : { text, at: (last?.at ?? 0) + 1 }));
    load();
  };
  const closeForm = (text?: string) => {
    open("");
    say(text);
  };
  const ask = (about: { readonly buffer: string } | { readonly metabuf: string }) => {
    setSaid(undefined);
    setAsking((last) => ({ ...about, at: (last?.at ?? 0) + 1 }));
  };
  const quiet = () => {
    setSaid(undefined);
    setAsking(undefined);
  };
  const opens: Openers = {
    form: (form) => {
      quiet();
      open(form);
    },
    buffer: (buffer) => ask({ buffer }),
    removal: (metabuf) => ask({ metabuf }),
  };
  const rules = data?.rules ?? undefined;
  const next = rules && (rules.proposed ?? rules.active);
  const form = next && { app, next, onClose: closeForm };
  const dropped = () => say("What was staged is dropped.");
  return (
    <>
      <Problem error={error} onRetry={load} />
      {data === undefined && error === undefined && <p class="quiet">Loading…</p>}
      {said && <Said key={said.at} text={said.text} />}
      <JobPanels app={app} jobs={jobs} />
      {asking?.buffer !== undefined && (
        <BufferActions key={asking.at} app={app} name={asking.buffer} jobs={jobs} onClose={() => setAsking(undefined)} onDone={(text) => {
          setAsking(undefined);
          say(text);
        }} />
      )}
      {asking?.metabuf !== undefined && (
        <MetabufRemoval key={asking.at} app={app} name={asking.metabuf} onClose={(text) => {
          setAsking(undefined);
          say(text);
        }} />
      )}
      {data?.rules_error !== undefined && (
        <div class="notice staged">
          <p class="problem-text error">gonn cannot read the rules and what is staged: <bdi>{data.rules_error}</bdi></p>
          <StagedActions app={app} run={jobs.sync} readable={false} onAsk={quiet} onDropped={dropped} />
        </div>
      )}
      {rules?.proposed && <Staged rules={rules}><StagedActions app={app} run={jobs.sync} readable onAsk={quiet} onDropped={dropped} /></Staged>}
      {data && (
        <Metabufs metabufs={data.metabufs} staged={rules && stagedSpace(rules)} opens={rules && opens}>
          {form && what === "metabuf" && <NewMetabuf {...form} />}
          {form && what === "buffer" && <NewBuffer key={name} {...form} metabuf={name} />}
        </Metabufs>
      )}
      {rules && (
        <RuleTable app={app} rules={rules} metabufs={data!.metabufs} opens={opens}>
          {form && what === "rule" && <RuleForm key={name} {...form} name={name} />}
        </RuleTable>
      )}
    </>
  );
}

function Part({ id, title, children }: { id: string; title: string; children: ComponentChildren }) {
  return (
    <section class="storage-part" aria-labelledby={id}>
      <h2 id={id} class="storage-title">{title}</h2>
      {children}
    </section>
  );
}

/** What "apply" would change, in words. The tables below have it at its place. */
function Staged({ rules, children }: { rules: Rules; children: ComponentChildren }) {
  const { newMetabufs, oldMetabufs, newBuffers, wrongBuffers } = stagedSpace(rules);
  const changes = ruleRows(rules).filter(({ staged }) => staged);
  return (
    <section class="notice staged" aria-labelledby="staged-title">
      <h2 id="staged-title" class="notice-title">Staged, not in effect yet</h2>
      <ul class="staged-list">
        {newMetabufs.map((name) => <li key={`metabuf ${name}`}>New metabuf <bdi>{name}</bdi></li>)}
        {newBuffers.map((buffer) => (
          <li key={`buffer ${buffer.name}`}>
            New buffer <bdi>{buffer.name}</bdi> of {buffer.capacity_bytes === null ? <bdi class="error">{buffer.capacity_bytes_error}</bdi> : sizeText(buffer.capacity_bytes)} in metabuf <bdi>{buffer.metabuf}</bdi>
          </li>
        ))}
        {changes.map((row) => <li key={`rule ${row.rule.name}`}><RuleChange row={row} /></li>)}
        {oldMetabufs.map((name) => <li key={`old ${name}`}>Metabuf <bdi>{name}</bdi> goes</li>)}
        {wrongBuffers.map((name) => <li key={`wrong ${name}`} class="error">Buffer <bdi>{name}</bdi> is gone or different in the staged state. gonn does not apply that.</li>)}
      </ul>
      {children}
    </section>
  );
}

function RuleChange({ row: { rule, now, staged, moved, place, next } }: { row: RuleRow }) {
  const name = <>ule <bdi>{rule.name}</bdi></>;
  switch (staged) {
    case "new": return <>New r{name}, at place {next}: <Patterns of={rule.groups} /> to <bdi>{rule.to}</bdi></>;
    case "removed": return <>R{name} goes: <Patterns of={rule.groups} /> to <bdi>{rule.to}</bdi></>;
    case "moved": return <>R{name} moves from place {place} to {next}</>;
  }
  return (
    <>
      R{name} changes
      {now!.groups !== rule.groups && <>, takes <Patterns of={rule.groups} /> instead of <Patterns of={now!.groups} /></>}
      {now!.to !== rule.to && <>, to <bdi>{rule.to}</bdi> instead of <bdi>{now!.to}</bdi></>}
      {moved && <>, moves from place {place} to {next}</>}
    </>
  );
}

/** Patterns have no blanks, and may break after each comma. */
function Patterns({ of }: { of: string }) {
  return <bdi class="patterns">{of.split(/(?<=,)/).map((part, at) => <span key={at}>{at > 0 && <wbr />}{part}</span>)}</bdi>;
}

function Badge({ text, kind }: { text: string; kind?: "on" | "bad" | "staged" }) {
  return <span class={classes("space-badge", kind && `is-${kind}`)}>{text}</span>;
}

const columns = ["Buffer", "Size", "In use", "Articles"];

/** One table for all, since a site can have thirty buffers. Each metabuf has a line above its buffers. */
function Metabufs({ metabufs, staged, opens, children }: { metabufs: readonly Metabuf[]; staged: StagedSpace | undefined; opens: Openers | undefined; children: ComponentChildren }) {
  const unmeasured = metabufs.length > 0 && metabufs.every(({ keeps }) => keeps.why === "no_history" || keeps.why === "no_active_buffer");
  const added = (name: string) => staged?.newBuffers.filter(({ metabuf }) => metabuf === name) ?? [];
  return (
    <Part id="metabufs" title="Metabufs">
      <p class="storage-intro quiet">Rules send articles to a metabuf. It writes its buffers in turn, and when it is full, a new article overwrites the oldest. How long it keeps them is an estimate: its size by what came in the last day.{unmeasured && " gonn has not measured a whole day yet, so there is none."}</p>
      {opens && (
        <p class="group-actions">
          <button class="button is-framed" onClick={() => opens.form("buffer")}>New buffer…</button>
          <button class="button is-framed" onClick={() => opens.form("metabuf")}>New metabuf…</button>
        </p>
      )}
      {children}
      {metabufs.length === 0 && !staged?.newMetabufs.length ? <p class="table-empty quiet">There are no metabufs.</p> : (
        <div class="table-scroll space" tabIndex={0} role="group" aria-label="Metabufs and their buffers">
          <table class="table-rows">
            <thead>
              <tr>{columns.map((title, at) => <th key={title} scope="col" class={classes("table-head", at > 0 && "is-number")}>{title}</th>)}</tr>
            </thead>
            {metabufs.map((metabuf) => (
              <tbody key={metabuf.name}>
                <MetabufRow metabuf={metabuf} goes={staged?.oldMetabufs.includes(metabuf.name) ?? false} filled={added(metabuf.name).length > 0} opens={opens} />
                {metabuf.buffers.map((buffer) => <BufferRow key={buffer.name} buffer={buffer} opens={opens} />)}
                {added(metabuf.name).map((buffer) => <NewBufferRow key={buffer.name} buffer={buffer} />)}
              </tbody>
            ))}
            {staged?.newMetabufs.map((name) => (
              <tbody key={`new ${name}`}>
                <tr class="table-row space-metabuf is-staged"><th class="table-cell" scope="rowgroup" colSpan={columns.length}><span class="space-name"><bdi>{name}</bdi><Badge text="staged: new" kind="staged" />{opens && <MetabufButtons name={name} empty={added(name).length === 0} opens={opens} />}</span></th></tr>
                {added(name).map((buffer) => <NewBufferRow key={buffer.name} buffer={buffer} />)}
              </tbody>
            ))}
          </table>
        </div>
      )}
    </Part>
  );
}

function MetabufButtons({ name, empty, opens }: { name: string; empty: boolean; opens: Openers }) {
  return (
    <span class="space-buttons">
      <button class="button is-framed is-small" aria-label={`Add a buffer to ${name}…`} onClick={() => opens.form(`buffer ${name}`)}>Add a buffer…</button>
      {empty && <button class="button is-framed is-small" aria-label={`Remove metabuf ${name}…`} onClick={() => opens.removal(name)}>Remove…</button>}
    </span>
  );
}

function MetabufRow({ metabuf, goes, filled, opens }: { metabuf: Metabuf; goes: boolean; filled: boolean; opens: Openers | undefined }) {
  const { name, keeps, oldest, buffers } = metabuf;
  const troubles = troublesOf(metabuf);
  return (
    <tr class={classes("table-row space-metabuf", goes && "is-staged")}>
      <th class="table-cell" scope="rowgroup" colSpan={columns.length}>
        <span class="space-head">
          <span class="space-name"><bdi>{name}</bdi>{goes && <Badge text="staged: goes" kind="staged" />}{opens && !goes && <MetabufButtons name={name} empty={buffers.length === 0 && !filled} opens={opens} />}</span>
          <span class="space-facts">
            {keeps.why !== "no_active_buffer" && <span class="quiet">Keeps articles: </span>}<KeepsText keeps={keeps} short={keeps.why === "no_history"} />
            {name === junk && <span class="space-note quiet">Only for articles whose groups are all unknown. No rule applies to them.</span>}
            {oldest && <span class="space-note quiet">Its oldest article came {ago(oldest.arrived)} ago.</span>}
            {buffers.length === 0 && <span class="space-note quiet">No buffers</span>}
          </span>
        </span>
        {troubles.map(({ about, text }, at) => <span key={at} class="space-note error"><bdi>{about}</bdi>: <bdi>{text}</bdi></span>)}
      </th>
    </tr>
  );
}

const ago = (time: string) => duration(Math.max(0, (Date.now() - Date.parse(time)) / 1000));

function BufferRow({ buffer, opens }: { buffer: Buffer; opens: Openers | undefined }) {
  const { name, missing, capacity_bytes, used_bytes, data_bytes, articles } = buffer;
  return (
    <tr class="table-row">
      <th class="table-cell space-buffer" scope="row"><span class="space-name"><bdi>{name}</bdi>{buffersState(buffer).map((state) => <Badge key={state.text} {...state} />)}{opens && !missing && <button class="button is-framed is-small" aria-label={`Change buffer ${name}…`} onClick={() => opens.buffer(name)}>Change…</button>}</span></th>
      <td class="table-cell is-number">{missing ? "–" : sizeText(capacity_bytes)}</td>
      <td class="table-cell is-number">{missing ? "–" : fillText(used_bytes, data_bytes)}</td>
      <td class="table-cell is-number">{missing ? "–" : countText(articles)}</td>
    </tr>
  );
}

function NewBufferRow({ buffer: { name, capacity_bytes } }: { buffer: StagedSpace["newBuffers"][number] }) {
  return (
    <tr class="table-row is-staged">
      <th class="table-cell space-buffer" scope="row"><span class="space-name"><bdi>{name}</bdi><Badge text="staged: new" kind="staged" /></span></th>
      <td class="table-cell is-number">{capacity_bytes === null ? "unknown" : sizeText(capacity_bytes)}</td>
      <td class="table-cell is-number">–</td>
      <td class="table-cell is-number">–</td>
    </tr>
  );
}

/** So many rules get a field to look for one. */
const many = 12;

function RuleTable({ app, rules, metabufs, opens, children }: { app: App; rules: Rules; metabufs: readonly Metabuf[]; opens: Openers; children: ComponentChildren }) {
  const filter = useQuery(app, "rule");
  const rows = ruleRows(rules);
  const keeps = (to: string) => {
    const metabuf = metabufs.find(({ name }) => name === to);
    return to === trash ? "Not stored" : metabuf ? keepsText(metabuf.keeps).text : "";
  };
  const staged = { new: "staged: new", changed: "staged: changed", moved: "staged: moved", removed: "staged: goes" };
  const ruleColumns: readonly Column<RuleRow>[] = [
    {
      title: "Rule", text: ({ rule, next, place }) => `${next ?? place} ${rule.name}`,
      show: ({ rule, next, place, staged: what }) => (
        <span class="space-name">
          <span class="rule-place quiet">{what === "removed" ? "–" : `${next}.`}</span>
          <bdi>{rule.name}</bdi>
          {what && <Badge text={staged[what]} kind="staged" />}
          {what && place !== undefined && next !== undefined && place !== next && <span class="rule-now quiet">now {place}.</span>}
          {what !== "removed" && <button class="button is-framed is-small" aria-label={`Change rule ${rule.name}…`} onClick={() => opens.form(`rule ${rule.name}`)}>Change…</button>}
        </span>
      ),
    },
    {
      title: "Takes", text: ({ rule, now }) => `${rule.groups} ${now?.groups ?? ""}`,
      show: ({ rule, now, rest }) => (
        <>
          {rest ? <>Everything else <bdi class="quiet">{rule.groups}</bdi></> : <Patterns of={rule.groups} />}
          {now && now.groups !== rule.groups && <span class="rule-now quiet">now <Patterns of={now.groups} /></span>}
        </>
      ),
    },
    {
      title: "Goes to", text: ({ rule, now }) => `${rule.to} ${now?.to ?? ""} ${keeps(rule.to)}`,
      show: ({ rule, now }) => (
        <>
          <span class="rule-to">to </span><bdi>{rule.to}</bdi>
          {now && now.to !== rule.to && <span class="rule-now quiet">now <bdi>{now.to}</bdi></span>}
          <span class="keeps-note quiet">{keeps(rule.to)}</span>
        </>
      ),
    },
  ];
  return (
    <Part id="rules" title="Rules">
      <p class="storage-intro quiet">gonn asks them in this order. The first that takes one of an article’s groups decides for the whole article.</p>
      <p class="group-actions"><button class="button is-framed" onClick={() => opens.form("rule")}>New rule…</button></p>
      {children}
      <div class="rules">
        <Table label="Storage rules" columns={ruleColumns} rows={rows} rowId={({ rule, staged }) => `${rule.name} ${staged === "removed"}`} empty="There are no rules." {...(rows.length > many ? { filter } : {})} />
      </div>
    </Part>
  );
}
