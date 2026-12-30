import type { ComponentChildren } from "preact";
import { useLayoutEffect, useMemo, useRef } from "preact/hooks";
import { smallLine, valueText, type Values } from "../../../shared/charts/chart";
import { classes } from "../../../shared/views/classes";
import type { App } from "../logic/app";
import { fewer, highestOf, namesOf, valuesOf } from "../logic/history";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import { peerPlans, queuesPlan, takenBy, waitingFor } from "../logic/plans";
import type { Numbers, Peer } from "../logic/overview";
import { feedsOf, listed, type ListedPeer, type PeerList } from "../logic/peers";
import type { OutboundStats, Stats } from "../logic/stats";
import { Charts, PastView, Periods, refresh, useHistory } from "../views/charts";
import { Fact } from "../views/fact";
import { useLoaded } from "../views/load";
import { Answers, lookEvery, ManagedPeer, NoPeer } from "./peer";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { Table } from "../views/table";

/** The period stays the same on the way from one page to the other. */
const periodIn = (app: App) => ({ period: app.state.place.query.period ?? "" });
const count = (value: number | null | undefined) => (value == null ? "–" : valueText(value, "count"));

// All peers

/** The state of each peer is for all accounts, and the settings only for those with full access. */
export function PeersPage({ app }: PageProps) {
  return app.state.session!.access === "full" ? <AllOfPeers app={app} /> : <StateOfPeers app={app} />;
}

function AllOfPeers({ app }: { app: App }) {
  const { data, error, reload } = useLoaded<PeerList>(app, "/peers", { every: lookEvery });
  const peers = useMemo(() => data && listed(data), [data]);
  return (
    <>
      <p class="account-actions account-state"><a class="button is-framed accounts-add" href={addressOf("/new-peer")}>Add a peer</a></p>
      <List app={app} peers={peers} error={error} reload={reload} />
    </>
  );
}

function StateOfPeers({ app }: { app: App }) {
  const { data, error, reload } = useLoaded<Numbers>(app, "/overview", { every: lookEvery });
  return <List app={app} peers={data?.peers} error={error} reload={reload} />;
}

function List({ app, peers, error, reload }: { app: App; peers: readonly ListedPeer[] | undefined; error: unknown; reload: () => Promise<void> }) {
  return (
    <>
      <Periods app={app} />
      <Problem error={error} onRetry={() => void reload()} />
      {peers && (peers.length > 0
        ? <Peers app={app} peers={peers} />
        : <p class="notice notice-text">This site has no peers yet. The handbook says how to agree on a feed with another site.</p>)}
    </>
  );
}

interface Row extends ListedPeer {
  readonly past: Values;
  /** The mean of the period, or null without a value. */
  readonly taken: number | null;
}

function Peers({ app, peers }: { app: App; peers: readonly ListedPeer[] }) {
  const filter = useQuery(app, "filter");
  const fed = peers.filter(({ outbound }) => outbound).map(({ name }) => name);
  const past = useHistory(app, fed.flatMap((name) => [waitingFor(name), takenBy(name)]));
  const { data } = past;
  const plans = useMemo(() => [queuesPlan(fed, data)], [fed.join("\n"), data]);
  const rows = useMemo(() => peers.map((peer): Row => {
    const taken = valuesOf(data, [takenBy(peer.name)]).filter((value) => value !== null);
    return {
      ...peer, past: peer.outbound ? fewer(valuesOf(data, [waitingFor(peer.name)]), 60) : [],
      taken: taken.length > 0 ? taken.reduce((sum, value) => sum + value, 0) / taken.length : null,
    };
  }), [peers, data]);
  // One unit for all, so that they can be compared.
  const most = Math.max(0, ...rows.map(({ taken }) => taken ?? 0));
  return (
    <>
      <PastView past={past}>{fed.length > 0 && <Charts plans={plans} past={past} />}</PastView>
      <Table<Row> label="Peers" rows={rows} rowId={({ name }) => name} empty="There are no peers." filter={peers.length > 10 ? filter : undefined} columns={[
        {
          title: "Peer", long: true, text: ({ name, legacy }) => `${name}${legacy ? " legacy" : ""}`,
          show: ({ name, legacy }) => (
            <>
              <a class="link" href={addressOf("/peers/:peer", { peer: name }, periodIn(app))}><bdi>{name}</bdi></a>
              {legacy && <span class="quiet"> legacy</span>}
            </>
          ),
        },
        // In this order, a phone has room for the state and the queue.
        {
          title: "Feeds", text: (peer) => feedsOf(peer).join(", ") || "none",
          show: (peer) => {
            const feeds = feedsOf(peer);
            return feeds.length === 0 ? "none" : feeds.map((feed) => <span key={feed} class={classes("peer-feed", feed.includes("not connected") && "peer-away")}>{feed}</span>);
          },
        },
        { title: "Waiting now", number: true, text: ({ outbound }) => count(outbound?.waiting) },
        { title: "Connections", number: true, text: ({ outbound }) => count(outbound?.connections) },
        {
          title: "Waiting in this time", text: ({ past }) => (past.length > 0 ? `up to ${count(highestOf(past))}` : "–"),
          show: ({ past }) => (past.length > 0 ? <Queue values={past} /> : "–"),
        },
        { title: "Took (mean)", number: true, text: ({ taken }) => (taken === null ? "–" : valueText(taken, "per-second", most)) },
      ]} />
    </>
  );
}

