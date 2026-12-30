// Which charts the pages have. Each answers a question that an operator has, so there are
// few of them; Prometheus has every series.

import { highestOf, label, valuesOf, type ChartPlan, type History } from "./history";

const fast = "99 of 100 took less time than this.";
const commands = ["check", "takethis", "ihave"].map((command) => ({ label: command.toUpperCase(), command }));

export const feedPlans: readonly ChartPlan[] = [
  {
    title: "Articles by decision", unit: "per-second", form: "areas",
    note: "What gonn did with what peers offered and sent. Refused are mostly articles that it had already. Junk and spam got into none of their groups; the page Spam has the spam alone.",
    // Junk and spam are one, since a chart has five colours.
    series: [["accepted"], ["refused"], ["rejected"], ["deferred"], ["junk", "spam"]]
      .map((decisions) => ({ label: decisions.join(" and "), of: decisions.map((decision) => `gonn_articles_total{decision="${decision}"}`) })),
  },
  {
    title: "Size of accepted articles", unit: "bytes-per-second", form: "areas",
    series: [{ label: "All peers", of: ["gonn_accepted_bytes_total"] }],
  },
  {
    title: "Time to answer peers", unit: "seconds", beside: "highest", sparse: true,
    note: fast, empty: "No peer sent anything in this time.",
    series: commands.map(({ label, command }) => ({ label, of: [`gonn_transit_reply_duration_seconds{command="${command}"}`] })),
  },
  {
    title: "Offers put off", unit: "per-second",
    note: "“In transfer” is normal with several peers. The others mean that gonn could not take articles.",
    series: [["in transfer", "in_transfer"], ["admission stopped", "admission_stopped"], ["store error", "store_error"]]
      .map(([label, reason]) => ({ label: label!, of: [`gonn_offers_deferred_total{reason="${reason}"}`] })),
  },
];

/** The queue of a peer, as the history names it. */
export const waitingFor = (peer: string) => `gonn_outbound_waiting{peer=${label(peer)}}`;
export const takenBy = (peer: string) => `gonn_outbound_replies_total{peer=${label(peer)},result="accepted"}`;

/** The queues that were the longest, with the longest first. */
export function queuesPlan(peers: readonly string[], history: History | undefined): ChartPlan {
  const all = peers.map((peer) => ({ label: peer, of: [waitingFor(peer)], highest: highestOf(valuesOf(history, [waitingFor(peer)])) }));
  const some = all.filter(({ highest }) => highest > 0).sort((a, b) => b.highest - a.highest);
  return {
    title: some.length > 5 ? "The five longest queues" : "Queues", unit: "count", beside: "highest",
    note: "Articles that wait for a peer. A queue that only grows belongs to a peer that is down or too slow.",
    empty: "No article waited for a peer in this time.",
    series: some.slice(0, 5).map(({ label, of }) => ({ label, of })),
  };
}

export function peerPlans(peer: string): readonly ChartPlan[] {
  const name = label(peer);
  return [
    {
      title: "Articles that wait for it", unit: "count", form: "areas", beside: "highest",
      series: [{ label: "Waiting", of: [waitingFor(peer)] }],
    },
    {
      title: "Its answers", unit: "per-second", form: "areas",
      note: "Refused are mostly articles that it had already from others.",
      series: ["accepted", "refused", "deferred"].map((result) => ({ label: result, ...(result === "deferred" ? { look: 4 } : {}), of: [`gonn_outbound_replies_total{peer=${name},result="${result}"}`] })),
    },
    {
      title: "Time until it answers", unit: "seconds", beside: "highest", sparse: true,
      note: fast, empty: "It answered nothing in this time.",
      series: commands.map(({ label, command }) => ({ label, of: [`gonn_outbound_round_trip_seconds{peer=${name},command="${command}"}`] })),
    },
    {
      title: "Connections to it", unit: "count", beside: "lowest", note: "Open and logged in.",
      series: [{ label: "Open", of: [`gonn_outbound_connections{peer=${name}}`] }],
    },
  ];
}

