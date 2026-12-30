// The settings of site.yaml: how a value reads, which field fits, and what a change costs
// those who use gonn. The names, defaults and marks come from gonn.

import type { Marked } from "./app";
import { duration as span } from "./time";

/** site.State in gonn. */
export interface Setting {
  readonly key: string;
  readonly kind: string;
  readonly default: string;
  readonly description: string;
  /** The one in use. */
  readonly value: string;
  readonly source: string;
  /** The flag or variable that gives the value. */
  readonly set_by?: string;
  /** Whether a change takes effect at once, with a reload after an edit of the file, or at a restart. */
  readonly change: string;
  /** The value in site.yaml, if that is not in use. */
  readonly waiting?: string;
  /** The value is only "set" or empty. */
  readonly secret: boolean;
  /** Whether the web may change it. */
  readonly web: boolean;
  readonly web_refusal?: string;
}

/** The answer of GET /settings. */
export interface Settings {
  readonly settings: readonly Marked<Setting>[];
  /** The keys below paths, which nothing but the file changes. */
  readonly paths: readonly Setting[];
  /** Why gonn cannot read site.yaml as it is now. */
  readonly site_yaml_error?: string;
}

export const allOf = ({ settings, paths }: Settings): readonly Setting[] => [...settings.flatMap(({ state }) => state ?? []), ...paths];

/** The answer of GET /connected. */
export interface Connected {
  readonly inbound_peers: number;
  readonly outbound_peers: number;
  readonly readers: number;
  readonly web_readers: number;
  readonly admins: number;
}

// Sections

export interface Section {
  readonly title: string;
  /** The heading in the reference, as the end of its address. */
  readonly reference: string;
  /** What the keys begin with. */
  readonly prefixes: readonly string[];
}

/** The order of the reference. A key without a point is of the first one. */
export const sections: readonly Section[] = [
  { title: "Site", reference: "site", prefixes: [""] },
  { title: "NNTP listeners", reference: "nntp-listeners", prefixes: ["nntp"] },
  { title: "Reader mode", reference: "reader-mode", prefixes: ["reader"] },
  { title: "Web service", reference: "web-service", prefixes: ["web"] },
  { title: "Search", reference: "search", prefixes: ["search"] },
  { title: "Metrics", reference: "metrics", prefixes: ["metrics"] },
  { title: "Articles", reference: "articles", prefixes: ["articles"] },
  { title: "Spam filter", reference: "spam", prefixes: ["spam"] },
  { title: "TLS", reference: "tls", prefixes: ["tls"] },
  { title: "Login", reference: "login-deadline", prefixes: ["login"] },
  { title: "Mail", reference: "mail", prefixes: ["mail"] },
  { title: "Control messages", reference: "runtime-settings", prefixes: ["controls"] },
  { title: "Resources", reference: "runtime-settings", prefixes: ["concurrency", "transit", "sync", "disk", "metadata"] },
  { title: "Paths", reference: "paths", prefixes: ["paths"] },
];
/** For keys that a newer gonn has and this list does not. */
const others: Section = { title: "Others", reference: "keys", prefixes: [] };

export function sectionOf(key: string): Section {
  const prefix = key.includes(".") ? key.split(".")[0]! : "";
  return sections.find(({ prefixes }) => prefixes.includes(prefix)) ?? others;
}

/** The sections that have any of the settings, with theirs. */
export function bySection(settings: readonly Setting[]): { readonly section: Section; readonly settings: readonly Setting[] }[] {
  return [...sections, others]
    .map((section) => ({ section, settings: settings.filter(({ key }) => sectionOf(key) === section) }))
    .filter(({ settings }) => settings.length > 0);
}

export const referenceOf = ({ reference }: Section) => `/handbooks/operator/reference/site-yaml#${reference}`;

// Values

const goUnits: Readonly<Record<string, number>> = { ns: 1e-9, "us": 1e-6, "µs": 1e-6, ms: 1e-3, s: 1, m: 60, h: 3600 };

/** The seconds of a duration as gonn writes it, such as 1m30s, or undefined if it is none. */
export function secondsOf(text: string): number | undefined {
  if (!/^(\d+(\.\d+)?(ns|us|µs|ms|s|m|h))+$/.test(text)) {
    return undefined;
  }
  let sum = 0;
  for (const [, number, unit] of text.matchAll(/([\d.]+)(ns|us|µs|ms|s|m|h)/g)) {
    sum += Number(number) * goUnits[unit!]!;
  }
  return Number(sum.toFixed(9));
}

