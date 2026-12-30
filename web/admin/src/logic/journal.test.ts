import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { filterOf, Journal, pageSize, queryOf, type Entry, type Filter } from "./journal";
import { offline, refusal, settled, testApp } from "./testing";

beforeEach(() => void vi.useFakeTimers({ now: new Date("2026-12-30T14:00:00Z") }));
afterEach(() => void vi.useRealTimers());

/** A gonn whose journal has so many entries. */
async function journal(count: number, filter: Filter = {}, before?: Entry[]) {
  const gonn = { count };
  const test = testApp({ "GET /journal": (_: unknown, path: string) => {
    const query = new URLSearchParams(path.split("?")[1]);
    const newest = Math.min(gonn.count, Number(query.get("before") ?? Infinity) - 1);
    return { entries: Array.from({ length: Math.min(newest, Number(query.get("limit"))) }, (_, at) => ({ id: newest - at })) };
  } });
  await test.app.start();
  test.asked.length = 0;
  const all = new Journal(test.app, filter, before);
  all.start();
  await settled();
  const ids = () => all.state.entries.map(({ id }) => id);
  return { ...test, gonn, all, ids, next: () => vi.advanceTimersByTimeAsync(10_000) };
}
const down = (from: number, to: number) => Array.from({ length: from - to + 1 }, (_, at) => from - at);

describe("the journal", () => {
  it("shows a page, and older entries on demand up to the first", async () => {
    const { all, ids, asked } = await journal(120);
    expect([ids(), all.state.more]).toEqual([down(120, 71), true]);
    void all.showOlder();
    await all.showOlder(); // A second press while it loads.
    await settled();
    expect([ids(), all.state.more]).toEqual([down(120, 21), true]);
    await all.showOlder();
    expect([ids(), all.state.more]).toEqual([down(120, 1), false]);
    await all.showOlder();
    expect(asked).toEqual(["GET /journal?limit=51", "GET /journal?limit=51&before=71", "GET /journal?limit=51&before=21"]);
  });

  it("knows without another request that a full page is the last", async () => {
    const { all } = await journal(pageSize);
    expect([all.state.entries.length, all.state.more]).toEqual([pageSize, false]);
  });

  it("only counts what arrives, until it is asked for", async () => {
    const { all, ids, gonn, next, asked } = await journal(60);
    gonn.count = 63;
    await next();
    expect([ids(), all.state.arrived]).toEqual([down(60, 11), 3]);
    expect(asked.at(-1)).toBe("r GET /journal?limit=51");
    await all.showOlder();
    expect([ids(), all.state.arrived]).toEqual([down(60, 1), 3]);
    all.showArrived();
    expect([ids(), all.state.arrived]).toEqual([down(63, 1), 0]);
    await next();
    expect(all.state.arrived).toBe(0);
  });

  it("leaves no gap if more than a page arrived", async () => {
    const { all, ids, gonn, next } = await journal(3);
    gonn.count = 100;
    await next();
    expect([ids(), all.state.arrived]).toEqual([[3, 2, 1], pageSize + 1]);
    all.showArrived();
    expect([ids(), all.state.more]).toEqual([down(100, 51), true]);
    await all.showOlder();
    expect(ids()).toEqual(down(100, 1));
  });

  it("shows the first entry at once, since nobody reads yet", async () => {
    const { ids, gonn, next } = await journal(0);
    expect(ids()).toEqual([]);
    gonn.count = 1;
    await next();
    expect(ids()).toEqual([1]);
  });

  it("keeps what is there if something fails", async () => {
    const { all, ids, answers, next } = await journal(60);
    const works = answers["GET /journal"];
    answers["GET /journal"] = refusal("busy");
    await all.showOlder();
    expect([ids(), all.state.olderError, all.state.more]).toEqual([down(60, 11), refusal("busy"), true]);
    await next();
    expect([ids(), all.state.error]).toEqual([down(60, 11), refusal("busy")]);
    answers["GET /journal"] = works;
    await next();
    await all.showOlder();
    expect([ids(), all.state.error, all.state.olderError]).toEqual([down(60, 1), undefined, undefined]);
    answers["GET /journal"] = offline();
    await next();
    expect(all.state.error).toBeUndefined(); // The frame says it.
  });

  it("has the entries of the filter before only until there are others, or an error", async () => {
    const old = [{ id: 7 } as Entry];
    const { ids, all } = await journal(2, { by: "kris" }, old);
    expect([ids(), all.state.stale]).toEqual([[2, 1], false]);
    const { app } = testApp({ "GET /journal": refusal("busy") });
    await app.start();
    const failed = new Journal(app, {}, old);
    expect([failed.state.entries, failed.state.stale]).toEqual([old, true]);
    failed.start();
    await settled();
    expect(failed.state.entries).toEqual([]);
  });

  it("does not add older entries after it was stopped", async () => {
    const { all, ids } = await journal(60);
    const older = all.showOlder();
    all.stop();
    await older;
    expect(ids()).toEqual(down(60, 11));
  });
});

describe("the filters", () => {
  const now = () => Date.now();

  it("come from the address, which may have others", () => {
    expect(filterOf({ kind: "login", by: "kris", time: "24h", other: "x", about: "" })).toEqual({ kind: "login", by: "kris", time: "24h" });
  });

  it("become the query, with a time before now or between two", () => {
    expect(queryOf({ kind: "own", by: "kris", action: "reload", about: "a" }, now())).toEqual({ kind: "own", by: "kris", action: "reload", about: "a" });
    expect(queryOf({ time: "24h", from: "2026-01-01T00:00Z" }, now())).toEqual({ since: "2026-12-29T14:00:00.000Z" });
    expect(queryOf({ time: "between", from: "2026-12-01T00:00Z", to: "2026-12-02T00:00Z" }, now())).toEqual({ since: "2026-12-01T00:00:00Z", until: "2026-12-02T00:00:00Z" });
    expect(queryOf({ time: "constructor", from: "x" }, now())).toEqual({});
  });

  it("have the same beginning on every page", async () => {
    const { all, asked } = await journal(120, { time: "1h" });
    vi.setSystemTime(new Date("2026-12-30T15:00:00Z"));
    await all.showOlder();
    expect(asked.map((path) => /since=([^&]*)/.exec(path)?.[1])).toEqual(Array(2).fill("2026-12-30T13%3A00%3A00.000Z"));
  });
});
