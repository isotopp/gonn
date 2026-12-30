// The hits of the spam filter, and the articles behind them. Strangers wrote these: gonn
// sends them decoded, as text in which nothing acts without being seen, and the pages show
// them as text. Nothing in them becomes a link, a picture or a file.

import type { Query } from "./api";
import { visible } from "./control";
import type { Params } from "./place";
import { addressOf } from "./place";
import { clock } from "./time";
import { numberText, plural } from "./words";

/** What a check or a rule said of an article. */
export interface Finding {
  readonly time: string;
  readonly message_id: string;
  readonly check: string;
  /** Empty unless `check` is "rule". */
  readonly rule: string;
  /** Both are 0 if there is nothing to count. */
  readonly count: number;
  readonly limit: number;
  /** `report` or `drop`. */
  readonly action: string;
  /** What became of the article. Another check or rule may have decided that. */
  readonly result: string;
  /** One of them is empty. */
  readonly peer: string;
  readonly account: string;
}

/** A hit in the list. Sender, subject and groups are null if the article is gone or cannot be read. */
export interface Hit extends Finding {
  readonly id: number;
  readonly sender: string | null;
  readonly subject: string | null;
  /** The first ones that the article names. */
  readonly groups: readonly string[] | null;
  readonly group_count: number;
  readonly unreadable: boolean;
}

/** A hit, or a flood: its latest hit, and numbers for all of them. */
export interface HitRow extends Hit {
  readonly hits: number;
  readonly first: string;
  /** Or refused. */
  readonly dropped: number;
  /** How many peers and readers sent them. */
  readonly sources: number;
  /** Those before the first one, which are no longer in the list. */
  readonly earlier: number;
  /** All of them, if this row was asked for. */
  readonly opened?: readonly Hit[];
}

/** The answer of GET /spam/hits. */
export interface HitPage {
  readonly rows: readonly HitRow[];
  readonly found: number;
  readonly total: number;
  readonly before: number;
  readonly until: number;
  /** Where the next page begins, or 0. */
  readonly next: number;
  readonly choices: Readonly<Record<"checks" | "rules" | "peers" | "accounts", readonly string[]>>;
}

/** Something by which a rule finds articles like this one. gonn has tried the pattern. */
export interface Trait {
  readonly kind: string;
  readonly text: string;
  readonly field: string;
  readonly pattern: string;
}

/** The answer of GET /spam/article. */
export interface SpamArticle {
  readonly message_id: string;
  readonly fate: string;
  readonly hits: readonly Finding[];
  readonly article: {
    readonly headers: readonly { readonly name: string; readonly value: string }[];
    readonly headers_cut: boolean;
    readonly text: string;
    readonly text_cut: boolean;
    readonly attachments: readonly { readonly name: string; readonly type: string; readonly size: number }[];
  } | null;
  readonly unreadable: boolean;
  readonly traits: readonly Trait[];
  readonly rule_groups: string;
}

/** The filters, as the address has them. */
export const hitFilters = ["check", "rule", "peer", "account", "action"] as const;
/** The place in the list, which another filter ends. */
export const fromTheStart: Params = { until: "", next: "", open: "" };

/** What to ask gonn for. */
export function hitQuery(query: Params): Query {
  return Object.fromEntries([...hitFilters, "until", "next", "open"].map((name) => [name, query[name]]));
}

export const isFiltered = (query: Params): boolean => hitFilters.some((name) => query[name]);

export const articleAddress = (message: string): string => addressOf("/spam/hits/:message", { message });

