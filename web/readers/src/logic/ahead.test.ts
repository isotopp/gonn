import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import example from "../../../../internal/readerapi/testdata/article.json";
import { articlesAhead, withVanished } from "./ahead";
import type { Api, Article } from "./api";
import { advance, startReading } from "./reading";
import { fakeSite, key, menuOf, offline, refusal, settled, testApp } from "./testing";
import { texts } from "./texts";
import { beginVisit, choose, rowsOf } from "./visit";

describe("what comes next", () => {
  const visit = choose(beginVisit(menuOf([3, 1, 2], "a"), 9), [1, 2, 3, 5, 6], true);

  it("is the first article of each selected thread, and then the others", () => {
    expect(articlesAhead(visit)).toEqual([1, 5, 2, 3, 6]);
    expect(articlesAhead(beginVisit(menuOf([3], "a"), 9))).toEqual([]);
  });

  it("is the rest of the queue while reading", () => {
    expect(articlesAhead(advance(startReading(visit, "finish"), 2))).toEqual([3, 5, 6]);
  });
});

describe("what vanished from a newer menu", () => {
  const asked = beginVisit(menuOf([1, 1, 1], "a"), 9);
  const newer = (numbers: number[], more = {}) => ({ ...menuOf([1, 1, 1], "a", more), threads: menuOf([1, 1, 1], "a").threads.filter(({ articles }) => numbers.includes(articles[0]!.number)) });

  it("becomes read in its row", () => {
    const visit = withVanished(asked, asked, newer([1, 3]));
    expect(rowsOf(visit).map(({ read }) => read)).toEqual([false, true, false]);
  });

  it("but not what the reader changed, and not what is only too old for the menu", () => {
    const chosen = choose(asked, [2], true);
    expect(withVanished(chosen, asked, newer([1, 3]))).toBe(chosen);
    expect(withVanished(asked, asked, newer([2, 3], { olderUnread: 1 }))).toBe(asked);
    expect(withVanished(asked, asked, newer([2], { hidden: 2, hiddenArticles: [[1, 1], [3, 3]] }))).toBe(asked);
  });
});

/** An app on groups a (two threads), b and c. Each answer waits until it is let go, if `slow`. */
async function site(api: (gonn: ReturnType<typeof fakeSite>["site"]) => Partial<Api> = () => ({}), menus = {}) {
  const gonn = fakeSite({ a: [2, 1], b: [1, 1], c: [1] }, menus);
  const test = testApp({ ...gonn.site, ...api(gonn.site) }, "#/group/a");
  await test.app.start();
  await settled();
  test.app.measure(9);
  const tap = (...names: string[]) => names.forEach((name) => test.app.press(key(name), "page"));
  return { ...test, ...gonn, tap, menusAsked: () => test.api.menu.mock.calls.map(([group]) => group) };
}

describe("loading ahead", () => {
  it("opens the next group without waiting, and loads the one after it", async () => {
    const { app, tap, menusAsked } = await site();
    expect(menusAsked()).toEqual(["a", "b"]);
    tap(" ");
    expect(app.state.visit?.menu.group).toBe("b"); // In the same moment.
    await settled();
    expect(menusAsked()).toEqual(["a", "b", "c"]);
  });

  it("has the selected articles before they are asked for, two requests at a time", async () => {
    const waiting: (() => void)[] = [];
    const { app, api, tap } = await site(() => ({
      article: () => new Promise((resolve) => waiting.push(() => resolve(example as unknown as Article))),
    }));
    tap("a", "b");
    await settled();
    expect(api.article.mock.calls.map(([, number]) => number)).toEqual([1, 3]);
    waiting.splice(0).forEach((answer) => answer());
    await settled();
    waiting.splice(0).forEach((answer) => answer());
    await settled();
    tap(" ");
    for (const number of [1, 2, 3]) {
      expect(app.shown).toEqual({ group: "a", number });
      expect(app.slot(app.shown!)?.status).toBe("ready");
      tap(" ");
    }
    expect(app.state.visit?.menu.group).toBe("b");
    expect(api.article).toHaveBeenCalledTimes(3);
  });

  it("asks again for a menu that failed ahead, instead of showing the old failure", async () => {
    let fail = true;
    const { app, tap } = await site((gonn) => ({
      menu: async (group) => {
        if (group === "b" && fail) {
          throw refusal("internal", 500);
        }
        return gonn.menu!(group);
      },
    }));
    fail = false;
    tap(" ");
    await settled();
    expect([app.state.menuProblem, app.state.visit?.menu.group]).toEqual(["", "b"]);
  });

  it("takes over a menu that is still on its way", async () => {
    let answer: () => void = () => undefined;
    const { app, tap, menusAsked } = await site((gonn) => ({
      menu: async (group) => {
        if (group === "b") {
          await new Promise<void>((resolve) => (answer = resolve));
        }
        return gonn.menu!(group);
      },
    }));
    tap(" ");
    expect(app.state.visit).toBeUndefined();
    answer();
    await settled();
    expect(app.state.visit?.menu.group).toBe("b");
    expect(menusAsked().filter((group) => group === "b")).toHaveLength(1);
  });

  it("shows a crosspost as read in the group that is already open", async () => {
    const { app, tap, states } = await site((gonn) => ({
      marks: async (marks) => {
        const answer = await gonn.marks!(marks);
        if (marks.group !== "a" || states.get("b")!.get(1) === "read") {
          return answer;
        }
        states.get("b")!.set(1, "read"); // Article 1 is in both.
        return { groups: [...answer.groups, { name: "b", unread: 1 }] };
      },
    }));
    tap(" ");
    const rows = () => rowsOf(app.state.visit!).map(({ source, read }) => `${source.subject} ${read}`);
    expect(rows()).toEqual(["T1 false", "T2 false"]);
    await settled();
    expect(rows()).toEqual(["T1 true", "T2 false"]);
  });

  it("finishes a group unseen that has only cancelled articles", async () => {
    const { app, tap, sentTo } = { ...(await site(undefined, { b: { threads: [], through: 2 } })), sentTo: "b" };
    await settled();
    tap(" ");
    expect(app.state.place).toEqual({ screen: "group", group: "c" });
    expect(sentTo).toBe("b");
  });
});

