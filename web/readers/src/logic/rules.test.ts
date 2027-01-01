import { afterEach, describe, expect, it } from "vitest";
import type { Api, Article, Rule } from "./api";
import { draftOf, requestOf } from "./rules";
import { fakeSite, key, offline, refusal, settled, testApp } from "./testing";
import { hiddenThreads, pageNumber, rowsOf } from "./visit";

const anna = { messageId: "<x@example.net>", groups: [], answers: null, headers: [{ name: "From", value: "Baker, Anna <Anna@example.net>" }], parts: [] } as unknown as Article;

let fit = 9;
afterEach(() => void (fit = 9));

async function site(hash = "#/group/a", sizes: readonly number[] = [1, 3, 1], api: Partial<Api> = {}, gonn = fakeSite({ a: sizes, b: [1, 1] })) {
  const test = testApp({ ...gonn.site, article: async () => anna, ...api }, hash);
  await test.app.start();
  await settled();
  test.app.measure(fit);
  const press = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(name === "UNDO" ? key("z", { ctrl: true }) : key(name === "SPACE" ? " " : name), "page");
      await settled();
      test.app.measure(fit);
    }
  };
  const make = async (changes: Parameters<typeof test.app.changeDraft>[0] = {}) => {
    test.app.changeDraft(changes);
    await test.app.makeRule();
    await settled();
  };
  const states = (group: string) => [...gonn.states.get(group)!.values()].map((state) => state[0]).join("");
  /** The rows: + chosen, * chosen by a rule, - hidden. */
  const rows = () => rowsOf(test.app.state.visit!).map((row) => `${row.source.subject}${row.hidden ? "-" : row.chosen === "none" ? "" : row.byRule ? "*" : "+"}`).join(" ");
  return { ...test, gonn, press, make, states, rows, rules: () => gonn.site.rules!(), sent: () => test.api.marks.mock.calls.map(([marks]) => marks) };
}

describe("the dialogue", () => {
  it("hides the thread in this group for 30 days, if nothing else is said", async () => {
    const { app, press, make, rules } = await site();
    await press("ArrowDown", "K");
    expect(app.state.dialog).toBe("rule");
    const before = Date.now();
    await make();
    expect(app.state.dialog).toBeUndefined();
    const [rule] = await rules();
    expect(rule).toMatchObject({ effect: "hide", field: "thread", value: "<t2@example.net>", groups: "a" });
    const days = (Date.parse(rule!.expires!) - before) / 86_400_000;
    expect(days).toBeGreaterThan(29.9);
    expect(days).toBeLessThan(30.1);
    expect(rule!.expires).toMatch(/:\d\dZ$/);
  });

  it("takes every other choice, and the address of an author from the article", async () => {
    const { press, make, rules } = await site();
    await press("K");
    await make({ effect: "select", field: "author", where: "all", days: null });
    expect(await rules()).toEqual([{ id: 1, effect: "select", field: "author", value: "Anna@example.net", groups: "*", expires: null }]);
  });

  it("stays open with the reason, and a second try makes one rule that undo deletes", async () => {
    const { app, press, make, rules, gonn, api } = await site();
    await press("K");
    api.addRule.mockImplementationOnce(async (rule) => {
      await gonn.site.addRule!(rule);
      throw offline();
    });
    await make();
    expect([app.state.dialog, app.state.draft?.busy]).toEqual(["rule", false]);
    expect(app.state.draft?.error).toContain("No connection");
    await make();
    expect([app.state.dialog, (await rules()).length]).toEqual([undefined, 1]);
    await press("UNDO");
    expect(await rules()).toEqual([]);
  });

  it("says gonn's reason", async () => {
    const { app, press, make } = await site("#/group/a", [1], { addRule: () => Promise.reject(refusal("too_many_rules", 409)) });
    await press("K");
    await make();
    expect(app.state.draft?.error).toBe("Text of too_many_rules.");
  });

  it("without the article it cannot name the author", async () => {
    const { app, press, make, rules } = await site("#/group/a", [1], { article: () => Promise.reject(offline()) });
    await press("K");
    await make({ field: "author" });
    expect([app.state.dialog, app.state.draft!.error !== "", await rules()]).toEqual(["rule", true, []]);
  });

  it("makes a request of gonn's example", () => {
    const draft = { ...draftOf({ group: "local.talk", root: "<tea@example.net>", subject: "Tea", from: "Anna" }), effect: "select" as const, days: null };
    expect(requestOf(draft, "", 0)).toEqual({ effect: "select", field: "thread", value: "<tea@example.net>", groups: "local.talk", expires: null });
    expect(requestOf({ ...draft, days: 1 }, "", 0).expires).toBe("1970-01-02T00:00:00Z");
  });
});