/** A Message-ID as people have it: with or without its brackets, or as a line of a header or a link. */
export function messageIdOf(typed: string): string {
  const text = typed.trim().replace(/^(message-id|references|in-reply-to):\s*/i, "").replace(/^<?news:\/*/i, "").trim();
  return text === "" ? "" : `${text.startsWith("<") ? "" : "<"}${text}${text.endsWith(">") ? "" : ">"}`;
}

export const foundByText = ({ check, rule }: Finding): string => (rule ? `rule ${rule}` : check);
export const countText = ({ count, limit }: Finding): string => (limit > 0 ? `${numberText(count)}, limit ${numberText(limit)}` : "");

const results: Readonly<Record<string, string>> = {
  accepted: "let in",
  forwarded: "sent to the moderator",
  junk: "in the group junk",
  dropped: "dropped",
  refused: "refused",
  rejected: "rejected for another reason",
};
export const resultText = ({ result }: Finding): string => (Object.hasOwn(results, result) ? results[result]! : result);

/** What became of the articles of a flood. */
export function rowResultText(row: HitRow): string {
  return row.hits === 1 ? resultText(row) : row.dropped === 0 ? "none dropped" : row.dropped === row.hits ? "all dropped" : `${numberText(row.dropped)} of ${numberText(row.hits)} dropped`;
}

/** What stands for the subject, which is also the link to the article. */
export function subjectText({ subject, unreadable }: Hit): string {
  return subject !== null ? visible(subject) || "(no subject)" : unreadable ? "The article cannot be read" : "The article is not here any more";
}

export function groupsText({ groups, group_count }: Hit): string {
  if (!groups || groups.length === 0) {
    return "";
  }
  const more = group_count - groups.length;
  return visible(groups.join(", ")) + (more > 0 ? ` and ${numberText(more)} more` : "");
}

/** What the button of a flood says. */
export function floodText({ hits, first, sources }: HitRow, now: number): string {
  return `${plural(hits, "hit")} since ${clock(Date.parse(first), now)}${sources > 1 ? `, from ${numberText(sources)} senders` : ""}`;
}

/** What the list no longer has of a flood. gonn counts them without their senders and actions, so with such a filter they are more than the filter lets through. */
export function earlierText({ hits, earlier }: HitRow, { peer, account, action }: Params): string {
  return `${numberText(earlier)} earlier like ${hits > 1 ? "these" : "this"} are no longer in the list${peer || account || action ? ". Those can be from other senders and with other actions" : ""}`;
}

export function rangeText({ rows, before, total, found }: HitPage, filtered: boolean): string {
  if (total === 0) {
    return filtered ? "No hit fits the filters." : "The filter has no hits in its list.";
  }
  const all = `${plural(total, "row")} with ${plural(found, "hit")}`;
  return rows.length === total ? all : rows.length === 0 ? `There are no more. The list has ${all}.` : `${numberText(before + 1)} to ${numberText(before + rows.length)} of ${all}`;
}

const kinds: Readonly<Record<string, string>> = {
  address: "The sender’s address",
  sender: "The whole sender",
  subject: "The whole subject",
  link: "An address in the text",
  account: "The account at the posting site",
  host: "The posting host",
};
export const traitText = ({ kind }: Trait): string => kinds[kind] ?? kind;

/**
 * The form for a new rule, filled in. A rule that lets something through is for the groups
 * of the article only, since anybody can write any sender.
 */
export function newRuleAddress({ message_id, rule_groups }: SpamArticle, { field, pattern }: Trait, action: "drop" | "accept"): string {
  return addressOf("/spam/new-rule", {}, { field, pattern, groups: action === "accept" ? rule_groups : "", action, comment: `like ${message_id}` });
}

/** The fields that somebody wants to see before all others, in this order. */
const first = ["from", "subject", "newsgroups", "date", "path"];

export function firstHeaders({ headers }: NonNullable<SpamArticle["article"]>) {
  return first.flatMap((name) => headers.filter((header) => header.name.toLowerCase() === name).slice(0, 1));
}

export function sizeText(bytes: number): string {
  return bytes < 1024 ? plural(bytes, "byte") : bytes < 1024 * 1024 ? `${numberText(Math.round(bytes / 1024))} KiB` : `${(bytes / 1024 / 1024).toLocaleString("en", { maximumFractionDigits: 1 })} MiB`;
}