export const storagePlans: readonly ChartPlan[] = [
  {
    title: "Free space", unit: "bytes", form: "areas", beside: "lowest", note: "On the filesystem of the storage directory.",
    series: [{ label: "Free", of: ["gonn_storage_free_bytes"] }],
  },
  {
    title: "How busy the writer is", unit: "share", form: "areas", beside: "highest", note: "One writer files all articles. Above 80 %, the feed soon has to wait for it.",
    series: [{ label: "Busy", of: ["gonn_filing_busy_seconds_total"] }],
  },
  {
    title: "Time for commits and syncs", unit: "seconds", beside: "highest", sparse: true, note: fast, empty: "Nothing was written in this time.",
    series: [
      { label: "Commit of the writer", of: ["gonn_filing_batch_duration_seconds"] },
      { label: "Whole sync round", of: ["gonn_sync_round_duration_seconds"] },
      { label: "Sync of the article store", of: ['gonn_database_sync_duration_seconds{database="articles"}'] },
    ],
  },
  {
    title: "Work left for compactions", unit: "bytes", form: "areas", beside: "highest", note: "It goes up and down. If it grows for hours, the disk is too slow for the feed.",
    series: [{ label: "Left", of: ["gonn_article_store_compaction_debt_bytes"] }],
  },
];

export const syncsOf = (buffer: string) => `gonn_spool_sync_duration_seconds{buffer=${label(buffer)}}`;

/** The buffers whose syncs were the slowest. */
export function buffersPlan(buffers: readonly string[], history: History | undefined): ChartPlan {
  const all = buffers.map((buffer) => ({ label: buffer, of: [syncsOf(buffer)], highest: highestOf(valuesOf(history, [syncsOf(buffer)])) }));
  // As they are named, if all have a place, so that each keeps its colour.
  const some = all.length > 5 ? all.filter(({ highest }) => highest > 0).sort((a, b) => b.highest - a.highest).slice(0, 5) : all;
  return {
    title: all.length > 5 ? "Syncs of the five slowest buffers" : "Syncs of the buffers", unit: "seconds", beside: "highest", sparse: true,
    note: fast, empty: "No buffer was synced in this time.",
    series: some.map(({ label, of }) => ({ label, of })),
  };
}

export const readerPlans: readonly ChartPlan[] = [
  {
    title: "Posts", unit: "per-second", note: "Answered are all posts to groups without a moderator, taken or not.",
    series: [
      { label: "answered", of: ["gonn_reader_post_duration_seconds_count"] },
      { label: "mailed to moderators", of: ["gonn_posts_forwarded_total"] },
      { label: "over a limit", of: ['gonn_posts_over_limit_total{limit="posts"}', 'gonn_posts_over_limit_total{limit="moderated"}'] },
      { label: "mail failed", of: ["gonn_posts_forward_failed_total"] },
    ],
  },
  {
    title: "How long readers wait", unit: "seconds", beside: "highest", sparse: true, note: fast, empty: "Nobody posted or opened a group in this time.",
    series: [
      { label: "For the answer to a post", of: ["gonn_reader_post_duration_seconds"] },
      { label: "For a group in the web newsreader", of: ['gonn_web_reader_request_duration_seconds{call="GET /groups/{group}/menu"}'] },
    ],
  },
  {
    title: "Requests of the web newsreader", unit: "per-second", form: "areas", note: "Failed is an error of gonn. The log has the cause.",
    series: ["ok", "refused", "failed", "aborted"].map((result) => ({ label: result, of: [`gonn_web_reader_requests_total{result="${result}"}`] })),
  },
  {
    title: "Sessions in the web newsreader", unit: "count", form: "areas", beside: "highest", note: "Those with a request in the last ten minutes. Each device has its own.",
    series: [{ label: "Active", of: ["gonn_web_reader_sessions_active"] }],
  },
];

const off = "gonn has no values for this. Searches may be switched off (search.enabled).";
const searches = (kind: string, result: string) => `gonn_searches_total{kind="${kind}",result="${result}"}`;