describe("the menu after a rule", () => {
  it("shows the hidden thread at its place, and not on later pages", async () => {
    fit = 4;
    const { app, press, make, rows } = await site("#/group/a", [1, 1, 1, 1, 1, 1]);
    expect(pageNumber(app.state.visit!)).toEqual({ page: 1, pages: 2 });
    await press("ArrowDown", "K");
    await make({ field: "author" });
    expect(rows()).toBe("T1- T2- T3- T4-");
    expect(hiddenThreads(app.state.visit!)).toBe(6);
    expect(pageNumber(app.state.visit!)).toEqual({ page: 1, pages: 1 });
    expect(app.state.message).toMatchObject({ text: "6 threads hidden", undo: true });
    await press("UNDO");
    expect(rows()).toBe("T1 T2 T3 T4");
    expect(pageNumber(app.state.visit!).pages).toBe(2);
  });

  it("selects at once what the rule selects", async () => {
    const { app, press, make, rows, states } = await site();
    await press("ArrowDown", "K");
    await make({ effect: "select" });
    expect(rows()).toBe("T1 T2* T3");
    expect(rowsOf(app.state.visit!)[1]!.why).toEqual({ rule: 1 });
    expect(app.ruleText(1)).toContain("T2");
    await press("SPACE");
    expect([app.screen, app.state.visit!.reading!.queue]).toEqual(["article", [2, 3, 4]]);
    await press("SPACE", "SPACE", "SPACE");
    expect([app.state.place, states("a")]).toEqual([{ screen: "group", group: "b" }, "rrrrr"]);
  });

  it("releases what the reader had selected of the thread, and undo selects it again", async () => {
    const { press, make, rows, states } = await site();
    await press("b", "c", "ArrowUp", "K");
    await make();
    expect([rows(), states("a")]).toEqual(["T1 T2- T3+", "uuuus"]);
    await press("UNDO");
    expect([rows(), states("a")]).toEqual(["T1 T2+ T3+", "ussss"]);
  });

  it("a hidden thread can be selected, and is read with the end of the group otherwise", async () => {
    const { press, make, rows, states } = await site();
    await press("K");
    await make();
    await press("ArrowDown", "K");
    await make();
    await press("a");
    expect(rows()).toBe("T1+ T2- T3");
    await press("SPACE", "SPACE");
    expect(states("a")).toBe("rrrrr");
    await press("UNDO", "UNDO");
    expect(states("a")).toBe("suuuu");
  });

  it("tells if another rule selects the thread", async () => {
    const { app, press, make, rows } = await site();
    await press("K");
    await make({ effect: "select" });
    await press("K");
    await make();
    expect(rows()).toBe("T1* T2 T3");
    expect(app.state.message?.text).toContain("Nothing here is hidden");
  });

  it("does not follow if the reader has left meanwhile", async () => {
    const { app, press, api, gonn } = await site();
    let answer: () => void = () => undefined;
    await press("K");
    api.menu.mockImplementationOnce((group, options) => new Promise((resolve) => (answer = () => resolve(gonn.site.menu!(group, options)))));
    void app.makeRule();
    await settled();
    app.go({ screen: "group", group: "b" });
    await settled();
    answer();
    await settled();
    expect(app.state.visit?.menu.group).toBe("b");
    expect(rowsOf(app.state.visit!).some(({ hidden }) => hidden)).toBe(false);
  });
});

describe("a rule made while reading", () => {
  it("leaves out the rest of the thread", async () => {
    const { app, press, make, states } = await site();
    await press("b", "c", "SPACE", "K");
    await make();
    expect(app.shown).toEqual({ group: "a", number: 2 });
    await press("SPACE");
    expect([app.shown, states("a")]).toEqual([{ group: "a", number: 5 }, "uruus"]);
  });

  it("adds what it selects", async () => {
    const { app, press, make } = await site();
    await press("b", "SPACE", "K");
    await make({ effect: "select", field: "author" });
    expect(app.state.visit!.reading!.queue).toEqual([2, 3, 4, 1, 5]);
  });
});

