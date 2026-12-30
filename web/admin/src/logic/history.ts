// The history of metrics: GET /metrics/history, its periods, and the charts that are made
// of its series.

import type { ChartData, ChartOptions, Values } from "../../../shared/charts/chart";
import type { Source } from "./loader";
import type { Params } from "./place";

/** The answer of GET /metrics/history. Value i stands for a time from `from + i * step` on. */
export interface History {
  readonly from: number;
  readonly to: number;
  readonly step: number;
  /** In the order that was asked for. `values` is empty for a series that gonn does not have. */
  readonly series: readonly { readonly name: string; readonly kind: string; readonly values: Values }[];
}

export interface Period {
  readonly name: string;
  readonly title: string;
  /** How long it is and what a value stands for, in seconds. A chart as wide as a page has room for about 300 values.
   *  In 90 days, more than one a day would only show day and night. */
  readonly length: number;
  readonly step: number;
}

export const periods: readonly Period[] = [
  { name: "hour", title: "Hour", length: 3600, step: 60 },
  { name: "day", title: "Day", length: 86_400, step: 300 },
  { name: "week", title: "Week", length: 7 * 86_400, step: 3600 },
  { name: "quarter", title: "90 days", length: 90 * 86_400, step: 86_400 },
];

/** The period in the address, or a day. */
export function periodOf(query: Params): Period {
  return periods.find(({ name }) => name === query.period) ?? periods[1]!;
}

/** What gonn takes in one request, and how long an address may be: Apache as a proxy takes 8190 bytes. */
const [most, longest] = [50, 6000];

/** Divides names into parts that gonn and a proxy take in one request each. */
export function partsOf(names: readonly string[]): string[][] {
  const parts: string[][] = [[]];
  let length = 0;
  for (const name of names) {
    const own = new URLSearchParams({ series: name }).toString().length + 1;
    if (parts.at(-1)!.length === most || length + own > longest) {
      parts.push([]);
      length = 0;
    }
    parts.at(-1)!.push(name);
    length += own;
  }
  return parts;
}

/** Puts the answers for the parts together. The minute may have changed between two of them. */
export function joined([first, ...others]: readonly History[]): History {
  const moved = (values: Values, by: number): Values => (by > 0 && values.length > 0 ? [...Array<null>(by).fill(null), ...values] : values.slice(-by));
  return {
    ...first!,
    series: [first!, ...others].flatMap(({ from, series }) => series.map((one) => ({ ...one, values: moved(one.values, Math.round((from - first!.from) / first!.step)) }))),
  };
}

/** The app as a source for a Loader, which asks for any number of series, one part after the other. */
export function inParts(app: Source): Source {
  return {
    get state() {
      return app.state;
    },
    subscribe: (listener) => app.subscribe(listener),
    get: async <T>(path: string, asking: Parameters<Source["get"]>[1] = {}) => {
      const answers: History[] = [];
      for (const series of partsOf(asking.query!.series as readonly string[])) {
        answers.push(await app.get<History>(path, { ...asking, query: { ...asking.query, series } }));
      }
      return joined(answers) as T;
    },
  };
}

/** The value of a label in the name of a series, as Prometheus writes it. */
export function label(value: string): string {
  return `"${value.replace(/["\\]/g, "\\$&").replace(/\n/g, "\\n")}"`;
}

/** It has a value whenever there is a history at all. */
export const always = 'gonn_admission_state{state="running"}';

/** Where the reference on this server describes the metric of a series. */
export function metricOf(series: string): { readonly name: string; readonly href: string } {
  const name = series.replace(/\{.*/s, "");
  // The count of a histogram is a series of its own in the history only.
  return { name, href: `/handbooks/operator/reference/metrics#${name.replace(/_count$/, "")}` };
}

export interface ChartPlan extends Omit<ChartOptions, "series" | "metrics"> {
  /** Each is a series of the history, or the sum of some. */
  readonly series: readonly { readonly label: string; readonly look?: number; readonly of: readonly string[] }[];
}

/** All series that some charts need, each once. */
export function namesOf(plans: readonly ChartPlan[]): string[] {
  return [...new Set(plans.flatMap(({ series }) => series.flatMap(({ of }) => of)))];
}

export function valuesOf(history: History | undefined, names: readonly string[]): Values {
  const found = names.map((name) => history?.series.find((one) => one.name === name)?.values ?? []).filter((values) => values.length > 0);
  if (found.length < 2) {
    return found[0] ?? [];
  }
  return Array.from({ length: Math.max(...found.map((values) => values.length)) }, (_, at) => {
    const some = found.map((values) => values[at] ?? null).filter((value) => value !== null);
    return some.length > 0 ? some.reduce((sum, value) => sum + value, 0) : null;
  });
}

export const highestOf = (values: Values): number => values.reduce<number>((highest, value) => Math.max(highest, value ?? 0), 0);

/** The latest value, or null. */
export const lastOf = (values: Values): number | null => values.filter((value) => value !== null).at(-1) ?? null;

/** The options and data of a chart. `present` has the last ten minutes, for the present values. */
export function chartOf(plan: ChartPlan, history: History | undefined, present: History | undefined, loading: boolean): readonly [ChartOptions, ChartData] {
  const { series, ...options } = plan;
  return [
    {
      ...options,
      series: series.map(({ label, look }) => ({ label, ...(look ? { look } : {}) })),
      metrics: [...new Map(namesOf([plan]).map(metricOf).map((metric) => [metric.name, metric])).values()],
    },
    {
      from: history?.from ?? 0, step: history?.step ?? 60, loading,
      values: series.map(({ of }) => valuesOf(history, of)),
      ...(present ? { now: series.map(({ of }) => lastOf(valuesOf(present, of))) } : {}),
    },
  ];
}

/** At most `count` values, each the highest of those that it stands for. */
export function fewer(values: Values, count: number): Values {
  const each = Math.ceil(values.length / count);
  return each <= 1 ? values : Array.from({ length: Math.ceil(values.length / each) }, (_, at) => {
    const some = values.slice(at * each, (at + 1) * each).filter((value) => value !== null);
    return some.length > 0 ? highestOf(some) : null;
  });
}
