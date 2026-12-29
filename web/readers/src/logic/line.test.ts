import { describe, expect, it, vi } from "vitest";
import type { Session } from "./api";
import { Line } from "./line";
import { fakeApi, offline, refusal, settled } from "./testing";

const alice: Session = { username: "alice", postIdentity: null, motd: null };
const bob: Session = { username: "bob", postIdentity: null, motd: null };
const marks = { group: "a", read: [1] };

function line(replace = {}) {
  const calls = fakeApi({ session: async () => alice, ...replace });
  const events = { reached: vi.fn(), missed: vi.fn(), otherUser: vi.fn(), session: vi.fn() };
  const slept: number[] = [];
  const made = new Line(calls, events, async (ms) => void slept.push(ms));
  made.trust("alice");
  return { line: made, api: made.api, calls, events, slept };
}

describe("a busy server", () => {
  it.each([["too_many_requests", 429], ["busy", 503], ["unavailable", 503]])(
    "that says %s gets the request again after Retry-After, a little later each time", async (code, status) => {
      const { api, calls, slept } = line();
      calls.marks.mockRejectedValueOnce(refusal(code, status, 1)).mockRejectedValueOnce(refusal(code, status, 2));
      await api.marks(marks);
      expect(calls.marks.mock.calls.map(([sent]) => sent)).toEqual([marks, marks, marks]);
      expect(slept).toEqual([1250, 2500]);
    });

  it("is left alone after four attempts", async () => {
    const { api, calls } = line({ groups: async () => { throw refusal("busy", 503, 1); } });
    await expect(api.groups()).rejects.toMatchObject({ code: "busy" });
    expect(calls.groups).toHaveBeenCalledTimes(4);
  });

  it("is neither a lockout nor a lost connection, which are told at once", async () => {
    const { api, calls, events } = line();
    calls.login.mockRejectedValueOnce(refusal("locked_out", 429, 900));
    await expect(api.login("a", "b")).rejects.toMatchObject({ retryAfter: 900 });
    calls.groups.mockRejectedValueOnce(offline());
    await expect(api.groups()).rejects.toMatchObject({ offline: true });
    expect([calls.login, calls.groups].map((call) => call.mock.calls.length)).toEqual([1, 1]);
    expect([events.reached, events.missed].map((event) => event.mock.calls.length)).toEqual([1, 1]);
  });
});

it("a request that the app gave up tells nothing about the connection, and is not sent again", async () => {
  const { api, calls, events } = line({ search: async () => { throw refusal("replaced", 499); } });
  await expect(api.search({ subject: "a" })).rejects.toMatchObject({ code: "replaced" });
  expect([calls.search.mock.calls.length, events.reached.mock.calls.length, events.missed.mock.calls.length]).toEqual([1, 0, 0]);
});

it("a long Retry-After is told at once, and a post is tried twice at most", async () => {
  const { api, calls, slept } = line();
  calls.groups.mockRejectedValue(refusal("unavailable", 503, 60));
  await expect(api.groups()).rejects.toMatchObject({ retryAfter: 60 });
  calls.post.mockRejectedValue(refusal("busy", 503, 1));
  await expect(api.post({ key: "k", groups: ["a"], subject: "s", text: "t" })).rejects.toMatchObject({ code: "busy" });
  expect([calls.groups.mock.calls.length, calls.post.mock.calls.length, slept]).toEqual([1, 2, [1250]]);
});

describe("the session of another user", () => {
  it("gets no change that had to wait", async () => {
    const { api, calls, events } = line();
    calls.marks.mockRejectedValueOnce(refusal("busy", 503));
    calls.session.mockResolvedValue(bob);
    const answered = vi.fn();
    void api.marks(marks).then(answered, answered);
    await settled();
    expect(events.otherUser).toHaveBeenCalledWith(bob);
    expect(calls.marks).toHaveBeenCalledTimes(1);
    expect(answered).not.toHaveBeenCalled();
  });

  it("is looked for once after a doubt, and before each change while the reader is away", async () => {
    const { line: made, api, calls } = line();
    await api.marks(marks);
    expect(calls.session).toHaveBeenCalledTimes(0);
    made.doubt();
    await Promise.all([api.session(), api.marks(marks), api.saveSettings({})]);
    await api.marks(marks);
    expect(calls.session).toHaveBeenCalledTimes(1);
    made.away = true;
    await api.marks(marks);
    await api.subscribe({ version: "1", groups: [] });
    await api.logout();
    expect(calls.session).toHaveBeenCalledTimes(4);
  });

  it("gets nothing from a page that closes while its marks wait and the reader is away", async () => {
    const { line: made, api, calls } = line();
    void api.marks(marks, true);
    made.away = true;
    void api.marks(marks, true);
    made.doubt();
    void api.marks(marks, true);
    await settled();
    expect(calls.marks).toHaveBeenCalledTimes(2);
  });
});

it("an ended line makes no calls, and no late answer arrives", async () => {
  const { line: made, api, calls, events } = line();
  let answer: (session: Session) => void = () => undefined;
  calls.session.mockReturnValueOnce(new Promise((resolve) => (answer = resolve)));
  const answered = vi.fn();
  void api.session().then(answered, answered);
  made.end();
  answer(bob);
  void api.groups().then(answered, answered);
  await settled();
  expect(calls.groups).not.toHaveBeenCalled();
  expect([answered, events.reached, events.otherUser].map((call) => call.mock.calls.length)).toEqual([0, 0, 0]);
});
