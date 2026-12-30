// The peers with their settings, which only accounts with full access get, and what the
// pages say about them. internal/adminapi/peers.go has the calls.

import type { Marked } from "./app";
import { isAway, type Peer } from "./overview";
import { clock } from "./time";
import { numberText, plural } from "./words";

/** The settings of a peer. They are what its mark is about. A direction without an agreement is null. */
export interface PeerState {
  readonly name: string;
  /** Its feeds run without TLS and a login, and gonn knows it by its address. */
  readonly legacy: boolean;
  readonly inbound: {
    readonly username?: string;
    /** Where a legacy peer connects from. */
    readonly from?: readonly string[];
    readonly paused: boolean;
    readonly has_password: boolean;
  } | null;
  readonly outbound: {
    readonly address: string;
    readonly username?: string;
    readonly paused: boolean;
    /** The largest number of them. */
    readonly connections: number;
    readonly has_password: boolean;
    readonly tls_mode?: string;
    readonly tls_name?: string;
    readonly tls_ca?: string;
    readonly queue_window_seconds: number;
  } | null;
  readonly path_identities: readonly string[];
  readonly spam_report_only: boolean;
  readonly subscription: Patterns & { readonly effective: Patterns };
  /** The names of the logins of its staff, which can only change its subscription. */
  readonly management_users: readonly string[];
}

export interface Patterns {
  readonly allowed: string;
  readonly requested: string;
}

/** The answer of GET /peers. */
export interface PeerList {
  readonly peers: readonly (Marked<PeerState> & {
    readonly state: PeerState;
    /** null without a feed to the peer. `waiting` is null if the queue cannot be read. */
    readonly now: { readonly waiting: number | null; readonly connections: number } | null;
  })[];
}

/** The answer of GET /peers/{peer}. */
export interface OnePeer extends Marked<PeerState> {
  readonly state: PeerState;
  /** null if the queue cannot be read. */
  readonly now: PeerNow | null;
}

export interface PeerNow {
  readonly waiting: number;
  readonly in_transfer: number;
  readonly connections: number;
  /** Missing if no connection to it has failed since gonn started. */
  readonly last_failure?: PeerFailure;
}

export interface PeerFailure {
  readonly at: string;
  readonly step: string;
  readonly error: string;
  /** Whether the peer has answered offers since. */
  readonly over: boolean;
}

const failedSteps: Readonly<Record<string, string>> = {
  connect: "no connection", login: "login failed", negotiate: "broke off before the first article", session: "broke off", timeout: "no answer to an offer",
};

/** The latest failure of a connection in words, without the error. */
export function failureText({ at, step, over }: PeerFailure, now: number): string {
  return `${clock(Date.parse(at), now)}: ${failedSteps[step] ?? step}. ${over ? "It has answered offers since." : "It has answered no offer since."}`;
}

/** A peer in the list. For a read-only account, nobody knows here whether it is a legacy one. */
export interface ListedPeer extends Peer {
  readonly legacy?: boolean;
}

export function listed({ peers }: PeerList): ListedPeer[] {
  return peers.map(({ state: { name, legacy, inbound, outbound }, now }) => ({
    name, legacy, inbound: inbound && { paused: inbound.paused },
    outbound: outbound && { paused: outbound.paused, waiting: now?.waiting ?? null, connections: now?.connections ?? 0 },
  }));
}

/** The feeds in a few words, such as "to it (not connected)" and "from it (paused)". */
export function feedsOf(peer: Peer): string[] {
  const { inbound, outbound } = peer;
  const how = (words: string) => (words ? ` (${words})` : "");
  return [
    ...(outbound ? [`to it${how(outbound.paused ? "paused" : outbound.waiting !== null && isAway(peer) ? "not connected" : "")}`] : []),
    ...(inbound ? [`from it${how(inbound.paused ? "paused" : "")}`] : []),
  ];
}

/** The queue in words. */
export function queueText(now: PeerNow | null): string {
  if (!now) {
    return "Unknown: the queue cannot be read";
  }
  return `${plural(now.waiting, "article")} waiting${now.in_transfer > 0 ? `, ${numberText(now.in_transfer)} in transfer` : ""}`;
}

