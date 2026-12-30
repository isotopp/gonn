import { afterEach, describe, expect, it, vi } from "vitest";
import type { Api, ArticleState, Hit, SearchAnswer, ThreadAnswer } from "./api";
import { hashOf, placeOf } from "./place";
import { noQuery } from "./query";
import { changeForm, cursorOf, isChanged, placeText, submit } from "./search";
import { fakeSite, key, offline, refusal, settled, testApp } from "./testing";
import { texts } from "./texts";

const hit = (group: string, number: number, state: ArticleState = "unread", also: Hit["groups"] = []): Hit => ({
  group, number, groups: [{ group, number }, ...also], messageId: `<${group}${number}@example.net>`, subject: `Helmet ${group}${number}`, from: "Anna", date: "2026-12-16T11:00:00Z", lines: 2, state,
});

/** Answers with these pages, one after the other. The option `page` is the number of a page. */
const pagesOf = (pages: readonly (readonly Hit[])[], more: Partial<SearchAnswer> = {}): Api["search"] => async ({ page = "0" }) =>
  ({ hits: pages[Number(page)]!, next: Number(page) + 1 < pages.length ? `${Number(page) + 1}` : null, ...more });

const threadOf = (...articles: [string, number, ArticleState?][]): ThreadAnswer => ({
  thread: { root: "<r@x>", subject: "Helmet", articles: articles.map(([group, number, state], depth) => ({ ...hit(group, number, state), depth })) }, more: false,
});

async function site(hash: string, api: Partial<Api> = {}) {
  const gonn = fakeSite({ a: [1, 3, 1], b: [1, 1] });
  const test = testApp({ ...gonn.site, search: pagesOf([[hit("a", 5), hit("b", 2), hit("a", 1)]]), ...api }, hash);
  await test.app.start();
  await settled();
  const press = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(name === "UNDO" ? key("z", { ctrl: true }) : key(name === "SPACE" ? " " : name), "page");
      await settled();
    }
  };
  const search = async (changes: Parameters<typeof changeForm>[1]) => {
    changeForm(test.app, changes);
    submit(test.app);
    await settled();
  };
  const back = async () => {
    test.address.back();
    await settled();
  };
  const results = () => test.app.state.searching.results!;
  const rows = () => results().hits.map(({ group, number, state }) => `${group}${number}${state[0]}`).join(" ");
  const states = (group: string) => [...gonn.states.get(group)!.values()].map((state) => state[0]).join("");
  return { ...test, press, search, back, results, rows, states };
}

afterEach(() => void vi.useRealTimers());

describe("the address", () => {
  it("has the search, the thread and the article, and leads back to them", () => {
    const query = { subject: '"a+b" & #ü', author: "x@y", groups: "comp.*,!comp.lang.c++", first: "2026-12-01", last: "2026-12-16" };
    for (const place of [
      { screen: "search", query: noQuery }, { screen: "search", query },
      { screen: "search", query, thread: { group: "a/b.c++", number: 3 } }, { screen: "search", query, thread: { group: "a", number: 3 }, open: { group: "b", number: 4 } },
    ] as const) {
      expect(placeOf(hashOf(place))).toEqual(place);
    }
    expect(hashOf({ screen: "search", query: noQuery })).toBe("#/search");
    expect(placeOf("#/search?subject=%E0%A4%A&article=a/0&thread=7")).toMatchObject({ screen: "search" });
    expect(placeOf("#/search?article=a/0&thread=7")).toEqual({ screen: "search", query: noQuery });
    expect(placeOf("#/searching")).toEqual({ screen: "groups" });
  });

  it("keeps the search over a reload, with the pages and the row", async () => {
    const pages = pagesOf([[hit("a", 5)], [hit("b", 2)], [hit("a", 1)]]);
    const first = await site("#/search?subject=helmet", { search: pages });
    await first.press("m");
    expect([first.rows(), cursorOf(first.app)]).toEqual(["a5u b2u", "b/2"]);
    const again = testApp({ ...fakeSite({ a: [1] }).site, search: pages }, first.address.hash);
    again.address.state = first.address.state;
    await again.app.start();
    await settled();
    expect([again.app.state.searching.results!.hits.length, cursorOf(again.app)]).toEqual([2, "b/2"]);
  });

  it("does not trust what another version left in the history", async () => {
    const test = testApp({ search: pagesOf([[hit("a", 5)], []]) }, "#/search?subject=helmet");
    test.address.state = { searched: { hits: "all" } };
    await test.app.start();
    await settled();
    expect(test.api.search).toHaveBeenCalledTimes(1);
  });
});

