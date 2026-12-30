import type { ComponentChildren } from "preact";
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

/** The metabufs with their buffers, the rules, and what is staged for both. It needs full access. */
export function StorageLayout({ app }: { app: App }) {
  const { data, error, reload } = useLoaded<StorageAnswer>(app, "/storage", { every: refresh });
  const rules = data?.rules ?? undefined;
  return (
    <>
      <Problem error={error} onRetry={() => void reload()} />
      {data === undefined && error === undefined && <p class="quiet">Loading…</p>}
      {data?.rules_error !== undefined && (
        <div class="notice problem"><p class="notice-text problem-text error">gonn cannot read the rules and what is staged: <bdi>{data.rules_error}</bdi></p></div>
      )}
      {rules?.proposed && <Staged rules={rules} />}
      {data && <Metabufs metabufs={data.metabufs} staged={rules && stagedSpace(rules)} />}
      {rules && <RuleTable app={app} rules={rules} metabufs={data!.metabufs} />}
      {data && <Commands />}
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
function Staged({ rules }: { rules: Rules }) {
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
      <StagedActions />
    </section>
  );
}

/** How the staged changes take effect. The commands have to do for now. */
function StagedActions() {
  return <p class="staged-actions"><span class="code">gonn storage sync</span> applies them.</p>;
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
function Metabufs({ metabufs, staged }: { metabufs: readonly Metabuf[]; staged: StagedSpace | undefined }) {
  const unmeasured = metabufs.length > 0 && metabufs.every(({ keeps }) => keeps.why === "no_history" || keeps.why === "no_active_buffer");
  const added = (name: string) => staged?.newBuffers.filter(({ metabuf }) => metabuf === name) ?? [];
  return (
    <Part id="metabufs" title="Metabufs">
      <p class="storage-intro quiet">Rules send articles to a metabuf. It writes its buffers in turn, and when it is full, a new article overwrites the oldest. How long it keeps them is an estimate: its size by what came in the last day.{unmeasured && " gonn has not measured a whole day yet, so there is none."}</p>
      {metabufs.length === 0 && !staged?.newMetabufs.length ? <p class="table-empty quiet">There are no metabufs.</p> : (
        <div class="table-scroll space" tabIndex={0} role="group" aria-label="Metabufs and their buffers">
          <table class="table-rows">
            <thead>
              <tr>{columns.map((title, at) => <th key={title} scope="col" class={classes("table-head", at > 0 && "is-number")}>{title}</th>)}</tr>
            </thead>
            {metabufs.map((metabuf) => (
              <tbody key={metabuf.name}>
                <MetabufRow metabuf={metabuf} goes={staged?.oldMetabufs.includes(metabuf.name) ?? false} />
                {metabuf.buffers.map((buffer) => <BufferRow key={buffer.name} buffer={buffer} />)}
                {added(metabuf.name).map((buffer) => <NewBufferRow key={buffer.name} buffer={buffer} />)}
              </tbody>
            ))}
            {staged?.newMetabufs.map((name) => (
              <tbody key={`new ${name}`}>
                <tr class="table-row space-metabuf is-staged"><th class="table-cell" scope="rowgroup" colSpan={columns.length}><span class="space-name"><bdi>{name}</bdi><Badge text="staged: new" kind="staged" /></span></th></tr>
                {added(name).map((buffer) => <NewBufferRow key={buffer.name} buffer={buffer} />)}
              </tbody>
            ))}
          </table>
        </div>
      )}
    </Part>
  );
}

function MetabufRow({ metabuf, goes }: { metabuf: Metabuf; goes: boolean }) {
  const { name, keeps, oldest, buffers } = metabuf;
  const troubles = troublesOf(metabuf);
  return (
    <tr class={classes("table-row space-metabuf", goes && "is-staged")}>
      <th class="table-cell" scope="rowgroup" colSpan={columns.length}>
        <span class="space-head">
          <span class="space-name"><bdi>{name}</bdi>{goes && <Badge text="staged: goes" kind="staged" />}</span>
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

function BufferRow({ buffer }: { buffer: Buffer }) {
  const { name, missing, capacity_bytes, used_bytes, data_bytes, articles } = buffer;
  return (
    <tr class="table-row">
      <th class="table-cell space-buffer" scope="row"><span class="space-name"><bdi>{name}</bdi>{buffersState(buffer).map((state) => <Badge key={state.text} {...state} />)}</span></th>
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

function RuleTable({ app, rules, metabufs }: { app: App; rules: Rules; metabufs: readonly Metabuf[] }) {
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
      <div class="rules">
        <Table label="Storage rules" columns={ruleColumns} rows={rows} rowId={({ rule, staged }) => `${rule.name} ${staged === "removed"}`} empty="There are no rules." {...(rows.length > many ? { filter } : {})} />
      </div>
    </Part>
  );
}

/** The commands that change the storage, as long as the page has nothing for it. */
function Commands() {
  return (
    <details class="storage-commands">
      <summary>Commands that change this</summary>
      <dl class="storage-command-list">
        {([
          ["gonn storage buffer add", "stages a new buffer"], ["gonn storage metabuf add", "stages a metabuf, and metabuf remove its removal"],
          ["gonn storage rule set", "stages a new or changed rule, and rule remove its removal"], ["gonn storage sync", "applies what is staged"],
          ["gonn storage buffer retire", "closes a buffer to new articles, at once"], ["gonn storage buffer drain", "throws away all articles in a buffer, at once"],
          ["gonn storage buffer remove", "deletes an empty retired buffer, at once"],
        ] as const).map(([command, what]) => <div key={command} class="storage-command"><dt class="code">{command}</dt><dd class="storage-command-text">{what}</dd></div>)}
      </dl>
    </details>
  );
}
