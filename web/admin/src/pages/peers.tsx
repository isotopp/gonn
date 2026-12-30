import { useLayoutEffect, useMemo, useRef } from "preact/hooks";
import { smallLine, valueText, type Values } from "../../../shared/charts/chart";
import type { App } from "../logic/app";
import { fewer, highestOf, namesOf, valuesOf } from "../logic/history";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import { peerPlans, queuesPlan, takenBy, waitingFor } from "../logic/plans";
import { feedsText, type OutboundStats, type PeerDirections, type PeersAnswer, type Stats } from "../logic/stats";
import { duration } from "../logic/time";
import { Charts, PastView, Periods, refresh, useHistory } from "../views/charts";
import { Fact } from "../views/fact";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { Table } from "../views/table";

/** The peers with their feeds, and what the statistics have of the feeds to them. */
function usePeers(app: App) {
  const peers = useLoaded<PeersAnswer>(app, "/metrics/peers", { every: refresh });
  const stats = useLoaded<Stats>(app, "/stats", { every: refresh });
  return {
    peers: peers.data?.peers, stats: stats.data, error: peers.error ?? stats.error,
    reload: () => void Promise.all([peers.reload(), stats.reload()]),
  };
}

/** The period stays the same on the way from one page to the other. */
const periodIn = (app: App) => ({ period: app.state.place.query.period ?? "" });
const count = (value: number | null | undefined) => (value == null ? "–" : valueText(value, "count"));

// All peers

export function PeersPage({ app }: PageProps) {
  const { peers, stats, error, reload } = usePeers(app);
  return (
    <>
      <Periods app={app} />
      <Problem error={error} onRetry={reload} />
      {peers && stats && (peers.length > 0
        ? <Peers app={app} peers={peers} stats={stats} />
        : <p class="notice notice-text">This site has no peers yet. The handbook says how to agree on a feed with another site.</p>)}
    </>
  );
}

interface Row extends PeerDirections {
  readonly now: OutboundStats | undefined;
  readonly waiting: Values;
  /** The mean of the period, or null without a value. */
  readonly taken: number | null;
}

function Peers({ app, peers, stats }: { app: App; peers: readonly PeerDirections[]; stats: Stats }) {
  const filter = useQuery(app, "filter");
  const fed = peers.filter(({ outbound }) => outbound).map(({ name }) => name);
  const past = useHistory(app, fed.flatMap((name) => [waitingFor(name), takenBy(name)]));
  const { data } = past;
  const plans = useMemo(() => [queuesPlan(fed, data)], [fed.join("\n"), data]);
  const rows = useMemo(() => peers.map((peer): Row => {
    const taken = valuesOf(data, [takenBy(peer.name)]).filter((value) => value !== null);
    return {
      ...peer, now: stats.outbound.find(({ name }) => name === peer.name),
      waiting: peer.outbound ? fewer(valuesOf(data, [waitingFor(peer.name)]), 60) : [],
      taken: taken.length > 0 ? taken.reduce((sum, value) => sum + value, 0) / taken.length : null,
    };
  }), [peers, stats, data]);
  // One unit for all, so that they can be compared.
  const most = Math.max(0, ...rows.map(({ taken }) => taken ?? 0));
  return (
    <>
      <PastView past={past}>{fed.length > 0 && <Charts plans={plans} past={past} />}</PastView>
      <Table<Row> label="Peers" rows={rows} rowId={({ name }) => name} empty="There are no peers." filter={peers.length > 10 ? filter : undefined} columns={[
        { title: "Peer", text: ({ name }) => name, show: ({ name }) => <a class="link" href={addressOf("/peers/:peer", { peer: name }, periodIn(app))}><bdi>{name}</bdi></a> },
        { title: "Waiting now", number: true, text: ({ now }) => count(now?.waiting) },
        {
          title: "Waiting in this time", text: ({ waiting }) => (waiting.length > 0 ? `up to ${count(highestOf(waiting))}` : "–"),
          show: ({ waiting }) => (waiting.length > 0 ? <Queue values={waiting} /> : "–"),
        },
        { title: "Took (mean)", number: true, text: ({ taken }) => (taken === null ? "–" : valueText(taken, "per-second", most)) },
        { title: "Connections", number: true, text: ({ now }) => count(now?.open_connections) },
        { title: "Feeds", text: feedsText, show: (peer) => feedsText(peer).replace(/(to|from) it( \(|)/g, (feed) => feed.replaceAll(" ", "\u00a0")) },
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
  const { peers, stats, error, reload } = usePeers(app);
  const name = params.peer!;
  const peer = peers?.find((peer) => peer.name === name);
  return (
    <>
      <Periods app={app} />
      <Problem error={error} onRetry={reload} />
      {peers && !peer && <p class="notice notice-text">gonn has no peer with this name. If it had one, the charts show what is left of its past.</p>}
      {peer && stats && <Present peer={peer} stats={stats} now={stats.outbound.find((one) => one.name === name)} />}
      {peer && !peer.outbound && (
        <div class="notice">
          <div class="notice-text">
            gonn sends nothing to this peer, so it has no numbers about it. What peers send is only counted for the whole
            site: <a class="link" href={addressOf("/feed", {}, periodIn(app))}>Feed</a>.
          </div>
        </div>
      )}
      {peers && (!peer || peer.outbound) && <PeerCharts app={app} name={name} />}
    </>
  );
}

function Present({ peer: { inbound, outbound }, stats, now }: { peer: PeerDirections; stats: Stats; now: OutboundStats | undefined }) {
  const state = (feed: { readonly paused: boolean } | null, without: string) => (feed ? feed.paused ? "paused" : "on" : without);
  return (
    <dl class="facts metrics-facts">
      <Fact name="Feed to it" value={state(outbound, "no agreement")} />
      <Fact name="Feed from it" value={state(inbound, "no agreement")} />
      {outbound && now && (
        <>
          <Fact name="Waiting now" value={now.waiting === null ? "unknown, the queue cannot be read" : count(now.waiting)} />
          <Fact name={`In the ${duration(stats.uptime_seconds)} since gonn started`} value={`took ${count(now.accepted)}, refused ${count(now.refused)}, deferred ${count(now.deferred)}`} />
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