const sizes = [["TiB", 2 ** 40], ["GiB", 2 ** 30], ["MiB", 2 ** 20], ["KiB", 2 ** 10]] as const;

/** Bytes in the largest unit that leaves at most two places after the point, since a setting has to be shown as it is. */
export function exactSizeText(bytes: number): string {
  for (const [unit, size] of sizes) {
    const count = bytes / size;
    if (count >= 1 && Number(count.toFixed(2)) === count) {
      return `${count} ${unit}`;
    }
  }
  return `${bytes} bytes`;
}

/** The default has units, and the value in use is in bytes. */
export function bytesOf(text: string): number | undefined {
  const [, number, unit = ""] = /^(\d+)([KMGT]iB)?$/.exec(text) ?? [];
  return number === undefined ? undefined : Number(number) * (sizes.find(([name]) => name === unit)?.[1] ?? 1);
}

/** Whether a number is of bytes, although it is written without a unit. */
const inBytes = (key: string) => key.endsWith("-bytes");

/** A value as somebody reads it, such as "90 days" for 2160h0m0s. */
export function textOf({ key, kind, secret }: Setting, value: string): string {
  if (secret) {
    return value === "" ? "not set" : "set, not shown";
  }
  if (value === "") {
    return kind === "address" ? "none" : "not set";
  }
  if (kind === "boolean") {
    return value === "true" ? "on" : "off";
  }
  if (kind === "duration") {
    const seconds = secondsOf(value);
    return seconds === undefined || seconds < 1 || !Number.isInteger(seconds) || span(seconds).split(" ").length > 4 ? value : whole(seconds) ?? value;
  }
  const bytes = kind.startsWith("size") || inBytes(key) ? bytesOf(value) : undefined;
  if (bytes !== undefined && bytes > 0) {
    return exactSizeText(bytes);
  }
  return value;
}

/** The words for a time span, if its two largest units say all of it. */
function whole(seconds: number): string | undefined {
  const text = span(seconds);
  const parts = [...text.matchAll(/(\d+) (day|hour|minute|second)/g)];
  const sum = parts.reduce((sum, [, count, unit]) => sum + Number(count) * { day: 86_400, hour: 3_600, minute: 60, second: 1 }[unit as "day"], 0);
  return sum === seconds ? text : undefined;
}

// Fields

export interface Unit {
  readonly name: string;
  /** How many seconds or bytes it has. */
  readonly size: number;
}

const durationUnits: readonly Unit[] = [
  { name: "days", size: 86_400 }, { name: "hours", size: 3_600 }, { name: "minutes", size: 60 }, { name: "seconds", size: 1 }, { name: "milliseconds", size: 0.001 },
];
const sizeUnits: readonly Unit[] = [...sizes.map(([name, size]) => ({ name, size })), { name: "bytes", size: 1 }];

export function unitsOf(kind: string): readonly Unit[] {
  return kind === "duration" ? durationUnits : kind.startsWith("size") ? sizeUnits : [];
}

/** A value as the parts of its field. The unit is the largest that gives a whole number. */
export function partsOf(kind: string, value: string): { readonly number: string; readonly unit: string } {
  const units = unitsOf(kind);
  const amount = kind === "duration" ? secondsOf(value) : bytesOf(value);
  if (units.length === 0 || amount === undefined) {
    return { number: value, unit: units.at(-2)?.name ?? "" };
  }
  if (amount === 0) {
    return { number: "0", unit: units.at(-2)!.name };
  }
  const unit = units.find(({ size }) => amount >= size && Number.isInteger(Number((amount / size).toFixed(6)))) ?? units.at(-1)!;
  return { number: String(Number((amount / unit.size).toFixed(6))), unit: unit.name };
}

/** What gonn gets for a number and its unit. What is no number goes as it was typed, so that gonn says what is wrong with it. */
export function valueOf(kind: string, number: string, unit: string): string {
  const text = number.trim();
  const size = unitsOf(kind).find(({ name }) => name === unit)?.size;
  if (size === undefined || !/^\d+([.,]\d+)?$/.test(text)) {
    return text;
  }
  const amount = Number(text.replace(",", ".")) * size;
  if (kind !== "duration") {
    return String(Math.round(amount));
  }
  // Go writes no exponent, and takes none.
  return amount % 3_600 === 0 && amount > 0 ? `${amount / 3_600}h` : amount % 60 === 0 && amount > 0 ? `${amount / 60}m` : amount % 1 === 0 ? `${amount}s` : `${Number((amount * 1_000).toFixed(3))}ms`;
}

// What a change costs