describe("a rule about an article of a list", () => {
  const answer = { ...anna, headers: [...anna.headers, { name: "Subject", value: "Re: Tea" }, { name: "References", value: "<tea@example.net> <y@example.net>" }] } as Article;
  const kept = { articles: [{ group: "b", number: 2, subject: "Re: Tea", from: "Anna", date: "2026-12-16T11:00:00Z" }], more: false };
  const hit = { ...kept.articles[0]!, groups: [{ group: "b", number: 2 }], messageId: "<x@example.net>", lines: 1, state: "unread" as const };
  const lists: Partial<Api> = {
    article: async () => answer, later: async () => kept, search: async () => ({ hits: [hit], next: null }),
    thread: async () => ({ thread: { root: "<tea@example.net>", subject: "Tea", articles: [{ ...hit, depth: 1 }] }, more: false }),
  };

  for (const [name, hash] of [["kept for later", "#/later"], ["that was found", "#/search?subject=tea"], ["of a whole thread", "#/search?subject=tea&thread=b%2F2"]] as const) {
    it(`${name} names the thread by its beginning, by key and from the menu of the row`, async () => {
      const { app, press, make, rules } = await site(hash, [1], lists);
      expect(app.screen).not.toBe("groups");
      await press(",");
      app.popupItems.find(({ label }) => label === "Make a rule")!.run();
      await settled();
      expect(app.state.draft).toMatchObject({ group: "b", root: "<tea@example.net>", subject: "Re: Tea" });
      app.closeDialog();
      await press("K");
      await make({ days: null });
      expect(await rules()).toEqual([{ id: 1, effect: "hide", field: "thread", value: "<tea@example.net>", groups: "b", expires: null }]);
    });
  }

  it("says so if the article does not come", async () => {
    const { app, press } = await site("#/later", [1], { ...lists, article: () => Promise.reject(offline()) });
    await press("K");
    expect([app.state.dialog, app.state.message?.text]).toEqual([undefined, "The article could not be loaded, so nothing is known to make a rule of."]);
  });

  it("does not open when the reader has gone on meanwhile", async () => {
    let arrive = () => undefined as void;
    const { app, press } = await site("#/later", [1], { ...lists, article: () => new Promise((resolve) => (arrive = () => resolve(answer))) });
    await press("K");
    app.go({ screen: "groups" });
    arrive();
    await settled();
    expect(app.state.dialog).toBeUndefined();
  });
});

describe("a visit with rules", () => {
  const rules: Omit<Rule, "id">[] = [
    { effect: "select", field: "subject", value: "T2", groups: "*", expires: null },
    { effect: "hide", field: "subject", value: "T3", groups: "a", expires: null },
  ];
  const ruled = async (gonn = fakeSite({ a: [1, 3, 1], b: [1] })) => {
    for (const rule of rules) {
      await gonn.site.addRule!(rule);
    }
    return site("#/group/a", [], {}, gonn);
  };

  it("with only Space reads the selected thread and nothing else", async () => {
    const { app, press, rows, states } = await ruled();
    expect(rows()).toBe("T1 T2*");
    const read: unknown[] = [];
    await press("SPACE");
    while (app.state.place.screen === "group" && app.state.place.group === "a") {
      read.push(app.shown);
      await press("SPACE");
    }
    expect(read).toEqual([2, 3, 4].map((number) => ({ group: "a", number })));
    expect(states("a")).toBe("rrrrr");
  });

  it("shows what is hidden on request, with its rule, and keeps what was chosen", async () => {
    const { app, press, rows } = await ruled();
    await press("a", "b");
    expect(rows()).toBe("T1+ T2");
    expect(hiddenThreads(app.state.visit!)).toBe(1);
    await press("H");
    expect(rows()).toBe("T1+ T2 T3-");
    expect(app.ruleText(rowsOf(app.state.visit!)[2]!.why!.rule!)).toBe("Hides the subject “T3” in a");
    await press("H");
    expect(rows()).toBe("T1+ T2");
  });

  it("shows a hidden answer in a thread that is not hidden itself", async () => {
    const gonn = fakeSite({ a: [2] });
    gonn.states.get("a")!.set(1, "later");
    await gonn.site.addRule!({ effect: "hide", field: "subject", value: "T1", groups: "*", expires: null });
    const { app, press } = await site("#/group/a", [], {}, gonn);
    await press("H", "ArrowRight");
    expect(rowsOf(app.state.visit!).map(({ hidden }) => hidden)).toEqual([false, false, true]);
  });

  it("does not call read what a rule hid that is gone by then", async () => {
    const { app, press, states } = await ruled();
    app.editRule((await app.mine.api.rules())[1]!);
    await app.deleteRule();
    await settled();
    expect(hiddenThreads(app.state.visit!)).toBe(0);
    await press("SPACE", "SPACE", "SPACE", "SPACE");
    expect(states("a")).toBe("rrrru");
  });
});