export const searchPlans: readonly ChartPlan[] = [
  {
    title: "Searches", unit: "per-second", form: "areas", empty: off, note: "One request of a reader can need several.",
    series: [
      { label: "searches", of: [searches("search", "ok")] },
      { label: "threads looked up", of: [searches("thread", "ok")] },
      { label: "failed", of: [searches("search", "failed"), searches("thread", "failed")] },
      { label: "aborted", of: [searches("search", "aborted"), searches("thread", "aborted")] },
    ],
  },
  {
    title: "Time for a search", unit: "seconds", beside: "highest", sparse: true, note: fast, empty: "Nobody searched in this time.",
    series: [
      { label: "Search", of: ['gonn_search_duration_seconds{kind="search"}'] },
      { label: "Thread", of: ['gonn_search_duration_seconds{kind="thread"}'] },
    ],
  },
  {
    title: "How far the header file is behind", unit: "seconds", form: "areas", beside: "highest", empty: off,
    note: "Searches do not find articles newer than this. While gonn makes the first file, it can be weeks.",
    series: [{ label: "Behind", of: ["gonn_search_lag_seconds"] }],
  },
  {
    title: "Size of the header file", unit: "bytes", form: "areas", beside: "highest", empty: off,
    series: [{ label: "Size", of: ["gonn_search_size_bytes"] }],
  },
];

const spamChecks = ["body", "sender", "host", "crosspost", "binary"];
const spamHits = (check: string, action: string) => `gonn_spam_hits_total{check=${label(check)},action="${action}"}`;

/** A chart has room for five lines, so that of the rules is one of its own. */
export const spamChecksPlan: ChartPlan = {
  title: "Hits by check", unit: "per-second",
  note: "Reported and dropped together. An article counts once for each check that it hits.",
  series: spamChecks.map((check) => ({ label: check, of: [spamHits(check, "report"), spamHits(check, "drop")] })),
};

export const spamOfPeer = (peer: string) => `gonn_spam_peer_hits_total{peer=${label(peer)}}`;
export const spamOfRule = (rule: string) => `gonn_spam_rule_hits_total{rule=${label(rule)}}`;

/** The five of some series with the most hits, the most first. */
function mostHits(names: readonly string[], seriesOf: (name: string) => string, history: History | undefined): ChartPlan["series"] {
  const all = names.map((name) => ({ label: name, of: [seriesOf(name)], sum: valuesOf(history, [seriesOf(name)]).reduce<number>((sum, value) => sum + (value ?? 0), 0) }));
  return all.filter(({ sum }) => sum > 0).sort((a, b) => b.sum - a.sum).slice(0, 5).map(({ label, of }) => ({ label, of }));
}

export function spamPeersPlan(peers: readonly string[], history: History | undefined): ChartPlan {
  return {
    title: "Hits by peer", unit: "per-second", note: `Hits on articles that a peer sent.${peers.length > 5 ? " These are the five peers with the most." : ""}`,
    empty: peers.length > 0 ? "No article of a peer had a hit in this time." : "No peer sends articles to this site.",
    series: mostHits(peers, spamOfPeer, history),
  };
}

/** The rules by name, or without names, for an account that may not see them, all together. */
export function spamRulesPlan(rules: readonly string[] | undefined, total: number, history: History | undefined): ChartPlan {
  const empty = total > 0 ? "No rule had a hit in this time." : "This site has no rules for the filter.";
  if (!rules || total === 0) {
    return {
      title: "Hits of the rules", unit: "per-second", note: "All rules together.", empty,
      series: total === 0 ? [] : [["reported", "report"], ["dropped", "drop"]].map(([label, action]) => ({ label: label!, of: [spamHits("rule", action!)] })),
    };
  }
  return {
    title: "Hits by rule", unit: "per-second", empty,
    note: `Rules that let articles through count too.${total > 5 ? " These are the five rules with the most hits." : ""}`,
    series: mostHits(rules, spamOfRule, history),
  };
}