describe("a search", () => {
  it("begins with F, in the group that is open, and asks only when it is sent", async () => {
    const { app, api, press, search, address } = await site("#/group/a");
    await press("F");
    expect([app.screen, app.state.searching.form, app.state.searching.typing, app.goText]).toEqual(["search", { ...noQuery, groups: "a" }, true, "Search"]);
    changeForm(app, { subject: "h" });
    changeForm(app, { subject: "helmet" });
    await settled();
    expect(api.search).not.toHaveBeenCalled();
    await search({ groups: "" });
    expect(api.search.mock.calls.map(([options]) => options)).toEqual([{ subject: "helmet" }]);
    expect(address.hash).toBe("#/search?subject=helmet");
    expect([app.state.searching.typing, placeText(app)]).toEqual([false, "3 articles"]);
  });

  it("without a word, or with the days the wrong way round, is not sent", async () => {
    const { app, api, search } = await site("#/search");
    await search({ groups: "a", subject: '""' });
    expect(app.state.searching.error).toBe(texts.needWord);
    await search({ subject: "x", first: "2026-12-16", last: "2026-12-01" });
    expect(app.state.searching.error).toBe(texts.daysReversed);
    expect(api.search).not.toHaveBeenCalled();
    changeForm(app, { last: "" });
    expect(app.state.searching.error).toBe("");
  });

  it("goes on by next alone, also after a page without hits", async () => {
    const { app, press, rows, results, api } = await site("#/search?subject=helmet", { search: pagesOf([[], [hit("a", 5)], [], [hit("a", 5), hit("a", 1)]]) });
    expect([rows(), results().answered, app.goText]).toEqual(["", true, "Search on"]);
    await press("SPACE");
    expect([rows(), app.goText]).toEqual(["a5u", "Read this article"]);
    await press("m");
    expect([rows(), results().next]).toEqual(["a5u", "3"]);
    await press("m");
    expect([rows(), results().next, cursorOf(app)]).toEqual(["a5u a1u", null, "a/1"]);
    await press("m");
    expect(app.state.message?.text).toBe(texts.noMoreHits);
    expect(api.search.mock.calls.map(([options]) => options)).toEqual([{ subject: "helmet" }, { subject: "helmet", page: "1" }, { subject: "helmet", page: "2" }, { subject: "helmet", page: "3" }]);
  });

  it("gives up the one before it, whose late answer changes nothing", async () => {
    const answers: (() => void)[] = [];
    const { app, api, search, rows } = await site("#/search", {
      search: ({ subject }) => new Promise((resolve) => answers.push(() => resolve({ hits: [hit("a", subject === "one" ? 1 : 2)], next: null }))),
    });
    await search({ subject: "one" });
    await search({ subject: "two" });
    const signals = api.search.mock.calls.map(([, signal]) => signal!.aborted);
    expect(signals).toEqual([true, false]);
    answers[1]!();
    await settled();
    answers[0]!();
    await settled();
    expect(rows()).toBe("a2u");
    await search({ subject: "three" });
    app.go({ screen: "groups" });
    expect(api.search.mock.calls[2]![1]!.aborted).toBe(true);
  });

  it("that was left before its answer is asked again on the way back", async () => {
    let answer = false;
    const { app, api, search, back, rows } = await site("#/search", { search: () => (answer ? pagesOf([[hit("a", 5)]])({}) : new Promise(() => undefined)) });
    await search({ subject: "one" });
    app.go({ screen: "groups" });
    answer = true;
    await back();
    expect([api.search.mock.calls.length, rows()]).toEqual([2, "a5u"]);
  });

  it("sent again without a change shows what has arrived", async () => {
    const { app, api, search, rows } = await site("#/search?subject=helmet");
    api.search.mockImplementation(pagesOf([[hit("b", 9)]]));
    expect(isChanged(app.state.searching)).toBe(false);
    await search({});
    expect(rows()).toBe("b9u");
  });
});

