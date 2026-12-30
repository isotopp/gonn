import { describe, expect, it, vi } from "vitest";
import reference from "../../../../docs/reference/metrics.md?raw";
import example from "../../../../internal/adminapi/examples/history.json";
import { series as kept } from "../../../../internal/adminapi/examples/metrics.json";
import { maxSeries } from "../../../shared/charts/chart";
import { always, chartOf, fewer, inParts, joined, label, metricOf, namesOf, partsOf, periodOf, periods, valuesOf, type History } from "./history";
import { buffersPlan, feedPlans, peerPlans, queuesPlan, readerPlans, searchPlans, storagePlans, syncsOf, takenBy, waitingFor } from "./plans";
import { settled, testApp } from "./testing";

const named = (label: string) => kept.map((name) => new RegExp(`${label}="([^"]*)"`).exec(name)?.[1]).find(Boolean)!;
const [peer, buffer] = [named("peer"), named("buffer")];
const plans = [...feedPlans, ...storagePlans, ...readerPlans, ...searchPlans, ...peerPlans(peer)];
const answer = example as History;
const rows = [...reference.matchAll(/^\| `(gonn_[a-z_]+)`/gm)].map(([, name]) => name);

describe("the charts of the pages", () => {
  it("ask only for series that gonn keeps", () => {
    const names = [...namesOf(plans), syncsOf(buffer), waitingFor(peer), always];
    expect(names.length).toBeGreaterThan(35);
    expect(names.filter((name) => !kept.includes(name))).toEqual([]);
  });

  it("lead to a row of the reference each", () => {
    for (const name of [...namesOf(plans), syncsOf("news"), takenBy("x")]) {
      const { href } = metricOf(name);
      expect(href).toMatch(/^\/handbooks\/operator\/reference\/metrics#gonn_[a-z_]+$/);
      expect(rows, name).toContain(href.split("#")[1]);
    }
  });

  it("have at most as many series as there are colours, each with a name and a look of its own", () => {
    for (const plan of plans) {
      expect(plan.series.length, plan.title).toBeLessThanOrEqual(maxSeries);
      expect(new Set(plan.series.map(({ label }) => label)).size).toBe(plan.series.length);
      expect(new Set(plan.series.map(({ look }, at) => look ?? at + 1)).size, plan.title).toBe(plan.series.length);
    }
  });

  it("choose the longest queues and the slowest buffers", () => {
    const history = (values: Record<string, number[]>): History => ({ from: 0, to: 60, step: 60, series: Object.entries(values).map(([name, values]) => ({ name, kind: "gauge", values })) });
    const peers = ["a", "b", "c", "d", "e", "f", "g"];
    const queues = history(Object.fromEntries(peers.map((peer, at) => [waitingFor(peer), [0, at * 10]])));
    expect(queuesPlan(peers, queues).series.map(({ label }) => label)).toEqual(["g", "f", "e", "d", "c"]);
    expect(queuesPlan(peers, queues).title).toBe("The five longest queues");
    expect(queuesPlan(peers, undefined).series).toEqual([]);
    const syncs = history(Object.fromEntries(peers.map((name, at) => [syncsOf(name), [at / 100]])));
    expect(buffersPlan(peers, syncs).series.map(({ label }) => label)).toEqual(["g", "f", "e", "d", "c"]);
    expect(buffersPlan(peers.slice(0, 3), syncs).series.map(({ label }) => label)).toEqual(["a", "b", "c"]);
  });
});

describe("the values", () => {
  it("come from the answer, with their gaps, and those of the last minutes are the present ones", () => {
    const plan = { title: "x", unit: "count", series: [{ label: "a", of: [answer.series[0]!.name] }, { label: "b", look: 4, of: [answer.series[2]!.name] }] } as const;
    const [options, data] = chartOf(plan, answer, answer, false);
    expect(options.metrics!.map(({ name }) => name)).toEqual(["gonn_articles_total", "gonn_storage_free_bytes"]);
    expect(options.series).toEqual([{ label: "a" }, { label: "b", look: 4 }]);
    expect(data).toMatchObject({ from: answer.from, step: 60, values: [[2.5, 0, null, null, 0.333333, null], []], now: [0.333333, null] });
    expect(chartOf(plan, answer, undefined, false)[1].now).toBeUndefined();
  });

  it("are added up where a line has several series", () => {
    const [a, b, c] = answer.series.map(({ name }) => name);
    expect(valuesOf(answer, [a!, b!])).toEqual([2.5, 0, null, 123457000, 0.333333, null]);
    expect(valuesOf(answer, [c!, "unknown"])).toEqual([]);
  });

  it("become fewer by the highest of some", () => {
    expect(fewer([1, 5, null, null, 2, 3, 9], 4)).toEqual([5, null, 3, 9]);
    expect(fewer([1, null], 4)).toEqual([1, null]);
  });
});

describe("a question for many series", () => {
  it("has at most 50 in a request, and an address that Apache takes", () => {
    const names = Array.from({ length: 120 }, (_, at) => waitingFor(`news${at}.example`));
    expect(partsOf(names).map((part) => part.length)).toEqual([50, 50, 20]);
    expect(partsOf(names).flat()).toEqual(names);
    const long = Array.from({ length: 60 }, (_, at) => takenBy(`${"n".repeat(120)}${at}.example`));
    for (const part of partsOf(long)) {
      expect(new URLSearchParams(part.map((name) => ["series", name])).toString().length).toBeLessThan(6100);
    }
  });

  it("is asked one part after the other, and put together at the same times", async () => {
    let from = 600;
    const running = vi.fn();
    let open = 0;
    const { app, asked } = testApp({
      "GET /metrics/history": async (_: unknown, path: string) => {
        running(++open);
        await Promise.resolve();
        open--;
        const series = new URLSearchParams(path.split("?")[1]).getAll("series");
        const answer = { from, to: from + 200, step: 60, series: series.map((name) => ({ name, kind: "gauge", values: [1, 2, 3] })) };
        from += 60;
        return answer;
      },
    });
    const names = Array.from({ length: 60 }, (_, at) => waitingFor(`news${at}.example`));
    const history = await inParts(app).get<History>("/metrics/history", { query: { series: names, from: -3600, step: 60 } });
    await settled();
    expect(asked).toHaveLength(2);
    expect(Math.max(...running.mock.calls.map(([open]) => open as number))).toBe(1);
    expect(history.series.map(({ name }) => name)).toEqual(names);
    expect([history.from, history.series[0]!.values, history.series[59]!.values]).toEqual([600, [1, 2, 3], [null, 1, 2, 3]]);
  });

  it("works also if the clock was set back in between", () => {
    const part = (from: number, values: number[]): History => ({ from, to: 0, step: 60, series: [{ name: `${from}`, kind: "", values }] });
    expect(joined([part(120, [1, 2]), part(60, [7, 8, 9]), part(120, [])]).series.map(({ values }) => values)).toEqual([[1, 2], [8, 9], []]);
  });
});

it("the period is that of the address, or a day", () => {
  expect([periodOf({ period: "week" }), periodOf({}), periodOf({ period: "year" })].map(({ name }) => name)).toEqual(["week", "day", "day"]);
  // gonn gives at most 1,500 values for a series, and has full hours for what is older than two days.
  for (const { length, step } of periods) {
    expect(length / step).toBeLessThan(1498);
    expect(step % (length > 2 * 86_400 ? 3600 : 60)).toBe(0);
  }
});

it("a name in a label is written as Prometheus does", () => {
  expect(label('a"b\\c\nd')).toBe('"a\\"b\\\\c\\nd"');
});
