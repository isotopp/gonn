import { describe, expect, it } from "vitest";
import { fakeSite, key, settled, testApp } from "./testing";
import { rowsOf } from "./visit";

async function site(hash = "#/group/a") {
  const gonn = fakeSite({ a: [1, 3, 1], b: [1], c: [1] });
  const test = testApp(gonn.site, hash);
  await test.app.start();
  await settled();
  test.app.measure(9);
  const labels = () => test.app.popupItems.map(({ label }) => label);
  const choose = async (label: string) => {
    test.app.popupItems.find((item) => item.label === label)!.run();
    await settled();
  };
  return { ...test, labels, choose, sent: () => test.api.marks.mock.calls.map(([marks]) => marks), states: gonn.states };
}

describe("the menu of a row", () => {
  it("has what applies to the thread, and opens by key for the row of the cursor", async () => {
    const { app, labels, choose } = await site();
    app.press(key("ArrowDown"), "page");
    app.press(key(","), "page");
    expect([app.state.dialog, app.popupTitle]).toEqual(["popup", "T2"]);
    expect(labels().slice(0, 4)).toEqual(["Select", "Show its 3 articles", "Read the first article here", "Mark as read"]);
    await choose("Show its 3 articles");
    expect(app.state.dialog).toBeUndefined();
    app.openPopup({ kind: "row", at: 1 });
    expect(labels()).toContain("Hide its articles");
    await choose("Select");
    app.openPopup({ kind: "row", at: 1 });
    expect(labels()).toContain("Release");
  });

  it("marks the row as read, and back", async () => {
    const { app, choose, sent } = await site();
    app.openPopup({ kind: "row", at: 1 });
    await choose("Mark as read");
    expect(sent().at(-1)).toEqual({ group: "a", read: [[2, 4]] });
    expect(rowsOf(app.state.visit!).map(({ read }) => read)).toEqual([false, true, false]);
    expect(app.state.message).toMatchObject({ text: "3 articles marked read", undo: true });
    app.openPopup({ kind: "row", at: 1 });
    await choose("Mark as unread");
    expect(sent().at(-1)).toEqual({ group: "a", unread: [[2, 4]] });
    app.undo();
    app.undo();
    await settled();
    expect(app.state.groups?.groups[0]?.unread).toBe(5);
    expect(sent().at(-1)).toEqual({ group: "a", unread: [[2, 4]] });
  });

  it("is of an article in an open thread", async () => {
    const { app, labels, choose, sent } = await site();
    app.openRow(1, true);
    app.openPopup({ kind: "row", at: 3 });
    expect(app.popupTitle).toBe("Anna, T2");
    expect(labels().slice(0, 3)).toEqual(["Select", "Read the article here", "Mark as read"]);
    await choose("Mark as read");
    expect(sent().at(-1)).toEqual({ group: "a", read: [3] });
  });
});

it("the menu of a group moves it and unsubscribes", async () => {
  const { app, labels, choose } = await site("#/");
  const names = () => app.state.groups?.groups.map(({ name }) => name);
  app.openPopup({ kind: "group", name: "b" });
  expect(app.popupTitle).toBe("b");
  expect(labels()).toEqual(["Move up", "Move down", "Unsubscribe"]);
  await choose("Move up");
  expect(names()).toEqual(["b", "a", "c"]);
  app.openPopup({ kind: "group", name: "b" });
  expect(labels()).toEqual(["Move down", "Unsubscribe"]);
  await choose("Unsubscribe");
  expect(names()).toEqual(["a", "c"]);
});

it("a click beside the menu does nothing to the rows", async () => {
  const { app } = await site();
  app.openPopup({ kind: "row", at: 0 });
  expect(app.press(key("a"), "page")).toBe(false);
  app.closeDialog();
  expect(app.state.visit?.chosen.size).toBe(0);
  expect(app.popupItems).toEqual([]);
});
