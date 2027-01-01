import { describe, expect, it } from "vitest";
import example from "../../../../internal/readerapi/testdata/article.json";
import type { Api, Article, Part } from "./api";
import { fakeSite, key, offline, refusal, settled, testApp } from "./testing";
import { texts } from "./texts";

/** Group a with T1 (1, 2, 3), T2 (4), T3 (5, 6), and what is chosen of it, read with Space. */
async function reading(labels: string, api: Partial<Api> = {}, before: number[] = []) {
  const gonn = fakeSite({ a: [3, 1, 2], b: [1] });
  before.forEach((number) => gonn.states.get("a")!.set(number, "read"));
  const test = testApp({ ...gonn.site, ...api }, "#/group/a");
  await test.app.start();
  await settled();
  test.app.measure(20);
  const press = async (keys: string) => {
    for (const name of keys.split(" ")) {
      test.app.press(key(name === "SPACE" ? " " : name), "page");
      await settled();
    }
  };
  await press(`${labels} SPACE`);
  const at = () => (test.app.shown && "number" in test.app.shown ? test.app.shown.number : test.app.shown ? "other" : test.app.screen);
  return { ...test, ...gonn, press, at, state: (number: number) => gonn.states.get("a")!.get(number) };
}

describe("the keys while reading", () => {
  it("n and p go to the next and previous article", async () => {
    const { press, at, state } = await reading("a b");
    await press("n");
    expect([at(), state(1), state(2)]).toEqual([2, "read", "selected"]);
    await press("p p");
    expect(at()).toBe(1);
    await press("n n n n");
    expect(at()).toBe("menu"); // Of group b.
    expect([state(4), state(5)]).toEqual(["read", "read"]);
  });

  it("k skips the rest of the thread and marks it read", async () => {
    const { press, at, state } = await reading("a b");
    await press("k");
    expect([at(), state(1), state(2), state(3), state(4)]).toEqual([4, "read", "read", "read", "selected"]);
  });

  it("* adds the rest of the thread", async () => {
    const { app, press, at, state } = await reading("( c d b");
    expect(at()).toBe(4);
    await press("n");
    expect(at()).toBe(5);
    await press("*");
    expect(app.state.message?.text).toBe("1 article added");
    await press("n");
    expect([at(), state(6)]).toEqual([6, "selected"]);
    await press("*");
    expect(app.state.message?.text).toBe(texts.added(0));
  });

  it("= and Escape lead back to the menu, with the rest still selected", async () => {
    for (const name of ["=", "Escape"]) {
      const { app, press, at, state } = await reading("a b");
      await press(`n ${name}`);
      expect([at(), state(1), state(2)]).toEqual(["menu", "read", "selected"]);
      expect(app.goText).toBe("Read 2 threads");
      await press("SPACE");
      expect(at()).toBe(2);
    }
  });

  it("scroll without going on", async () => {
    const { app, page, press, at } = await reading("a");
    page.below = 2;
    await press("PageDown PageDown PageDown");
    expect([page.below, at()]).toEqual([0, 1]);
    app.press(key(" ", { shift: true }), "page");
    expect(page.below).toBe(1);
    await press("ArrowDown Enter ArrowUp");
    expect(page.line.mock.calls).toEqual([[1], [1], [-1]]);
  });

  it("q opens and folds long quotations", async () => {
    const long: Part = { kind: "quote", level: 2, text: Array(20).fill("x").join("\n") };
    const { app, press } = await reading("a", { article: async () => ({ ...example, parts: [long, { kind: "text", text: "x" }, long] }) as unknown as Article });
    await press("q");
    expect([...app.state.openQuotes]).toEqual([0, 2]);
    app.toggleQuote(0);
    expect([...app.state.openQuotes]).toEqual([2]);
    await press("n");
    expect(app.state.openQuotes.size).toBe(0);
  });

  it("v opens the source", async () => {
    const { open, press } = await reading("a");
    await press("v");
    expect(open).toHaveBeenCalledWith("/readers/api/v1/groups/a/articles/1/source");
  });
});

describe("an article that is gone", () => {
  const gone = (...numbers: number[]): Partial<Api> => ({
    article: async (_, number) => {
      if (numbers.includes(number)) {
        throw refusal("not_found", 404);
      }
      return example as unknown as Article;
    },
  });

  it("is skipped with a note, forwards and back", async () => {
    const { app, press, at, state } = await reading("a b", gone(2, 3));
    await press("n");
    expect([at(), state(2), state(3)]).toEqual([4, "read", "read"]);
    expect(app.state.message?.text).toBe(texts.skippedGone(2));
    await press("p");
    expect(at()).toBe(1);
  });

  it("at the end leads on to the next group", async () => {
    const { app, press } = await reading("b", gone(4));
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    await press("SPACE");
    expect(app.state.place.screen).toBe("groups");
  });
});

describe("an article that did not load", () => {
  it("is not passed by Space, which tries again, and stays unread after n", async () => {
    const { app, api, press, at, state } = await reading("a", { article: async () => { throw offline(); } });
    expect(app.slot(app.shown!)?.status).toBe("failed");
    const asked = () => api.article.mock.calls.filter(([, number]) => number === 1).length;
    const before = asked();
    await press("SPACE");
    expect([at(), asked() > before]).toEqual([1, true]);
    api.article.mockImplementation(async (_, number) => {
      if (number === 2) {
        throw offline();
      }
      return example as unknown as Article;
    });
    await press("SPACE");
    expect([at(), app.slot(app.shown!)?.status]).toEqual([1, "ready"]);
    await press("n n");
    expect([at(), state(1), state(2)]).toEqual([3, "read", "selected"]);
  });

  it("is not passed by Space while it loads", async () => {
    const { press, at } = await reading("a", { article: () => new Promise(() => undefined) });
    await press("SPACE SPACE");
    expect(at()).toBe(1);
  });
});