/** What `gonn peer purge` asks, before the name of the peer and after it. */
export function purgeWords({ waiting }: PeerNow): [string, string] {
  return [`Discard the ${plural(waiting, "article")} waiting for peer `, " (transfers in progress finish)"];
}

/** What `gonn peer remove` says of the queue. */
export function removalWords(now: PeerNow | null): string {
  return now ? `discard its ${plural(now.waiting, "waiting article")} and ${numberText(now.in_transfer)} in transfer` : "discard its waiting articles, which gonn cannot count now";
}

/** The names of the settings, for what somebody else has changed. */
export const settingNames: Readonly<Record<string, string>> = {
  legacy: "Legacy",
  "inbound.username": "Feed from it: login", "inbound.from": "Feed from it: comes from", "inbound.paused": "Feed from it: paused", "inbound.has_password": "Feed from it: password set",
  "outbound.address": "Feed to it: address", "outbound.username": "Feed to it: login", "outbound.paused": "Feed to it: paused", "outbound.connections": "Feed to it: connections at most",
  "outbound.has_password": "Feed to it: password set", "outbound.tls_mode": "Feed to it: TLS", "outbound.tls_name": "Feed to it: name in the certificate", "outbound.tls_ca": "Feed to it: CA file",
  "outbound.queue_window_seconds": "Feed to it: seconds in the queue", path_identities: "Names in Path", spam_report_only: "Spam filter only reports",
  "subscription.allowed": "Groups allowed", "subscription.requested": "Groups requested",
  "subscription.effective.allowed": "Groups allowed, in use", "subscription.effective.requested": "Groups requested, in use", management_users: "Logins of its staff",
};

// Setting up and changing

/** The path of the calls for a peer. */
export const pathOf = (name: string) => `/peers/${encodeURIComponent(name)}`;

/** What is wrong with the name of a new peer, by the rule of gonn, or "". internal/peers/testdata/names.json is for both. */
export function peerNameProblem(name: string): string {
  return name === "" ? "The peer needs a name."
    : /^[a-z0-9][a-z0-9._-]{0,127}$/.test(name) ? ""
    : "Up to 128 lowercase letters, digits, dots, dashes and underscores. The first is a letter or a digit.";
}

/** Names or addresses that were typed with spaces, commas or lines between them. */
export const namesIn = (text: string) => text.split(/[\s,]+/).filter(Boolean);

/** The feed to a peer as it was typed. */
export interface TypedFeed {
  readonly address: string;
  readonly username: string;
  readonly tls_mode: string;
  readonly tls_name: string;
}

export const typedFeed = (outbound: PeerState["outbound"]): TypedFeed => ({
  address: outbound?.address ?? "", username: outbound?.username ?? "", tls_mode: outbound?.tls_mode ?? "implicit", tls_name: outbound?.tls_name ?? "",
});

/** Whether the change needs the password. gonn decides that, and this only says it before. */
export function needsPassword(outbound: PeerState["outbound"], typed: TypedFeed): boolean {
  const present = typedFeed(outbound);
  return !outbound || (Object.keys(present) as (keyof TypedFeed)[]).some((field) => typed[field] !== present[field]);
}

export const addressProblem = (address: string) => (/^(\[[^\]\s]+\]|[^:\s]+):\d{1,5}$/.test(address) ? "" : "A host and a port, such as news.example.net:563.");
export const connectionsProblem = (text: string) => (/^([1-9]|1[0-6])$/.test(text.trim()) ? "" : "A number from 1 to 16.");

/** What a legacy peer costs, in the words of chapter 8 of the handbook. A test compares them. */
export const legacyCosts: readonly (readonly [string, string])[] = [
  ["Everybody on the way can read the articles, and change, drop or add some.", "gonn cannot notice."],
  ["Whoever has the address is the peer.", "That can be another user of the same host, any host behind the same router with NAT, or a later owner of the address. If you give a host name, it is also whoever controls that name in the DNS."],
  ["Groups that are not public must not go there.", "gonn cannot know which these are."],
];
