import { describe, expect, it } from "vitest";
import { key, menuOf, offline, refusal, settled, testApp } from "./testing";
import { texts } from "./texts";
import { rowsOf } from "./visit";

async function inMenu(sizes: number[], rows = 4) {
  const test = testApp({ menu: async () => menuOf(sizes) }, "#/group/local.talk");
  await test.app.start();
  await settled();
  test.app.measure(rows);
  const press = (...keys: string[]) => keys.forEach((name) => test.app.press(key(name), "page"));
  return { ...test, press, page: () => rowsOf(test.app.state.visit!).map((row) => `${row.label}${row.chosen === "all" ? "+" : row.chosen === "some" ? "-" : ""}`).join(" ") };
}

describe("keys in the menu", () => {
  it("select by label, and release again", async () => {
    const { app, press, page } = await inMenu([1, 2, 1, 1, 1]);
    press("b", "d");
    expect(page()).toBe("a b+ c d+");
    press("b", "z");
    expect(page()).toBe("a b c d+");
    expect(app.state.visit?.cursor).toBe(1);
  });

  it("select with the cursor and the dot, which goes down one row", async () => {
    const { press, page } = await inMenu([1, 1, 1, 1]);
    press("ArrowDown", ".", ".");
    expect(page()).toBe("a b+ c+ d");
  });

  it("open a thread by its label or with the arrows, and close it", async () => {
    const { app, press, page } = await inMenu([1, 2, 1]);
    press("(", "b");
    expect(page()).toBe("a b c d");
    press("c");
    expect(page()).toBe("a b- c+ d");
    press(")");
    expect(page()).toBe("a b- c");
    press("(", "(");
    expect(page()).toBe("a b- c+ d");
    press("ArrowLeft", "ArrowRight");
    expect(page()).toBe("a b- c+ d");
    press("(");
    expect(app.state.awaiting).toBe("open");
    // A held key is not the label that follows.
    app.press(key("(", { repeat: true }), "page");
    app.press(key("(", { repeat: true }), "page");
    expect([app.state.awaiting, page()]).toEqual(["open", "a b- c+ d"]);
    press("Escape");
    expect(app.state.awaiting).toBeUndefined();
  });

  it("turn pages, and do nothing more while they are held", async () => {
    const { app, press } = await inMenu([1, 1, 1, 1, 1, 1, 1, 1, 1]);
    press(" ");
    app.press(key(" ", { repeat: true }), "page");
    app.press(key("a", { repeat: true }), "page");
    expect(app.state.visit?.starts).toHaveLength(2);
    expect(app.state.visit?.chosen.size).toBe(0);
    expect(app.state.announcement?.text).toBe("Page 2 of 3");
    press("PageDown");
    expect(app.state.visit?.seen.size).toBe(4);
    app.press(key(" ", { shift: true }), "page");
    expect(app.state.visit?.starts).toHaveLength(2);
  });

  it("show an article with the arrow, and lead back to the same row", async () => {
    const { app, press, api } = await inMenu([1, 1, 1]);
    press("ArrowDown", "ArrowRight");
    expect(app.screen).toBe("article");
    await settled();
    expect(api.article).toHaveBeenCalledWith("local.talk", 2, undefined);
    expect(app.slot(app.shown!)?.status).toBe("ready");
    press("Escape");
    expect(app.screen).toBe("menu");
    expect(app.state.visit).toMatchObject({ cursor: 1 });
  });
});

it("the page takes what fits before it is seen, and then keeps its rows", async () => {
  const { app, page } = await inMenu(Array(9).fill(1), 6);
  expect(page()).toBe("a b c d e f");
  app.measure(4);
  expect(page()).toBe("a b c d e f");
});

it("no row moves when articles arrive, or after a new login", async () => {
  const { app, api, press, page } = await inMenu([1, 1, 1]);
  press("b");
  api.menu.mockImplementation(async () => menuOf([3, 3, 3]));
  await app.login("alice", "secret");
  await settled();
  expect(page()).toBe("a b+ c");
});

it("a menu that does not come says why", async () => {
  for (const [error, text] of [[refusal("not_found", 404), texts.noSuchGroup("local.talk")], [offline(), texts.offline]] as const) {
    const { app, api } = testApp({ menu: async () => { throw error; } }, "#/group/local.talk");
    await app.start();
    await settled();
    expect(app.state.menuProblem).toBe(text);
    api.menu.mockImplementation(async () => menuOf([1]));
    await app.loadMenu("local.talk");
    expect(app.state).toMatchObject({ menuProblem: "", visit: { cursor: 0 } });
  }
});

it("a menu that comes too late for its group is dropped", async () => {
  let arrive = () => {};
  const { app, api } = testApp({}, "#/group/local.talk");
  api.menu.mockImplementationOnce((group) => new Promise((done) => { arrive = () => done(menuOf([1], group)); }));
  await app.start();
  app.go({ screen: "group", group: "local.other" });
  await settled();
  arrive();
  await settled();
  expect(app.state.visit?.menu.group).toBe("local.other");
});
