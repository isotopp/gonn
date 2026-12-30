import { describe, expect, it, vi } from "vitest";
import example from "../../../internal/management/testdata/peer-statistics.json";
import sender from "../../../internal/management/testdata/peer-statistics-sender.json";
import young from "../../../internal/management/testdata/peer-statistics-young.json";
import { connect } from "./connection";
import { chartOf, ownPlans, readStatistics, sitePlans, type Statistics } from "./statistics";

const signal = new AbortController().signal;
const answering = (response: Response) => {
  const fetch = vi.fn<typeof globalThis.fetch>().mockResolvedValue(response);
  return { fetch, read: readStatistics(connect("alpha.example", "reader", "fixture", fetch), "week", signal) };
};

describe("the call of the statistics", () => {
  it("asks once for all, with the login", async () => {
    const { fetch, read } = answering(Response.json(example));
    expect(await read).toEqual(example);
    expect(fetch).toHaveBeenCalledTimes(1);
    const [path, request] = fetch.mock.calls[0]!;
    expect(path).toBe("/peers/api/v1/alpha.example/statistics?period=week");
    expect(request).toMatchObject({ credentials: "omit", redirect: "error", cache: "no-store" });
    expect(new Headers(request?.headers).get("Authorization")).toBe("Basic cmVhZGVyOmZpeHR1cmU=");
  });

  it("takes each answer that gonn gives, and one with fields that are new", async () => {
    for (const answer of [sender, young, { ...example, later: 1, site: { ...example.site, junk: { now: 1, values: [] } } }]) {
      await expect(answering(Response.json(answer)).read).resolves.toEqual(answer);
    }
  });

  it("refuses what is not an answer of gonn", async () => {
    const { roundTrip: _, ...without } = example.peer.outbound;
    for (const answer of [
      null, [], {}, { ...example, step: "60" }, { ...example, peer: null }, { ...example, peer: { inbound: null } }, { ...example, peer: { ...example.peer, outbound: without } },
      { ...example, site: { ...example.site, accepted: { now: 1, values: ["1"] } } },
    ]) {
      await expect(answering(Response.json(answer)).read).rejects.toThrow("The server returned invalid statistics.");
    }
    await expect(answering(new Response("<p>Welcome to the hotel")).read).rejects.toThrow("The server returned invalid statistics.");
  });

  it("says what went wrong", async () => {
    for (const [status, text] of [
      [401, "The username or password was rejected."], [403, "This login cannot access that peer."], [404, "The server could not read the statistics."],
      [500, "The server could not read the statistics."], [503, "The server is busy. Try again in a moment."],
    ] as const) {
      await expect(answering(new Response("no", { status })).read).rejects.toMatchObject({ status, message: text });
    }
  });
});

it("each number of the answer is in one chart", () => {
  const all = example as Statistics;
  const charts = [...ownPlans(all.peer.outbound!), ...sitePlans(all.site)].map((plan) => chartOf(plan, all));
  const shown = charts.flatMap(([, { values }]) => values);
  const series = (part: object): unknown[] => ("values" in part ? [part.values] : Object.values(part).filter((one) => typeof one === "object").flatMap(series));
  const given = [...series(all.peer.outbound!), ...series(all.site)];
  expect(given).toHaveLength(16);
  expect(new Set(shown)).toEqual(new Set(given));
  expect(shown).toHaveLength(given.length);
  for (const [options, data] of charts) {
    expect(data).toMatchObject({ from: all.from, step: 60 });
    expect(data.now).toHaveLength(options.series.length);
  }
});
