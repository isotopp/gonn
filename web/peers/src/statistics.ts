// The statistics of a peer: the call, and the charts that are made of its answer.

import type { ChartData, ChartOptions, Values } from "../../shared/charts/chart";
import { RequestError, responseError, type Send } from "./connection";

export interface Series {
  /** Null if it is not known, or if there was nothing to measure lately. */
  readonly now: number | null;
  /** Empty if there is none at all. */
  readonly values: Values;
}

interface Times {
  readonly check: Series;
  readonly takethis: Series;
  readonly ihave: Series;
}

export interface Outbound {
  readonly paused: boolean;
  readonly accepted: Series;
  readonly refused: Series;
  readonly deferred: Series;
  readonly waiting: Series;
  readonly connections: Series;
  readonly roundTrip: Times;
}

export interface Site {
  readonly accepted: Series;
  readonly acceptedBytes: Series;
  readonly refused: Series;
  readonly rejected: Series;
  readonly deferred: Series;
  readonly replyTime: Times;
}

export interface Statistics {
  readonly period: string;
  /** The beginning of the first value, the present, and how long a value stands for, in seconds. */
  readonly from: number;
  readonly to: number;
  readonly step: number;
  /** What is about this peer. A direction without an agreement is null. */
  readonly peer: { readonly inbound: { readonly paused: boolean } | null; readonly outbound: Outbound | null };
  /** What is about all that peers send to the site. */
  readonly site: Site;
}

/** Asks for all of the page at once, since each request costs the server a password check. */
export async function readStatistics(send: Send, period: string, signal: AbortSignal): Promise<Statistics> {
  const response = await send(`statistics?period=${encodeURIComponent(period)}`, { signal });
  if (response.status !== 200) {
    throw await responseError(response, "The server could not read the statistics.");
  }
  const answer: unknown = await response.json().catch(() => undefined);
  if (!isStatistics(answer)) {
    throw new RequestError(0, "The server returned invalid statistics.");
  }
  return answer;
}

type Fields = Record<string, unknown>;
const isObject = (value: unknown): value is Fields => typeof value === "object" && value !== null;
const isNumber = (value: unknown) => value === null || typeof value === "number";
const isSeries = (value: unknown) => isObject(value) && isNumber(value.now) && Array.isArray(value.values) && value.values.every(isNumber);
const areSeries = (value: unknown, ...names: string[]) => isObject(value) && names.every((name) => isSeries(value[name]));
const areTimes = (value: unknown) => areSeries(value, "check", "takethis", "ihave");
const isFeed = (value: unknown): value is Fields => isObject(value) && typeof value.paused === "boolean";

function isStatistics(value: unknown): value is Statistics {
  if (!isObject(value) || ![value.from, value.to, value.step].every(Number.isFinite) || !isObject(value.peer) || !isObject(value.site)) {
    return false;
  }
  const { peer: { inbound, outbound }, site } = value;
  return typeof value.period === "string" && (inbound === null || isFeed(inbound))
    && (outbound === null || isFeed(outbound) && areSeries(outbound, "accepted", "refused", "deferred", "waiting", "connections") && areTimes(outbound.roundTrip))
    && areSeries(site, "accepted", "acceptedBytes", "refused", "rejected", "deferred") && areTimes(site.replyTime);
}

// The charts

interface Line {
  readonly label: string;
  readonly look?: number;
  readonly of: Series;
}

export interface Plan extends Omit<ChartOptions, "series"> {
  readonly lines: readonly Line[];
}

const fast = "99 of 100 took less time than this.";
const timesOf = ({ check, takethis, ihave }: Times): Line[] => [{ label: "CHECK", of: check }, { label: "TAKETHIS", of: takethis }, { label: "IHAVE", of: ihave }];

export function ownPlans({ accepted, refused, deferred, waiting, connections, roundTrip }: Outbound): Plan[] {
  return [
    { title: "Articles that wait for you", unit: "count", form: "areas", beside: "highest", lines: [{ label: "Waiting", of: waiting }] },
    {
      title: "Answers of your server", unit: "per-second", form: "areas", note: "Refused are mostly articles that it had already.",
      lines: [{ label: "accepted", of: accepted }, { label: "refused", of: refused }, { label: "deferred", look: 4, of: deferred }],
    },
    {
      title: "Time until your server answers", unit: "seconds", beside: "highest", sparse: true, note: fast,
      empty: "Your server answered nothing in this time.", lines: timesOf(roundTrip),
    },
    { title: "Connections to your server", unit: "count", beside: "lowest", note: "Open and logged in.", lines: [{ label: "Open", of: connections }] },
  ];
}

export function sitePlans({ accepted, acceptedBytes, refused, rejected, deferred, replyTime }: Site): Plan[] {
  return [
    {
      title: "Articles from all peers", unit: "per-second", form: "areas", note: "Refused are mostly articles that the site had already.",
      lines: [{ label: "accepted", of: accepted }, { label: "refused", of: refused }, { label: "rejected", of: rejected }, { label: "deferred", of: deferred }],
    },
    { title: "Size of accepted articles", unit: "bytes-per-second", form: "areas", lines: [{ label: "All peers", of: acceptedBytes }] },
    {
      title: "Time until the site answers", unit: "seconds", beside: "highest", sparse: true, note: fast,
      empty: "No peer sent anything in this time.", lines: timesOf(replyTime),
    },
  ];
}

/** What a chart shows of a plan. */
export function chartOf({ lines, ...options }: Plan, { from, step }: Statistics): [ChartOptions, ChartData] {
  return [
    { ...options, series: lines.map(({ of: _, ...line }) => line) },
    { from, step, values: lines.map(({ of }) => of.values), now: lines.map(({ of }) => of.now) },
  ];
}