describe("the list of rules", () => {
  const listed = async () => {
    const test = await site();
    await test.press("K");
    await test.make({ field: "subject", days: null });
    test.app.go({ screen: "rules" });
    await settled();
    return test;
  };

  it("changes a rule, and undo changes it back", async () => {
    const { app, make, press, rules, address } = await listed();
    expect([address.hash, app.state.rules?.length]).toEqual(["#/rules", 1]);
    app.editRule(app.state.rules![0]!);
    expect(app.state.draft).toMatchObject({ effect: "hide", where: "other", groups: "a", days: "keep" });
    await make({ effect: "select", where: "all" });
    expect(await rules()).toEqual([{ id: 1, effect: "select", field: "subject", value: "T1", groups: "*", expires: null }]);
    expect(app.state.rules).toEqual(await rules());
    await press("UNDO");
    expect(await rules()).toMatchObject([{ effect: "hide", groups: "a" }]);
    expect([app.screen, app.state.rules]).toEqual(["rules", await rules()]);
  });

  it("deletes a rule, and undo makes it again", async () => {
    const { app, press, rules } = await listed();
    app.editRule(app.state.rules![0]!);
    await app.deleteRule();
    expect([await rules(), app.state.rules]).toEqual([[], []]);
    await press("UNDO");
    expect(await rules()).toMatchObject([{ effect: "hide", field: "subject", value: "T1", groups: "a", expires: null }]);
    expect(app.state.rules).toEqual(await rules());
  });

  it("makes a rule of an address or a subject that the reader types, and undo deletes it", async () => {
    const { app, press, make, rules } = await site("#/rules");
    await press("K");
    await make({ typed: " Max Loud <Loud@example.com> ", days: null });
    await press("K");
    await make({ field: "subject", typed: " Make money fast ", effect: "select", where: "other", groups: "a", days: null });
    expect(await rules()).toEqual([
      { id: 1, effect: "hide", field: "author", value: "Loud@example.com", groups: "*", expires: null },
      { id: 2, effect: "select", field: "subject", value: "Make money fast", groups: "a", expires: null },
    ]);
    expect(app.state.cursor).toBe("2");
    await press("UNDO");
    expect((await rules()).map(({ id }) => id)).toEqual([1]);
  });

  it("asks for what is missing in a typed rule", async () => {
    const { app, press, make, rules } = await site("#/rules");
    await press("K");
    await make({ typed: "Max Loud" });
    expect(app.state.draft?.error).toBe("Enter the whole address of the author, such as loud@example.com.");
    await make({ field: "subject", typed: " " });
    expect(app.state.draft?.error).toBe("Enter the subject.");
    expect(await rules()).toEqual([]);
  });

  it("opens from the menu, and leads back to it with what was selected, as the rules are now", async () => {
    const { app, press, make, rows, api } = await site();
    await press("a", "E");
    expect(app.screen).toBe("rules");
    await press("K");
    await make({ field: "subject", typed: "T2" });
    await press("Escape");
    expect([app.screen, rows(), hiddenThreads(app.state.visit!)]).toEqual(["menu", "T1+ T2- T3", 1]);
    const menus = api.menu.mock.calls.length;
    await press("E", "Escape");
    expect([rows(), api.menu.mock.calls.length]).toEqual(["T1+ T2- T3", menus]);
  });

  it("opens from an article, and leads back to the same one", async () => {
    const { app, press } = await site();
    await press("b", "SPACE", "n");
    const { shown } = app;
    await press("E", "=");
    expect([app.screen, app.shown]).toEqual(["article", shown]);
  });

  it("an undo without a connection can be tried again", async () => {
    const { app, press, rules, api } = await listed();
    app.editRule(app.state.rules![0]!);
    await app.deleteRule();
    api.addRule.mockRejectedValueOnce(offline());
    await press("UNDO");
    expect(app.state.message?.text).toContain("not taken back");
    await press("UNDO");
    expect((await rules()).length).toBe(1);
  });

  it("is not there for the next user", async () => {
    const { app, api } = await listed();
    app.editRule(app.state.rules![0]!);
    app.closeDialog();
    await app.logout();
    api.login.mockResolvedValueOnce({ username: "bob", postIdentity: null, motd: null });
    await app.login("bob", "x");
    await settled();
    expect([app.state.rules, app.state.draft]).toEqual([undefined, undefined]);
  });

  it("names a thread by the subject of its first article", async () => {
    const test = await site("#/rules", [1], { rules: async () => [{ id: 4, effect: "select", field: "thread", value: "<tea@example.net>", groups: "a", expires: null }],
      articleById: async () => ({ ...anna, headers: [{ name: "Subject", value: "Tea" }] }) });
    await settled();
    expect(test.app.ruleText(4)).toBe("Selects the thread “Tea” in a");
  });
});

