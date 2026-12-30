// The peers with their settings, which only accounts with full access get, and what the
// pages say about them. internal/adminapi/peers.go has the calls.

import type { Marked } from "./app";
import { isAway, numberText, type Peer } from "./overview";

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

const articles = (count: number, what: string) => `${numberText(count)} ${what}${count === 1 ? "" : "s"}`;

/** The queue in words. */
export function queueText(now: PeerNow | null): string {
  if (!now) {
    return "Unknown: the queue cannot be read";
  }
  return `${articles(now.waiting, "article")} waiting${now.in_transfer > 0 ? `, ${numberText(now.in_transfer)} in transfer` : ""}`;
}

/** What `gonn peer purge` asks, before the name of the peer and after it. */
export function purgeWords({ waiting }: PeerNow): [string, string] {
  return [`Discard the ${articles(waiting, "article")} waiting for peer `, " (transfers in progress finish)"];
}

/** What `gonn peer remove` says of the queue. */
export function removalWords(now: PeerNow | null): string {
  return now ? `discard its ${articles(now.waiting, "waiting article")} and ${numberText(now.in_transfer)} in transfer` : "discard its waiting articles, which gonn cannot count now";
}

/** The names of the settings, for what somebody else has changed. */
export const settingNames: Readonly<Record<string, string>> = {
  legacy: "Legacy",
  "inbound.username": "Feed from it: login", "inbound.from": "Feed from it: comes from", "inbound.paused": "Feed from it: paused", "inbound.has_password": "Feed from it: password set",
  "outbound.address": "Feed to it: address", "outbound.username": "Feed to it: login", "outbound.paused": "Feed to it: paused", "outbound.connections": "Feed to it: connections at most",
  "outbound.has_password": "Feed to it: password set", "outbound.tls_mode": "Feed to it: TLS", "outbound.tls_name": "Feed to it: name in the certificate", "outbound.tls_ca": "Feed to it: CA file",
  "outbound.queue_window_seconds": "Feed to it: seconds in the queue", path_identities: "Names in Path",
  "subscription.allowed": "Groups allowed", "subscription.requested": "Groups requested",
  "subscription.effective.allowed": "Groups allowed, in use", "subscription.effective.requested": "Groups requested, in use", management_users: "Logins of its staff",
};