describe("the connection", () => {
  beforeEach(() => void vi.useFakeTimers());
  afterEach(() => void vi.useRealTimers());

  it("may be gone for a while: what is loaded can be read, and the marks follow", async () => {
    let down = false;
    const guard = (gonn: Partial<Api>) => Object.fromEntries((["menu", "article", "marks", "groups", "session"] as const).map((name) => [name, async (...args: never[]) => {
      if (down) {
        throw offline();
      }
      const call = gonn[name] as ((...args: never[]) => Promise<unknown>) | undefined;
      return call ? call(...args) : name === "session" ? { username: "ada" } : example;
    }])) as Partial<Api>;
    const { app, tap, states } = await site(guard);
    tap("a");
    await settled();
    down = true;
    tap(" ", " ", " "); // Two articles, and the group is done.
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    expect(app.state.visit?.menu.group).toBe("b");
    await settled();
    expect([app.state.offline, states.get("a")!.get(1)]).toEqual([true, "unread"]);
    tap("a", " ");
    await settled();
    expect(app.slot(app.shown!)?.status).toBe("failed"); // Not loaded before the connection went.
    down = false;
    await vi.advanceTimersByTimeAsync(2000);
    await settled();
    expect([app.state.offline, app.slot(app.shown!)?.status]).toEqual([false, "ready"]);
    expect([...states.get("a")!.values()]).toEqual(["read", "read", "read"]);
    expect(app.state.groups?.groups.map(({ unread }) => unread)).toEqual([0, 2, 1]);
    expect(app.state.announcement?.text).toBe(texts.connectionBack);
  });

  it("does not hide the message with Undo when it is gone", async () => {
    let down = false;
    const { app, tap } = await site((gonn) => ({
      groups: async () => {
        if (down) {
          throw offline();
        }
        return gonn.groups!();
      },
    }));
    for (const group of ["b", "c"]) {
      tap(" ");
      await settled();
      expect(app.state.place).toEqual({ screen: "group", group });
    }
    down = true;
    tap(" ");
    await settled();
    expect(app.state).toMatchObject({ place: { screen: "groups" }, offline: true, message: { text: texts.markedRead("c", 1), undo: true } });
  });

  it("does not go and come without end if only marks get no answer", async () => {
    const { api, tap } = await site(() => ({ marks: async () => { throw offline(); } }));
    tap(" ");
    await settled();
    expect(api.marks.mock.calls.length).toBeLessThan(4);
    await vi.advanceTimersByTimeAsync(60_000);
    expect(api.marks.mock.calls.length).toBeLessThan(90);
  });

  it("is asked for again at once when the browser says that it is back", async () => {
    let down = true;
    const { app } = await site((gonn) => ({
      menu: async (group) => {
        if (down) {
          throw offline();
        }
        return gonn.menu!(group);
      },
    }));
    expect([app.state.offline, app.state.menuProblem]).toEqual([true, texts.offline]);
    down = false;
    app.tryAgain();
    await settled();
    expect([app.state.offline, app.state.visit?.menu.group]).toEqual([false, "a"]);
  });

  it("is waited for at the start", async () => {
    let down = true;
    const { app } = testApp({ session: async () => {
      if (down) {
        throw offline();
      }
      return { username: "ada" } as never;
    } });
    await app.start();
    expect(app.state.phase).toBe("starting");
    down = false;
    await vi.advanceTimersByTimeAsync(2000);
    expect(app.state.phase).toBe("in");
  });

  it("goes with the page: waiting marks are sent in a way that outlives it", async () => {
    const { app, api, tap } = await site();
    tap("a");
    app.closing();
    expect(api.marks).toHaveBeenCalledWith({ group: "a", selected: [[1, 2]] }, true);
  });
});
