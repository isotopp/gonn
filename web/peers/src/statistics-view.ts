// The view of the statistics. index.html has its words, and this fills in the numbers.

import { Chart, valueText, zoneName } from "../../shared/charts/chart";
import { element, status, working } from "./dom";
import { errorMessage } from "./connection";
import { chartOf, ownPlans, sitePlans, type Plan, type Statistics } from "./statistics";

const parts = element("statistics-parts");
const message = element("statistics-status");
const periods = [...document.querySelectorAll<HTMLButtonElement>("#periods button")];
const ownCharts = element("own-charts");
const siteCharts = element("site-charts");

export interface StatisticsView {
  /** Asks for the present numbers. */
  open(): Promise<void>;
  /** Forgets the numbers, and an answer that is still to come. */
  close(): void;
}

/**
 * Shows what `ask` returns. It asks when it is opened, for another period, and on the button,
 * and never by itself. `ended` is told of each error, and returns whether it has dealt with it.
 */
export function statisticsView(ask: (period: string, signal: AbortSignal) => Promise<Statistics>, ended: (error: unknown) => boolean): StatisticsView {
  let shown: Statistics | undefined;
  let period = "day";
  let asking: AbortController | undefined;
  const charts = new Map<HTMLElement, Chart[]>();

  function mark(name: string): void {
    period = name;
    for (const button of periods) {
      button.setAttribute("aria-pressed", String(button.value === name));
    }
  }

  async function load(name: string): Promise<void> {
    asking?.abort();
    const mine = asking = new AbortController();
    mark(name);
    parts.classList.add("is-loading");
    try {
      const answer = await working(message, "Loading…", ask(name, mine.signal), () => asking === mine);
      if (asking === mine) {
        show(answer);
        status(message, "");
      }
    } catch (error) {
      if (asking !== mine || ended(error)) {
        return;
      }
      status(message, `${errorMessage(error)}${shown ? " The numbers below are the last ones." : ""}`, true);
      mark(shown?.period ?? name);
    } finally {
      if (asking === mine) {
        asking = undefined;
        parts.classList.remove("is-loading");
      }
    }
  }

  function show(answer: Statistics): void {
    shown = answer;
    const { peer: { inbound, outbound }, site } = answer;
    const past = site.accepted.values.length > 0;
    const own = outbound !== null && [outbound.accepted, outbound.waiting, outbound.connections].some(({ values }) => values.length > 0);
    const feed = (direction: { readonly paused: boolean } | null) => (direction ? direction.paused ? "Paused" : "On" : "No agreement");
    const count = (value: number | null | undefined) => (value == null ? "Unknown" : valueText(value, "count"));

    const time = new Date(answer.to * 1000).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
    element("statistics-time").textContent = `As of ${time}. Times are those of ${zoneName()}.`;
    element("feed-to-you").textContent = feed(outbound);
    element("feed-from-you").textContent = feed(inbound);
    element("waiting").textContent = count(outbound?.waiting.now);
    element("connections").textContent = count(outbound?.connections.now);
    for (const fact of document.querySelectorAll<HTMLElement>(".only-outbound")) {
      fact.hidden = !outbound;
    }
    element("no-outbound").hidden = outbound !== null;
    element("no-past").hidden = past || own;
    element("no-own-past").hidden = !outbound || own || !past;
    element("whole-site").hidden = !past;
    element("site-with-you").hidden = !inbound;
    element("site-without-you").hidden = inbound !== null;
    parts.hidden = false;
    draw(ownCharts, own ? ownPlans(outbound!) : []);
    draw(siteCharts, past ? sitePlans(site) : []);

    function draw(place: HTMLElement, plans: readonly Plan[]): void {
      const present = charts.get(place) ?? [];
      if (present.length !== plans.length) {
        present.forEach((chart) => chart.close());
        present.splice(0, present.length, ...plans.map(() => new Chart("h3")));
        place.replaceChildren(...present.map((chart) => chart.element));
        charts.set(place, present);
      }
      plans.forEach((plan, at) => present[at]!.show(...chartOf(plan, answer)));
    }
  }

  for (const button of periods) {
    button.onclick = () => void load(button.value);
  }
  element("refresh").onclick = () => void load(period);

  return {
    open: () => load(period),
    close() {
      asking?.abort();
      asking = shown = undefined;
      for (const [place, some] of charts) {
        some.forEach((chart) => chart.close());
        place.replaceChildren();
      }
      charts.clear();
      parts.hidden = true;
      parts.classList.remove("is-loading");
      status(message, "");
    },
  };
}
