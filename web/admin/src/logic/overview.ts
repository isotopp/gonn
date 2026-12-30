// What the first page says, apart from the page: how bad things are, what is new, and
// the state of a peer in words.

import type { Access } from "./api";
import { findPage, mayOpen, type Page } from "./pages";
import { addressOf, placeOf } from "./place";

export type Severity = "urgent" | "warning" | "notice";

export interface Item {
  readonly name: string;
  readonly severity: Severity;
  /** Missing for an item about the whole site. */
  readonly about?: { readonly kind: string; readonly name: string };
  readonly text: string;
  /** The name of a page: feed, peers, storage, readers, searches or unknown. */
  readonly page?: string;
  /** The address of the part of the handbook that helps. */
  readonly chapter: string;
}

/** The answer of GET /attention: the worst first. */
export interface Attention {
  readonly items: readonly Item[];
}

/** The answer of GET /overview. */
export interface Numbers {
  /** Null if they cannot be read. */
  readonly articles: Articles | null;
  readonly peers: readonly Peer[];
}

export interface Articles {
  /** How many minutes of the last 24 hours gonn knows. The numbers are those of these. */
  readonly minutes: number;
  readonly accepted: number;
  readonly accepted_bytes: number;
  readonly refused: number;
  readonly rejected: number;
  readonly deferred: number;
}

export interface Peer {
  readonly name: string;
  readonly inbound: { readonly paused: boolean } | null;
  /** `waiting` is null if the queue cannot be read. */
  readonly outbound: { readonly paused: boolean; readonly waiting: number | null; readonly connections: number } | null;
}

/**
 * How often the page asks. gonn's list can be 5 seconds old, and US-04 wants news within
 * 10: so this leaves a second for the way.
 */
export const attentionEvery = 4_000;
/** The rest is as it is when gonn is asked. */
export const numbersEvery = 8_000;
/** gonn gives up on a source that hangs after 4 seconds at most. If nothing comes after this time, it does not answer. */
export const patience = 5_000;

export const severityNames: Readonly<Record<Severity, string>> = { urgent: "Urgent", warning: "Warning", notice: "To decide" };

/** Tells one item from another, whatever numbers are in its text. */
export function keyOf({ name, about }: Item): string {
  return JSON.stringify([name, about?.kind, about?.name]);
}

/** What a screen reader hears of the items that were not in the list before. */
export function newsOf(before: readonly Item[], now: readonly Item[]): string {
  const known = new Set(before.map(keyOf));
  return now.filter((item) => !known.has(keyOf(item))).map(({ severity, text }) => `${severityNames[severity]}: ${text}`).join(" ");
}

export interface Verdict {
  readonly mood: "well" | Severity;
  readonly title: string;
  readonly text: string;
}

const count = (n: number, one: string, many: string) => (n === 0 ? [] : [`${n} ${n === 1 ? one : many}`]);

/**
 * The whole list in a few words. gonn warns of a peer that takes nothing only after an
 * hour. Until then, the page does not say that all is well.
 */
export function verdictOf(items: readonly Item[], peers: readonly Peer[] = []): Verdict {
  const [urgent, warnings, notices] = (["urgent", "warning", "notice"] as const).map((severity) => items.filter((item) => item.severity === severity).length) as [number, number, number];
  const away = peers.filter(isAway).length;
  if (items.length === 0 && away > 0) {
    const who = away === 1 ? "a peer that is" : `${away} peers that are`;
    return { mood: "notice", title: "No warnings", text: `But articles wait for ${who} not connected. After an hour, that is a warning.` };
  }
  if (items.length === 0) {
    return { mood: "well", title: "All is well", text: "Nothing needs your attention." };
  }
  const waiting = count(notices, "thing waits for your decision.", "things wait for your decision.").join("");
  if (urgent + warnings === 0) {
    return { mood: "notice", title: "Nothing is wrong", text: waiting };
  }
  const title = [...count(urgent, "urgent problem", "urgent problems"), ...count(warnings, "warning", "warnings")].join(", ");
  return { mood: urgent > 0 ? "urgent" : "warning", title, text: waiting };
}

export interface PageLink {
  readonly address: string;
  readonly title: string;
}

/** A link to the page at a path, if there is one in the app and the account may open it. */
export function linkTo(pages: readonly Page[], access: Access, address: string): PageLink | undefined {
  const found = findPage(pages, placeOf(address).path);
  return found && mayOpen(found.page, access) ? { address, title: found.title } : undefined;
}

export function linkToPeer(pages: readonly Page[], access: Access, peer: string): PageLink | undefined {
  return linkTo(pages, access, addressOf("/peers/:peer", { peer }));
}

/** The page that shows more about an item: that of its peer, or else the one that it names. */
export function linkOf(pages: readonly Page[], access: Access, { page, about }: Item): PageLink | undefined {
  if (page === undefined) {
    return undefined;
  }
  return (page === "peers" && about?.kind === "peer" ? linkToPeer(pages, access, about.name) : undefined) ?? linkTo(pages, access, addressOf(`/${page}`));
}

/** The feed from a peer, in words. */
export function inboundText({ inbound }: Peer): string {
  return inbound === null ? "–" : inbound.paused ? "paused" : "active";
}

/** Whether articles wait for a peer and nothing is there to take them. Between two attempts to connect, that is so for a moment. */
export function isAway({ outbound }: Peer): boolean {
  return outbound !== null && !outbound.paused && outbound.connections === 0 && outbound.waiting !== 0;
}

/** The feed to a peer. One without a connection has nothing to send, or cannot send it. */
export function outboundText(peer: Peer): string {
  const { outbound } = peer;
  if (outbound === null) {
    return "–";
  }
  const { paused, connections } = outbound;
  if (paused) {
    return "paused";
  }
  if (connections > 0) {
    return `${connections} connection${connections === 1 ? "" : "s"}`;
  }
  return isAway(peer) ? "not connected" : "nothing to send";
}

export function waitingText({ outbound }: Peer): string {
  return outbound === null ? "–" : outbound.waiting === null ? "not known" : numberText(outbound.waiting);
}

/** 1,204,332: as in the rest of the page, whatever the language of the browser is. */
export function numberText(value: number): string {
  return value.toLocaleString("en");
}

const units = ["bytes", "KiB", "MiB", "GiB", "TiB", "PiB"];

export function sizeText(bytes: number): string {
  let [value, unit] = [bytes, 0];
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit++;
  }
  return `${unit === 0 ? value : value.toFixed(1)} ${units[unit]}`;
}

/** What part of the day the numbers are for, or "" if it is nearly all. A restart costs a minute or two. */
export function coverageText({ minutes }: Articles, duration: (seconds: number) => string): string {
  if (minutes === 0) {
    return "There are no numbers yet. gonn counts once a minute, and began a moment ago.";
  }
  return minutes >= 23 * 60 ? "" : `gonn has numbers for ${duration(minutes * 60)} of this time.`;
}
