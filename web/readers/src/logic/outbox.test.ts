import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { MarksAnswer, MarksRequest } from "./api";
import { Outbox } from "./outbox";
import { offline, refusal, settled } from "./testing";

const batch = (group: string, number: number, state: "read" | "selected" = "read") => ({ group, marks: new Map([[number, state]]) });

function outbox(send: (marks: MarksRequest, closing?: boolean) => Promise<MarksAnswer> = async ({ group }) => ({ groups: [{ name: group, unread: 0 }] })) {
  const events = { answered: vi.fn(), refused: vi.fn(), sessionEnded: vi.fn(), changed: vi.fn() };
  const call = vi.fn(send);
  return { box: new Outbox(call, events), events, call, sent: () => call.mock.calls.map(([marks]) => marks) };
}

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

describe("the outbox", () => {
  it("sends one request at a time, and joins what waits", async () => {
    const answers: (() => void)[] = [];
    const { box, sent } = outbox(() => new Promise((resolve) => answers.push(() => resolve({ groups: [] }))));
    box.push(batch("a", 1));
    box.push(batch("a", 2));
    box.push(batch("a", 3));
    await settled();
    expect(sent()).toEqual([{ group: "a", read: [1] }]);
    answers[0]!();
    await settled();
    expect(sent().slice(1)).toEqual([{ group: "a", read: [[2, 3]] }]);
  });

  it("lets a selection wait for the next one", async () => {
    const { box, sent } = outbox();
    box.push(batch("a", 1, "selected"), false);
    vi.advanceTimersByTime(500);
    box.push(batch("a", 2, "selected"), false);
    vi.advanceTimersByTime(500);
    expect(sent()).toEqual([]);
    vi.advanceTimersByTime(100);
    expect(sent()).toEqual([{ group: "a", selected: [[1, 2]] }]);
  });

  it("keeps marks without a connection, tries again after 2, 4 and 8 seconds, and goes on in order", async () => {
    let down = true;
    const { box, sent, call } = outbox(async () => {
      if (down) {
        throw offline();
      }
      return { groups: [] };
    });
    box.push(batch("a", 1));
    await settled();
    box.push(batch("b", 1));
    expect([box.stuck, box.empty, call.mock.calls.length]).toEqual([true, false, 1]);
    for (const [wait, calls] of [[1999, 1], [1, 2], [3999, 2], [1, 3]] as const) {
      await vi.advanceTimersByTimeAsync(wait);
      expect(call).toHaveBeenCalledTimes(calls);
    }
    down = false;
    await vi.advanceTimersByTimeAsync(8000);
    expect(sent().slice(3).map(({ group }) => group)).toEqual(["a", "b"]);
    expect([box.stuck, box.empty]).toEqual([false, true]);
  });

  it("settles at once when marks have to wait, but not while it tries", async () => {
    let fail: (error: Error) => void = () => undefined;
    const { box } = outbox(() => new Promise((_, reject) => (fail = reject)));
    const done = vi.fn();
    box.push(batch("a", 1));
    void box.settled().then(done);
    await settled();
    expect(done).not.toHaveBeenCalled();
    fail(offline());
    await settled();
    expect(done).toHaveBeenCalledTimes(1);
    void box.settled().then(done);
    await settled();
    expect(done).toHaveBeenCalledTimes(2);
  });

  it("drops what gonn refuses, and goes on", async () => {
    const { box, events, sent } = outbox(async ({ group }) => {
      if (group === "a") {
        throw refusal("not_found", 404);
      }
      return { groups: [] };
    });
    box.push(batch("a", 1));
    box.push(batch("b", 1));
    await settled();
    expect(events.refused).toHaveBeenCalledWith(batch("a", 1), expect.objectContaining({ code: "not_found" }));
    expect([sent().length, box.empty]).toEqual([2, true]);
  });

  it("waits for the login after the session has ended", async () => {
    let session = false;
    const { box, events, sent } = outbox(async () => {
      if (!session) {
        throw refusal("no_session", 401);
      }
      return { groups: [] };
    });
    box.push(batch("a", 1));
    await settled();
    box.push(batch("a", 2));
    await vi.advanceTimersByTimeAsync(60_000);
    expect([sent().length, events.sessionEnded.mock.calls.length]).toEqual([1, 1]);
    session = true;
    box.resume();
    await settled();
    expect(sent().slice(1)).toEqual([{ group: "a", read: [[1, 2]] }]);
  });

  it("sends everything at once when the page closes, also what is on its way", async () => {
    const { box, call } = outbox(() => new Promise(() => undefined));
    box.push(batch("a", 1));
    box.push(batch("a", 2));
    box.push(batch("b", 1, "selected"), false);
    await settled();
    box.close();
    expect(call.mock.calls.slice(1)).toEqual([[{ group: "a", read: [[1, 2]] }, true], [{ group: "b", selected: [1] }, true]]);
  });

  it("gives each group one request when the page closes, with the last word on each article", async () => {
    const { box, call } = outbox(() => new Promise(() => undefined));
    box.push(batch("x", 1));
    for (const next of [batch("a", 1), batch("b", 1), { ...batch("a", 1, "selected"), clear: 9 }, batch("b", 2), batch("a", 2, "selected")]) {
      box.push(next);
    }
    call.mockClear();
    box.close();
    expect(call.mock.calls.map(([marks]) => marks)).toEqual([
      { group: "x", read: [1] }, { group: "a", read: [[3, 9]], selected: [[1, 2]] }, { group: "b", read: [[1, 2]] },
    ]);
  });

  it("leaves room for other requests when the page closes, and goes on if it can", async () => {
    const answers: (() => void)[] = [];
    const { box, call } = outbox(() => new Promise((resolve) => answers.push(() => resolve({ groups: [] }))));
    const groups = [..."abcdefghij"];
    groups.forEach((group) => box.push(batch(group, 1)));
    call.mockClear();
    answers.length = 0;
    box.close();
    expect(call.mock.calls.map(([{ group }]) => group)).toEqual(groups.slice(0, 5));
    for (let i = 0; i < groups.length; i++) {
      answers.shift()?.();
      await settled();
    }
    expect(call.mock.calls.map(([{ group }]) => group)).toEqual(groups);
  });

  it("knows which groups have marks that are not in", async () => {
    const { box } = outbox(async () => { throw offline(); });
    box.push(batch("a", 1));
    await settled();
    expect([box.holds("a"), box.holds("b"), box.waiting]).toEqual([true, false, true]);
  });
});