describe("what goes wrong", () => {
  it("asks for a group if gonn can search only one", async () => {
    const { app, search, results, rows } = await site("#/search?subject=helmet", {
      search: async (options) => {
        if (!options.groups) {
          throw refusal("group_needed", 409);
        }
        return { hits: [hit("a", 1)], next: null, onlyGroup: "a" };
      },
    });
    expect([results().problem, app.state.searching.typing, app.goText]).toEqual([{ text: texts.groupNeeded, group: true }, true, "Change the search"]);
    await search({ groups: "a" });
    expect([results().problem, results().onlyGroup, rows()]).toEqual([undefined, "a", "a1u"]);
  });

  it("tells that gonn is busy, and tries again", async () => {
    let busy = true;
    const { app, api, press, results, rows } = await site("#/search?subject=helmet", { search: async (options) => (busy ? Promise.reject(refusal("busy", 503, 1)) : pagesOf([[hit("a", 1)]])(options)) });
    expect([results().problem?.text, app.goText, app.state.offline]).toEqual([texts.busy, "Try again", false]);
    expect(api.search).toHaveBeenCalledTimes(2); // The app tries once more by itself, and no longer.
    busy = false;
    await press("SPACE");
    expect(rows()).toBe("a1u");
  });

  it("keeps the hits if the next page does not come, and asks when the connection is back", async () => {
    vi.useFakeTimers();
    const pages = pagesOf([[hit("a", 5)], [hit("a", 1)]]);
    let broken = false;
    const { app, press, rows, results } = await site("#/search?subject=helmet", { search: (options) => (broken ? Promise.reject(offline()) : pages(options)) });
    broken = true;
    await press("m");
    expect([rows(), results().problem?.text, app.state.offline]).toEqual(["a5u", texts.offline, true]);
    broken = false;
    await vi.advanceTimersByTimeAsync(5_000);
    await settled();
    expect([rows(), results().problem]).toEqual(["a5u a1u", undefined]);
  });

  it("shows the login if the session has ended, and then the hits", async () => {
    let ended = true;
    const { app, rows } = await site("#/search?subject=helmet", { search: (options) => (ended ? Promise.reject(refusal("no_session", 401)) : pagesOf([[hit("a", 1)]])(options)) });
    expect(app.state.phase).toBe("login");
    ended = false;
    await app.login("fixture-reader", "x");
    await settled();
    expect([app.state.phase, rows()]).toEqual(["in", "a1u"]);
  });

  it("shows nothing of it to the next user", async () => {
    const { app } = await site("#/search?subject=helmet");
    await app.logout();
    expect([app.state.searching.results, app.state.searching.form]).toEqual([undefined, noQuery]);
  });
});