/** Its line has its own height, since it says whether the queue grows. The number says how long it is. */
function Queue({ values }: { values: Values }) {
  const place = useRef<HTMLSpanElement>(null);
  const highest = highestOf(values);
  useLayoutEffect(() => place.current!.replaceChildren(smallLine(values, Math.max(highest, 10))), [values]);
  return <span class="queue"><span ref={place} /><span class="quiet">up to {count(highest)}</span></span>;
}

// One peer

export function PeerPage({ app, params }: PageProps) {
  const name = params.peer!;
  const charts = <PeerCharts app={app} name={name} />;
  return app.state.session!.access === "full"
    ? <ManagedPeer key={name} app={app} name={name} charts={charts} notFed={<NotFed app={app} />} />
    : <StateOfPeer app={app} name={name} charts={charts} />;
}

/** What a read-only account sees. */
function StateOfPeer({ app, name, charts }: { app: App; name: string; charts: ComponentChildren }) {
  const overview = useLoaded<Numbers>(app, "/overview", { every: lookEvery });
  const stats = useLoaded<Stats>(app, "/stats", { every: refresh });
  const peers = overview.data?.peers;
  const peer = peers?.find((peer) => peer.name === name);
  return (
    <>
      <Periods app={app} />
      <Problem error={overview.error ?? stats.error} onRetry={() => void Promise.all([overview.reload(), stats.reload()])} />
      {peers && !peer && <NoPeer />}
      {peer && stats.data && <Present peer={peer} stats={stats.data} now={stats.data.outbound.find((one) => one.name === name)} />}
      {peer && !peer.outbound && <NotFed app={app} />}
      {peers && (!peer || peer.outbound) && charts}
    </>
  );
}

function NotFed({ app }: { app: App }) {
  return (
    <div class="notice">
      <div class="notice-text">
        gonn sends nothing to this peer, so it has no numbers about it. What peers send is only counted for the whole
        site: <a class="link" href={addressOf("/feed", {}, periodIn(app))}>Feed</a>.
      </div>
    </div>
  );
}

function Present({ peer: { inbound, outbound }, stats, now }: { peer: Peer; stats: Stats; now: OutboundStats | undefined }) {
  const state = (feed: { readonly paused: boolean } | null, without: string) => (feed ? feed.paused ? "paused" : "on" : without);
  return (
    <dl class="facts metrics-facts">
      <Fact name="Feed to it" value={state(outbound, "no agreement")} />
      <Fact name="Feed from it" value={state(inbound, "no agreement")} />
      {outbound && now && (
        <>
          <Fact name="Waiting now" value={now.waiting === null ? "unknown, the queue cannot be read" : count(now.waiting)} />
          <Answers stats={stats} now={now} />
        </>
      )}
    </dl>
  );
}

function PeerCharts({ app, name }: { app: App; name: string }) {
  const plans = useMemo(() => peerPlans(name), [name]);
  const past = useHistory(app, namesOf(plans));
  return <PastView past={past}><Charts plans={plans} past={past} /></PastView>;
}