export interface Costs {
  /** What to say before the change, by paragraphs. It is empty if nobody has to be asked. */
  readonly warnings: readonly string[];
  /** Whoever changes it loses this page. */
  readonly cut: Cut | undefined;
}

export interface Cut {
  /** The command that brings the page back. */
  readonly undo: string;
  /** Where the page is then, if the browser can know, and why not if it cannot. */
  readonly address?: string;
  readonly unknown?: string;
}

/** What is so before a change. */
export interface Present {
  /** The value in use of a setting. */
  value(key: string): string;
  /** It is undefined if gonn did not say. */
  readonly connected: Connected | undefined;
  /** The address of the page: https: and the host with its port. */
  readonly protocol: string;
  readonly host: string;
}

const count = (number: number, one: string, many = `${one}s`) => `${number} ${number === 1 ? one : many}`;
const are = (number: number) => (number === 1 ? "is" : "are");

/** The values that settings get together, by key. */
export type Changes = Readonly<Record<string, string>>;

/**
 * What is lost if the settings get these values. They are judged together, as they will be
 * afterwards: who opens the metrics and moves them has to know the new address.
 */
export function costsOf(changes: Changes, present: Present): Costs {
  const before = (key: string) => present.value(key);
  const after = (key: string) => changes[key] ?? before(key);
  const changed = Object.keys(changes).filter((key) => after(key) !== before(key));
  const undo = (...keys: string[]) => keys.filter((key) => changed.includes(key)).map((key) => `gonn config set ${key} ${quoted(before(key))}`).join(" && ");
  /** Whether a service is there before and afterwards. If not, its other settings cost nothing more. */
  const stays = (service: string) => before(`${service}.enabled`) !== "false" && after(`${service}.enabled`) !== "false";
  const moves = changed.includes("web.address") && stays("web");
  const closes = ["web.enabled", "web.admin"].some((key) => changed.includes(key) && after(key) === "false") && before("web.enabled") !== "false";
  return {
    warnings: changed.flatMap((key) => warningsOf(key, { before, after, changed, stays, undo, connected: present.connected })),
    cut: closes ? { undo: undo("web.address", "web.admin", "web.enabled"), unknown: "Only a command brings it back." }
      : moves ? { undo: undo("web.address"), ...movedTo(before("web.address"), after("web.address"), present) }
      : undefined,
  };
}

interface Change {
  before(key: string): string;
  after(key: string): string;
  readonly changed: readonly string[];
  stays(service: string): boolean;
  undo(...keys: string[]): string;
  readonly connected: Connected | undefined;
}