describe("an article that was found", () => {
  it("opens, is read in its own group, and leads back to the same row", async () => {
    const { app, press, address, rows, states, api } = await site("#/search?subject=helmet");
    await press("ArrowDown", "ArrowRight");
    expect([app.screen, app.shown, address.hash]).toEqual(["article", { group: "b", number: 2 }, "#/search?subject=helmet&article=b%2F2"]);
    expect([rows(), states("a"), states("b")]).toEqual(["a5u b2r a1u", "uuuuu", "ur"]);
    expect(app.state.groups?.groups.map(({ unread }) => unread)).toEqual([5, 1]);
    await press("=");
    expect([app.screen, cursorOf(app), address.hash, address.below.length]).toEqual(["search", "b/2", "#/search?subject=helmet", 0]);
    expect(api.search).toHaveBeenCalledTimes(1);
    await press("UNDO");
    expect([rows(), states("b")]).toEqual(["a5u b2u a1u", "uu"]);
  });

  it("comes back with the browser's button too", async () => {
    const { app, press, back, rows, api } = await site("#/search?subject=helmet");
    await press("ArrowDown", "SPACE");
    await back();
    expect([app.screen, cursorOf(app), rows(), api.search.mock.calls.length]).toEqual(["search", "b/2", "a5u b2r a1u", 1]);
  });

  it("is followed by the next hit, whose back is one step too", async () => {
    const { app, press, address, states, rows } = await site("#/search?subject=helmet");
    await press("SPACE");
    expect([placeText(app), app.goText, app.backText]).toEqual(["article 1 of 3", "Next article", "Back to the search"]);
    await press("SPACE", "n");
    expect([app.shown, app.goText, states("a"), states("b")]).toEqual([{ group: "a", number: 1 }, "Back to the search", "ruuur", "ur"]);
    await press("p");
    expect(app.shown).toEqual({ group: "b", number: 2 });
    await press("n", "SPACE");
    expect([app.screen, address.below.length, cursorOf(app), rows()]).toEqual(["search", 0, "a/1", "a5r b2r a1r"]);
  });

  it("is loaded once, with those after it, and nothing before one is open", async () => {
    const { api, press } = await site("#/search?subject=helmet");
    expect([api.article.mock.calls.length, api.articleById.mock.calls.length]).toEqual([0, 0]);
    await press("ArrowDown", "SPACE", "n");
    expect(api.article.mock.calls.map(([group, number]) => `${group}${number}`)).toEqual(["b2", "a1"]);
    expect(api.articleById).not.toHaveBeenCalled();
  });

  it("stays kept for later, and l keeps and releases it", async () => {
    const { app, press, rows, states } = await site("#/search?subject=helmet", { search: pagesOf([[hit("a", 5, "later"), hit("b", 2)]]) });
    await press("SPACE");
    expect(rows()).toBe("a5l b2u");
    await press("n", "l");
    expect([app.shown, rows(), states("b")]).toEqual([{ group: "b", number: 2 }, "a5l b2l", "ul"]);
    await press("l");
    expect(rows()).toBe("a5l b2u");
  });

  it("is not read if it did not come", async () => {
    const { press, rows, api } = await site("#/search?subject=helmet", { article: async () => { throw offline(); } });
    await press("SPACE", "SPACE", "n");
    expect([rows(), api.marks.mock.calls.length]).toEqual(["a5u b2u a1u", 0]);
  });

  it("that is gone says so and marks nothing", async () => {
    const { app, press, rows } = await site("#/search?subject=helmet", { article: async () => { throw refusal("not_found", 404); } });
    await press("SPACE");
    expect([app.screen, app.slot(app.shown!)?.status, rows()]).toEqual(["article", "gone", "a5u b2u a1u"]);
  });

  it("opens after a reload, and back leads to the search", async () => {
    const { app, press, address, rows } = await site("#/search?subject=helmet&article=b%2F2");
    expect([app.shown, rows()]).toEqual([{ group: "b", number: 2 }, "a5u b2r a1u"]);
    await press("=");
    expect([address.hash, cursorOf(app)]).toEqual(["#/search?subject=helmet", "b/2"]);
  });

  it("can be answered, and an article that it answers looked at", async () => {
    const { app, press, address } = await site("#/search?subject=helmet");
    await press("SPACE", "F");
    expect([app.screen, app.state.writing?.answers]).toEqual(["write", "<answer@example.net>"]);
    app.closeWriting();
    await press("a");
    expect([app.shown, app.backText]).toEqual([{ messageId: "<question@example.net>" }, "Back to the article"]);
    await press("=");
    expect([app.shown, address.hash]).toEqual([{ group: "a", number: 5 }, "#/search?subject=helmet&article=a%2F5"]);
  });

  it("follows marks that are made in another of its groups, and in the menu", async () => {
    const { app, press, back, rows } = await site("#/search?subject=helmet", { search: pagesOf([[hit("b", 1, "unread", [{ group: "a", number: 1 }])]]) });
    app.go({ screen: "group", group: "a" });
    await settled();
    await press("L", "a");
    await back();
    expect(rows()).toBe("b1l");
  });

  it("is marked from the menu of its row, which leads to its group too", async () => {
    const { app, press, rows } = await site("#/search?subject=helmet");
    await press("ArrowDown", ",");
    expect(app.popupTitle).toBe("Helmet b2");
    expect(app.popupItems.map(({ label }) => label)).toEqual(["Read the article here", "Show the whole thread", "Mark as read", "Keep for later", "Go to b"]);
    app.popupItems[2]!.run();
    expect(rows()).toBe("a5u b2r a1u");
    await press(",");
    app.popupItems[4]!.run();
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
  });
});