describe("H while something happens", () => {
  /** Hides T1, and holds the answer to H back. */
  async function held(again = false) {
    const test = await site("#/group/a", [1, 3, 1, 1]);
    await test.press("K");
    await test.make();
    if (again) {
      test.app.go({ screen: "group", group: "b" });
      test.app.go({ screen: "group", group: "a" });
      await settled();
      test.app.measure(fit);
    }
    const menu = test.api.menu.getMockImplementation()!;
    let answer = () => undefined as void;
    test.api.menu.mockImplementationOnce((group, options) => {
      const now = menu(group, options); // As it was when gonn was asked.
      return new Promise((resolve) => (answer = () => resolve(now)));
    });
    return { ...test, answer: async () => { answer(); await settled(); } };
  }

  it("keeps what was chosen, kept and read before the answer", async () => {
    const { app, press, rows, answer, states } = await held();
    await press("H", "b", "L", "c");
    app.markRow(3, "read");
    await settled();
    await answer();
    expect([app.state.visit!.showHidden, rows()]).toEqual([true, "T1- T2+ T3 T4"]);
    expect([app.state.visit!.marks.get(5), app.state.visit!.marks.get(6)]).toEqual(["later", "read"]);
    await press("X", "SPACE");
    expect(states("a")).toBe("ursslr"); // The first of T2 is on the screen.
  });

  it("does not switch while marks of the group wait", async () => {
    const { app, api, press, rows, make } = await site("#/group/a", [1, 1, 1]);
    await press("K");
    await make();
    api.marks.mockRejectedValue(offline());
    await press("b", "H");
    await press("H");
    expect([app.state.visit!.showHidden, rows()]).toEqual([false, "T1- T2+ T3"]);
    expect(app.state.message?.text).toContain("sent again");
  });

  it("is refused in a search", async () => {
    const { app, press, make } = await site();
    await press("K");
    await make();
    await press("T");
    app.find("t2");
    app.seeFound();
    await press("H");
    expect([app.state.visit!.found?.query, app.state.visit!.showHidden, app.state.message?.text]).toEqual(["t2", false, expect.stringContaining("End the search")]);
  });

  it("does not end a search that began before the answer", async () => {
    const { app, press, answer } = await held();
    await press("H", "T");
    app.find("t2");
    await answer();
    expect(app.state.visit!.found?.query).toBe("t2");
  });

  it("leaves the menu of a row with its thread", async () => {
    const { app, press, answer } = await held(true); // T1 is left out now.
    await press("H");
    app.openPopup({ kind: "row", at: 0 });
    expect(app.popupTitle).toBe("T2");
    await answer();
    expect(rowsOf(app.state.visit!)[0]!.source.subject).toBe("T1");
    expect(app.popupTitle).toBe("T2");
    app.popupItems.find(({ label }) => label === "Mark as read")!.run();
    await settled();
    expect([2, 3, 4].map((number) => app.state.visit!.marks.get(number))).toEqual(["read", "read", "read"]);
  });
});

describe("an undo that gonn refuses", () => {
  const past = "2020-01-01T00:00:00Z";

  it("for good is told and dropped, and the one before it works", async () => {
    const { app, api, press, make, states } = await site();
    await press("L", "b");
    await press("K");
    await make();
    const [rule] = await api.rules();
    await app.deleteRule(rule);
    await settled();
    api.addRule.mockRejectedValue(refusal("too_many_rules", 409));
    await press("UNDO");
    expect(app.state.message?.text).toBe("The rule was not taken back. Text of too_many_rules.");
    await press("UNDO", "UNDO");
    expect(states("a")).toBe("uuuuu");
  });

  it("is not offered for a rule that had ended", async () => {
    const { app, press } = await site("#/rules", [1], { rules: async () => [{ id: 4, effect: "hide", field: "subject", value: "T1", groups: "*", expires: past }], deleteRule: async () => undefined });
    await app.deleteRule(app.state.rules![0]);
    await settled();
    expect(app.state.message).toMatchObject({ undo: false });
    await press("UNDO");
    expect(app.state.message?.text).toBe("There is nothing to take back.");
  });
});

it("a rule made before the list has arrived does not count an older one as new", async () => {
  const { app, api, press, rules, gonn } = await site();
  const old = await gonn.site.addRule!({ effect: "hide", field: "thread", value: "<t1@example.net>", groups: "a", expires: null });
  let arrive = () => undefined as void;
  api.rules.mockImplementationOnce(() => new Promise((resolve) => (arrive = () => resolve([old]))));
  await press("K");
  const made = app.makeRule();
  await settled();
  arrive();
  await made;
  await settled();
  await press("UNDO");
  expect(await rules()).toEqual([old]);
});