/** What to say about one of the settings that change. */
function warningsOf(key: string, { before, after, changed, stays, undo, connected }: Change): readonly string[] {
  const [old, value] = [before(key), after(key)];
  const off = value === "false";
  const nntp = !connected ? "gonn did not say who is connected now."
    : `Connected now: ${count(connected.inbound_peers, "peer")} that ${connected.inbound_peers === 1 ? "feeds" : "feed"} gonn, and ${count(connected.readers, "reader")} over NNTP.`;
  const web = !connected ? "gonn did not say who uses the web service now."
    : `In use now: ${count(connected.web_readers, "session")} of readers in the last ten minutes, and ${count(connected.admins, "session")} of admins, with yours.`;
  // Another of the changes may well cut them off.
  const unaffected = changed.some((key) => /^(nntp|reader)\./.test(key)) ? [] : [`Peers and readers are not affected. ${nntp}`];
  switch (key) {
    case "nntp.enabled":
      return !off ? [] : [
        `Peers and readers cannot connect any more. ${nntp}`,
        `Readers are cut off at once. Peers can finish what they have open. gonn also stops feeding other sites${connected ? `: ${connected.outbound_peers} ${are(connected.outbound_peers)} connected now` : ""}.`];
    case "nntp.implicit-tls":
    case "nntp.starttls": {
      if (old === "" || !stays("nntp")) {
        return [];
      }
      const [other, kind] = key === "nntp.starttls" ? ["nntp.implicit-tls", "implicit TLS"] : ["nntp.starttls", "STARTTLS"];
      return after(other) === old ? [`${old} is for ${kind} then. Those connected stay, but all who use it need that in their settings before they connect again. ${nntp}`] : [
        `Nobody can connect to ${old} any more. ${nntp}`,
        "Readers who came over this port are cut off at once, and peers can finish what they have open. All who use it need the new address in their settings."];
    }
    case "reader.enabled":
      return !off || !stays("nntp") ? [] : [`Newsreaders cannot connect any more, and those connected are cut off at once. ${nntp}`, "Peers stay connected."];
    case "web.enabled":
      return !off ? [] : [`This closes the web service with all its pages, for readers, peers and admins. ${web}`];
    case "web.address":
      return !stays("web") ? [] : [`The web service moves from ${old} to ${value || "nowhere"}, for readers, peers and admins. ${web}`];
    case "web.admin":
      return !off || !stays("web") ? [] : [`This switches off the admin interface, this page too, and ends the sessions of all admins. ${web}`];
    case "web.readers":
      return !off || !stays("web") ? [] : [`Readers cannot use the newsreader in the browser any more. ${web}`];
    case "web.peers":
      return !off || !stays("web") ? [] : ["Peers cannot change their subscriptions over the web any more. Their feeds go on."];
    case "metrics.enabled":
      return [off ? "Whatever collects the metrics over HTTP gets none any more."
        : `Whoever reaches ${after("metrics.address")} can read the metrics without a login, and they name every peer.`, ...unaffected];
    case "metrics.address":
      return !stays("metrics") ? [] : [
        `Whatever collects the metrics at ${old} has to be told the new address. Whoever reaches ${value} can read them without a login, and they name every peer.`, ...unaffected];
    case "search.enabled":
      return !off ? [] : ["This switches search off and deletes the header file, which has the subjects and authors of all articles. The articles stay, and gonn makes the file again when search is switched on. Until then, readers in the browser can search only one group at a time, and more slowly."];
    case "controls.check-signatures":
      return !off ? [] : ["gonn then checks no control message, so none takes effect by itself. Those that could change your groups wait for you, forged ones too, and gonn cannot tell you which are genuine."];
    case "articles.history-window":
      return !shorter(old, value) ? [] : ["gonn forgets the Message-IDs of older articles, and refuses articles that are older than this. Forgotten ones do not come back if the time is made longer again."];
    case "login.deadline":
    case "web.login-wait":
      return !tiny(value) ? [] : [
        `${key === "login.deadline" ? "Peers and readers" : "Readers, peers and admins, you too,"} may not be able to log in any more if that is shorter than gonn needs to check a password on a busy machine.`,
        `To undo it: ${undo(key)}`];
    case "path-identity":
      return ["Peers know this site by its name in Path. Those that check it, or that use it not to send articles back, have to change it at their side too."];
  }
  return [];
}

/** For a shell. */
function quoted(value: string): string {
  return /^[\w.,:/@%+-]+$/.test(value) ? value : `'${value.replaceAll("'", `'\\''`)}'`;
}

const shorter = (before: string, now: string) => (secondsOf(now) ?? Infinity) < (secondsOf(before) ?? 0);
const tiny = (value: string) => (secondsOf(value) ?? Infinity) < 5;

/** Host and port of an address such as [::]:8443. */
function split(address: string): readonly [string, string] {
  const at = address.lastIndexOf(":");
  return at < 0 ? [address, "443"] : [address.slice(0, at).replace(/^\[(.*)\]$/, "$1"), address.slice(at + 1)];
}

const isLoopback = (host: string) => host === "localhost" || host === "::1" || host.startsWith("127.");

/** Where the page is after the web service has moved. */
function movedTo(before: string, now: string, here: Present): Pick<Cut, "address" | "unknown"> {
  const [[, oldPort], [host, port], [ownHost, ownPort]] = [split(before), split(now), split(here.host)];
  if (port === "0") {
    return { unknown: "The system chooses the port, and gonn stats shows it." };
  }
  if (now === "" || !/^\d+$/.test(port)) {
    return { unknown: "gonn stats shows where it is." };
  }
  if (ownPort !== oldPort) {
    return { unknown: "You did not come here by the address that gonn listens on, so something such as a proxy stands between. That has to be told the new address." };
  }
  if (isLoopback(host) && !isLoopback(ownHost)) {
    return { unknown: "It can then only be reached from the computer that gonn runs on." };
  }
  // Every address of the computer, or a name for the one that gonn listens on.
  const name = ["", "0.0.0.0", "::"].includes(host) || isLoopback(host) ? ownHost : host;
  return { address: `${here.protocol}//${name.includes(":") ? `[${name}]` : name}${port === "443" ? "" : `:${port}`}/admin/` };
}

/** What a reload brings, as far as the settings say: the values that wait for it. */
export function waitingForReload(settings: readonly Setting[]): Setting[] {
  return settings.filter(({ waiting, change, set_by }) => waiting !== undefined && change !== "restart" && !set_by);
}

/** The paths that make a reload fail, since site.yaml has others than gonn uses. */
export const movedPaths = (settings: readonly Setting[]) => settings.filter(({ kind, waiting }) => kind === "path" && waiting !== undefined);