describe("the whole thread", () => {
  const thread = async () => threadOf(["a", 5, "read"], ["b", 2, "unread"], ["a", 1, "unread"]);

  it("has read articles and other groups, and begins at the hit", async () => {
    const { app, press, address, states, api } = await site("#/search?subject=helmet", { thread });
    await press("ArrowDown", "t");
    expect([app.screen, address.hash, cursorOf(app), placeText(app)]).toEqual(["thread", "#/search?subject=helmet&thread=b%2F2", "b/2", "3 articles"]);
    expect(api.thread.mock.calls.map(([group, number]) => [group, number])).toEqual([["b", 2]]);
    await press("SPACE");
    expect([app.shown, app.backText, states("a"), states("b")]).toEqual([{ group: "b", number: 2 }, "Back to the thread", "uuuuu", "ur"]);
    await press("n");
    expect([app.shown, app.goText, states("a")]).toEqual([{ group: "a", number: 1 }, "Back to the thread", "ruuuu"]);
    await press("=");
    expect([app.screen, cursorOf(app)]).toEqual(["thread", "a/1"]);
    await press("=");
    expect([app.screen, cursorOf(app), address.below.length]).toEqual(["search", "b/2", 0]);
    expect(app.state.searching.results!.hits.map(({ state }) => state)).toEqual(["unread", "read", "read"]);
    expect([api.search.mock.calls.length, api.thread.mock.calls.length]).toEqual([1, 1]);
  });

  it("opens from the article, and back leads to the hits", async () => {
    const { app, press, back } = await site("#/search?subject=helmet", { thread });
    await press("SPACE", "t");
    expect([app.screen, cursorOf(app)]).toEqual(["thread", "a/5"]);
    await back();
    expect([app.screen, cursorOf(app)]).toEqual(["search", "a/5"]);
  });

  it("survives a reload, also with an article open", async () => {
    const { app, press } = await site("#/search?subject=helmet&thread=b%2F2&article=a%2F1", { thread });
    expect([app.shown, placeText(app)]).toEqual([{ group: "a", number: 1 }, "article 3 of 3"]);
    await press("=");
    expect([app.screen, cursorOf(app)]).toEqual(["thread", "a/1"]);
    await press("=");
    expect(app.screen).toBe("search");
  });

  it("says why it did not come, and is asked for again", async () => {
    let fails = true;
    const { app, press } = await site("#/search?subject=helmet&thread=b%2F2", { thread: () => (fails ? Promise.reject(refusal("not_found", 404)) : thread()) });
    expect([app.state.searching.thread!.problem?.text, app.goText]).toEqual([texts.articleGone, "Try again"]);
    fails = false;
    await press("SPACE");
    expect(app.state.searching.thread!.thread!.articles.length).toBe(3);
  });

  it("is given up for another one", async () => {
    const { app, api, press } = await site("#/search?subject=helmet", { thread: () => new Promise(() => undefined) });
    await press("t", "=", "ArrowDown", "t");
    expect(api.thread.mock.calls.map(([, , signal]) => signal!.aborted)).toEqual([true, false]);
    expect(app.state.searching.thread!.of).toEqual({ group: "b", number: 2 });
  });

  it("is not there for an article of a menu, and the app says so", async () => {
    const { app, press } = await site("#/group/a");
    await press("ArrowRight", "t");
    expect([app.screen, app.state.message?.text]).toEqual(["article", texts.threadOfHit]);
  });
});

it("S on an article of a group that the reader does not have names that group, and Escape leads back", async () => {
  const { app, press, address } = await site("#/search?subject=helmet");
  app.unsubscribe("a");
  await press("SPACE");
  const { hash } = address;
  await press("S");
  expect([app.screen, app.state.filter]).toEqual(["all", "a"]);
  await press("S");
  expect(app.state.filter).toBe("a");
  await press("Escape");
  expect([app.screen, app.shown, address.hash]).toEqual(["article", { group: "a", number: 5 }, hash]);
  app.go({ screen: "groups" });
  await press("S");
  expect(app.state.filter).toBe("");
});

it("/ on an article that was found leads to the fields of its search", async () => {
  const { app, press } = await site("#/search?subject=helmet");
  await press("SPACE", "/");
  expect([app.screen, app.state.searching.form.subject, app.state.searching.typing]).toEqual(["search", "helmet", true]);
});

it("Escape and the arrow down lead from the fields to the rows, and Enter is left to the form", async () => {
  const { app, press } = await site("#/search?subject=helmet");
  await press("/");
  expect(app.press(key("Enter"), "filter")).toBe(false);
  expect(app.press(key("ArrowDown"), "filter")).toBe(true);
  expect([app.state.searching.typing, cursorOf(app)]).toEqual([false, "a/5"]);
  const empty = await site("#/search");
  empty.app.press(key("Escape"), "filter");
  expect(empty.app.state.place).toEqual({ screen: "groups" });
});