describe("articles on the way", () => {
  it("a shows what the article answers, and = leads back", async () => {
    const { app, api, press, at, state } = await reading("a");
    await press("a");
    // The example answers an article that is not in this group.
    expect(at()).toBe("other");
    expect(api.articleById).toHaveBeenCalledWith("<question@example.net>", undefined);
    expect(app.goText).toBe("Back to the article");
    await press("SPACE");
    expect([at(), state(1)]).toEqual([1, "unread"]); // The selection waits for a moment.
  });

  it("o shows the whole thread with what is read, unread and on the screen, and closes it", async () => {
    const { app, press, at } = await reading("a", {}, [1]);
    await press("n");
    expect(at()).toBe(3);
    await press("o");
    expect(app.state.tree?.at).toBe(3);
    expect(app.state.tree?.articles.map(({ number, depth, state }) => [number, depth, state])).toEqual([[1, 0, "read"], [2, 1, "read"], [3, 2, "selected"]]);
    await press("o");
    expect(app.state.tree).toBeUndefined();
  });

  describe("the tree", () => {
    const open = async (...args: Parameters<typeof reading>) => {
      const shown = await reading(...args);
      await shown.press("o");
      const { app } = shown;
      const tree = () => app.state.tree && [app.state.tree.at, ...app.state.tree.articles.map(({ number, state }) => `${number} ${state}`)];
      const pick = async (number: number) => { app.readInTree(number); await settled(); };
      return { ...shown, tree, pick };
    };

    it("stays open when another article is chosen in it, which is read then, and until o closes it", async () => {
      const { app, press, at, state, tree, pick } = await open("a");
      await pick(3);
      expect([at(), state(3), tree()]).toEqual([3, "read", [3, "1 selected", "2 selected", "3 read"]]);
      await press("=");
      expect([at(), tree()?.[0]]).toEqual([1, 1]);
      await press("o");
      expect(app.state.tree).toBeUndefined();
      await press("n");
      expect(app.state.tree).toBeUndefined();
    });

    it("leads back in one step to the article before all that were chosen in it", async () => {
      const { app, press, at, pick } = await open("a");
      await pick(2);
      await pick(3);
      await pick(2);
      await press("SPACE");
      expect(at()).toBe(1);
      await pick(3);
      await pick(1);
      expect([at(), app.state.peeks]).toEqual([1, []]);
    });

    it("takes an article that was read in it out of those to come, and undo brings it back", async () => {
      const { app, press, at, state, pick } = await open("a");
      await pick(2);
      await press("= n");
      expect(at()).toBe(3);
      app.undo();
      app.undo();
      await settled();
      expect([at(), state(2)]).toEqual([1, "selected"]);
      await press("n");
      expect(at()).toBe(2);
    });

    it("marks nothing if the article does not load, until it does", async () => {
      let broken = true;
      const { app, state, pick } = await open("a", { article: async (_, number) => { if (broken && number === 3) { throw offline(); } return example as unknown as Article; } });
      await pick(3);
      expect(state(3)).toBe("selected");
      broken = false;
      await app.showArticle();
      await settled();
      expect(state(3)).toBe("read");
    });

    it("leaves what is kept for later as it is", async () => {
      const { app, press, state, pick } = await open("a");
      await press("l");
      await pick(1);
      expect([state(1), app.state.tree?.at]).toEqual(["later", 1]);
    });

    it("goes on to the next article and the next thread, and asks gonn for it once", async () => {
      const { api, press, tree } = await open("a b");
      const asked = api.menu.mock.calls.length;
      await press("n");
      expect(tree()).toEqual([2, "1 read", "2 selected", "3 selected"]);
      await press("n n");
      expect(tree()).toEqual([4, "4 selected"]);
      expect(api.menu.mock.calls.length).toBe(asked);
    });
  });

  it("o says so if the thread has no other article", async () => {
    const { app, press } = await reading("b");
    await press("o");
    expect([app.state.tree, app.state.message?.text]).toEqual([undefined, "There are no other articles of this thread here."]);
  });

  it("o shows nothing if the reader went on before the answer came", async () => {
    const { app, api, press, at } = await reading("a");
    let answer = () => {};
    const menu = await api.menu("a", { all: true });
    api.menu.mockImplementation(() => new Promise((resolve) => { answer = () => resolve(menu); }));
    await press("o n");
    answer();
    await settled();
    expect([at(), app.state.tree]).toEqual([2, undefined]);
  });

  it("another character set is used for the group until it is left", async () => {
    const { app, api, press } = await reading("a");
    app.setCharset("koi8-r");
    await settled();
    expect(api.article).toHaveBeenCalledWith("a", 1, "koi8-r");
    await press("n");
    expect(api.article).toHaveBeenCalledWith("a", 2, "koi8-r");
    await press("N");
    expect(app.state.charset).toBe("");
  });
});
