import { useMemo } from "preact/hooks";
import type { App } from "../logic/app";
import { namesOf } from "../logic/history";
import type { PageProps } from "../logic/pages";
import { spamChecksPlan, spamOfPeer, spamOfRule, spamPeersPlan, spamRulesPlan } from "../logic/plans";
import { apart, fateText, findsText, limitText, quietText, hitsOfFlood, type Flood, type Recent, type SpamFilter } from "../logic/spam";
import { clock } from "../logic/time";
import { numberText, plural, sourceText } from "../logic/words";
import { Charts, PastView, Periods, useHistory } from "../views/charts";
import { HitsLink } from "../views/hits-link";
import { PageLink } from "../views/link";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { Table } from "../views/table";
import { lookEvery } from "./peer";

const floodsChapter = "/handbooks/operator/handbook/19-spam-filter#floods";

/** What the spam filter found. The other pages of the filter change it. */
export function SpamPage({ app }: PageProps) {
  const { data: filter, error, reload } = useLoaded<SpamFilter>(app, "/spam", { every: lookEvery });
  return (
    <>
      <Problem error={error} onRetry={() => void reload()} />
      {filter && <>
        <Floods app={app} floods={filter.floods} />
        <Checks app={app} filter={filter} />
        <Periods app={app} />
        <Past app={app} filter={filter} />
      </>}
    </>
  );
}

function Floods({ app, floods: { running, largest } }: { app: App; floods: SpamFilter["floods"] }) {
  return (
    <section class="overview-part" aria-labelledby="floods">
      <h2 id="floods" class="overview-title">Floods</h2>
      <p class="spam-text" role="status">{running === 0 ? "No flood runs now." : `${plural(running, "flood runs", "floods run")} now.`}</p>
      {running > 0 && <>
        <Table<Flood & { id: string }> label="Floods that run now" empty="" rowId={({ id }) => id}
          rows={largest.map((flood, at) => ({ ...flood, id: `${flood.first} ${flood.check} ${at}` }))} columns={[
            { title: "Found by", text: ({ check }) => check, show: (flood) => <><HitsLink app={app} query={hitsOfFlood(flood)}>{flood.check}</HitsLink><span class="fact-hint quiet">{findsText(flood.check)}</span><span class="spam-below">From <bdi>{sourceText(flood)}</bdi></span></> },
            { title: "First sent by", wide: true, long: true, text: sourceText },
            { title: "Over limit", number: true, text: ({ articles }) => numberText(articles) },
            { title: "What happens", text: fateText },
            { title: "Since", wide: true, text: ({ first }) => clock(Date.parse(first), Date.now()) },
            { title: "Latest", wide: true, text: ({ last }) => clock(Date.parse(last), Date.now()) },
          ]} />
        {running > largest.length && <p class="spam-text quiet">These are the largest {largest.length}.</p>}
        <p class="spam-text"><a class="link" href={floodsChapter}>What to do about a flood</a></p>
      </>}
    </section>
  );
}

interface Row {
  readonly check: string;
  readonly mode: string;
  readonly about: string;
  readonly hits: Recent;
}

function Checks({ app, filter }: { app: App; filter: SpamFilter }) {
  const { checks, rules, rule_hits, exempt_moderated } = filter;
  const quiet = quietText(filter);
  const rows: Row[] = [
    ...checks.map((check) => ({ check: check.check, mode: check.mode, about: [findsText(check.check), limitText(check)].filter(Boolean).join(": "), hits: check.hits })),
    {
      check: "rules", mode: "–", hits: rule_hits,
      about: rules.total === 0 ? "none" : `${numberText(rules.total)} in all${rules.over > 0 ? `, ${numberText(rules.over)} past ${rules.over === 1 ? "its" : "their"} last day` : ""}`,
    },
  ];
  return (
    <section class="overview-part" aria-labelledby="checks">
      <h2 id="checks" class="overview-title">Checks</h2>
      {quiet && <p class="notice notice-text spam-quiet">{quiet}</p>}
      {filter.without_copies && <p class="notice notice-text spam-copies">gonn drops articles and keeps no copies of them. <PageLink to="/spam/checks">Make the buffer for the copies</PageLink></p>}
      <Table label="Checks of the spam filter" rows={rows} rowId={({ check }) => check} empty="" columns={[
        { title: "Check", text: ({ check, about }) => `${check} ${about}`, show: ({ check, about, mode }) => <>{check !== "rules" ? <HitsLink app={app} query={{ check }}>{check}</HitsLink> : app.state.session?.access === "full" ? <PageLink to="/spam/rules">{check}</PageLink> : check}<span class="fact-hint quiet">{about}</span>{mode !== "–" && <span class="spam-below">Mode: {mode}</span>}</> },
        { title: "Mode", wide: true, text: ({ mode }) => mode },
        { title: "Last day", number: true, text: ({ hits }) => apart(hits.last_day, hits.dropped_last_day).join(", "), show: ({ hits }) => <Hits texts={apart(hits.last_day, hits.dropped_last_day)} /> },
        { title: "Last week", number: true, text: ({ hits }) => apart(hits.last_week, hits.dropped_last_week).join(", "), show: ({ hits }) => <Hits texts={apart(hits.last_week, hits.dropped_last_week)} /> },
      ]} />
      <p class="spam-text quiet">
        “report” only counts, and “drop” keeps the article out of its groups. {exempt_moderated ? "Articles whose groups here are all moderated are not checked." : "Articles in moderated groups are checked too."}
      </p>
      {app.state.session?.access === "full" && <p class="spam-text"><PageLink to="/spam/checks">Change the modes and limits</PageLink></p>}
    </section>
  );
}

const Hits = ({ texts }: { texts: readonly string[] }) => <>{texts.map((text) => <span key={text} class="spam-hits">{text}</span>)}</>;

function Past({ app, filter: { peers, rules } }: { app: App; filter: SpamFilter }) {
  const [senders, named] = [peers.map(({ name }) => name), rules.most_hits];
  // Their order changes with each hit, which is no reason to ask again.
  const series = [...new Set([
    ...namesOf([spamChecksPlan, spamRulesPlan(undefined, rules.total, undefined)]), ...[...senders].sort().map(spamOfPeer), ...[...named ?? []].sort().map(spamOfRule),
  ])];
  const names = useMemo(() => series, [series.join("\n")]);
  const past = useHistory(app, names);
  const { data } = past;
  const plans = useMemo(() => [spamChecksPlan, spamPeersPlan(senders, data), spamRulesPlan(named, rules.total, data)], [names, rules.total, data]);
  return <PastView past={past}><Charts plans={plans} past={past} /></PastView>;
}
