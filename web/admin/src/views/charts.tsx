import type { ComponentChildren } from "preact";
import { useLayoutEffect, useMemo, useRef } from "preact/hooks";
import { Chart, zoneName, type ChartData, type ChartOptions } from "../../../shared/charts/chart";
import type { App } from "../logic/app";
import { always, chartOf, inParts, namesOf, periodOf, periods, valuesOf, type ChartPlan, type History } from "../logic/history";
import type { Loaded } from "../logic/loader";
import { hashOf } from "../logic/place";
import { useLoaded } from "./load";
import { Problem } from "./problem";

/** gonn has new values each minute. */
export const refresh = 60_000;
/** The present values are the latest of so many seconds. */
const recent = 600;

/** The choice of the period, which is in the address. */
export function Periods({ app }: { app: App }) {
  const { path, query } = app.state.place;
  const chosen = periodOf(query);
  return (
    <div class="periods">
      <nav aria-label="Period">
        <ul class="periods-list">
          {periods.map(({ name, title }) => (
            <li key={name}>
              <a class="button period" href={hashOf({ path, query: { ...query, period: name } })} aria-current={name === chosen.name ? "true" : undefined}>{title}</a>
            </li>
          ))}
        </ul>
      </nav>
      <p class="quiet periods-zone">Times are those of your browser, <bdi>{zoneName()}</bdi>.</p>
    </div>
  );
}

export interface Past extends Loaded<History> {
  /** The last minutes, or undefined if `data` has them itself. */
  readonly present: History | undefined;
  /** Whether `data` is still that of another period. */
  readonly waiting: boolean;
  /** Whether gonn has no history for this period at all. */
  readonly none: boolean;
  reload(): Promise<void>;
}

/** The history of some series in the period of the address, kept fresh. */
export function useHistory(app: App, names: readonly string[]): Past {
  const source = useMemo(() => inParts(app), [app]);
  const period = periodOf(app.state.place.query);
  const series = [always, ...names];
  const past = useLoaded<History>(source, "/metrics/history", { query: { series, from: -period.length, step: period.step }, every: refresh });
  // In a longer period, the last value can be the mean of some hours.
  const present = useLoaded<History>(source, "/metrics/history", { query: { series, from: -recent, step: 60 }, every: refresh });
  return {
    ...past,
    present: present.data,
    waiting: past.loading && past.data !== undefined && past.data.step !== period.step,
    none: past.data !== undefined && valuesOf(past.data, [always]).length === 0 && past.error === undefined,
  };
}

/** Shows the error of the history, or that there is none yet, or else what is in it. */
export function PastView({ past, children }: { past: Past; children: ComponentChildren }) {
  return (
    <>
      <Problem error={past.error} onRetry={() => void past.reload()} />
      {past.none
        ? <p class="notice notice-text">There are no values yet. gonn takes a sample of its metrics each minute, and has the first values two minutes after its start. This page then shows them by itself.</p>
        : past.data !== undefined ? children : past.error === undefined && <p class="quiet">Loading…</p>}
    </>
  );
}

/** Charts side by side, if there is room. */
export function Charts({ plans, past }: { plans: readonly ChartPlan[]; past: Past }) {
  return (
    <div class="charts">
      {plans.map((plan, at) => <PlannedChart key={at} plan={plan} past={past} />)}
    </div>
  );
}

function PlannedChart({ plan, past: { data, present, waiting } }: { plan: ChartPlan; past: Past }) {
  const [options, values] = useMemo(() => chartOf(plan, data, present, waiting), [plan, data, present, waiting]);
  return <ChartView options={options} data={values} />;
}

/** The chart of web/shared in a view. */
export function ChartView({ options, data }: { options: ChartOptions; data: ChartData }) {
  const place = useRef<HTMLDivElement>(null);
  const chart = useRef<Chart>(undefined);
  useLayoutEffect(() => {
    const made = chart.current = new Chart();
    place.current!.append(made.element);
    return () => made.close();
  }, []);
  useLayoutEffect(() => chart.current!.show(options, data), [options, data]);
  return <div class="charts-place" ref={place} />;
}

/** A page whose charts are always the same. */
export function PlannedPage({ app, plans, children }: { app: App; plans: readonly ChartPlan[]; children?: ComponentChildren }) {
  const past = useHistory(app, useMemo(() => namesOf(plans), [plans]));
  return (
    <>
      <Periods app={app} />
      {children}
      <PastView past={past}><Charts plans={plans} past={past} /></PastView>
    </>
  );
}
