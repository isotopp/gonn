import { describe, expect, it } from "vitest";
import { commandOf, commands, commandsOf, shortcutsOf, type ScreenName } from "./commands";
import { isSingle, keyName } from "./keys";
import { fakeSite, key, settled, testApp } from "./testing";
import { texts } from "./texts";

const press = (name: string, code: string, modifiers = "") =>
  key(name, { code, shift: modifiers.includes("S"), ctrl: modifiers.includes("C"), meta: modifiers.includes("M"), alt: modifiers.includes("A") });

// What browsers send: the key, its code, and S, C, M, A for Shift, Ctrl, Cmd, Alt.
describe("the keyboard", () => {
  const boards: Record<string, [name: string, code: string, modifiers: string, means: string | undefined][]> = {
    US: [
      ["a", "KeyA", "", "a"], ["N", "KeyN", "S", "N"], ["1", "Digit1", "", "1"], ["(", "Digit9", "S", "("], ["=", "Equal", "", "="],
      ["*", "Digit8", "S", "*"], ["?", "Slash", "S", "?"], [" ", "Space", "S", "Shift+Space"], ["z", "KeyZ", "C", "Undo"], ["z", "KeyZ", "M", "Undo"],
    ],
    "US with Caps Lock": [
      ["A", "KeyA", "", "a"], ["n", "KeyN", "S", "N"], ["N", "KeyN", "S", "N"], ["1", "Digit1", "", "1"], ["?", "Slash", "S", "?"], ["Z", "KeyZ", "C", "Undo"],
    ],
    German: [
      ["z", "KeyY", "", "z"], ["y", "KeyZ", "", "y"], ["Z", "KeyY", "S", "Z"], ["z", "KeyY", "C", "Undo"], ["y", "KeyZ", "C", undefined],
      ["(", "Digit8", "S", "("], ["=", "Digit0", "S", "="], ["*", "BracketRight", "S", "*"], ["?", "Minus", "S", "?"], ["ä", "Quote", "", "ä"],
    ],
    "German with Caps Lock": [["Z", "KeyY", "", "z"], ["x", "KeyX", "S", "X"], ["Ä", "Quote", "", "Ä"]],
    French: [
      ["a", "KeyQ", "", "a"], ["q", "KeyA", "", "q"], ["1", "Digit1", "S", "1"], ["&", "Digit1", "", "&"], ["é", "Digit2", "", "é"],
      ["(", "Digit5", "", "("], [".", "Comma", "S", "."], ["?", "KeyM", "S", "?"], ["*", "Backslash", "", "*"], ["z", "KeyW", "C", "Undo"],
    ],
    "French with Caps Lock": [["A", "KeyQ", "", "a"], ["g", "KeyG", "S", "G"], ["1", "Digit1", "", "1"]],
    Russian: [
      ["ф", "KeyA", "", "a"], ["Т", "KeyN", "S", "N"], ["1", "Digit1", "", "1"], [".", "Slash", "", "."], ["?", "Digit7", "S", "?"],
      ["х", "BracketLeft", "", undefined], ["я", "KeyZ", "C", "Undo"],
    ],
    "Russian with Caps Lock": [["Ф", "KeyA", "", "a"], ["т", "KeyN", "S", "N"]],
    Greek: [["α", "KeyA", "", "a"], ["Dead", "Semicolon", "", "Dead"]],
  };
  for (const [board, keys] of Object.entries(boards)) {
    it(board, () => {
      expect(keys.map(([name, code, modifiers]) => keyName(press(name, code, modifiers)))).toEqual(keys.map(([, , , means]) => means));
    });
  }

  it("leaves the browser its own shortcuts", () => {
    for (const modifiers of ["C", "M", "A", "CS", "MS", "CA"]) {
      for (const [name, code] of [["r", "KeyR"], ["n", "KeyN"], ["f", "KeyF"], [" ", "Space"], ["ArrowLeft", "ArrowLeft"], ["1", "Digit1"]] as const) {
        expect(keyName(press(name, code, modifiers))).toBeUndefined();
      }
    }
    expect(keyName(press("Z", "KeyZ", "CS"))).toBeUndefined();
    for (const screen of Object.keys(commands) as ScreenName[]) {
      const keys = commands[screen].flatMap((command) => command.keys);
      expect(keys.filter((name) => /^F\d|Tab|Backspace|Home|End|^'$/.test(name))).toEqual([]);
      expect(new Set(keys).size).toBe(keys.length);
    }
  });
});

it("the keys for all screens do the same on each, and those for a search, an answer and a rule nothing else", () => {
  const screens = (Object.keys(commands) as ScreenName[]).filter((screen) => screen !== "write");
  const does = (name: string) => [...new Set(screens.map((screen) => commandOf(screen, name, true)))];
  expect(Object.fromEntries(["/", "S", "E", "G", "?"].map((name) => [name, does(name)])))
    .toEqual({ "/": ["search"], S: ["findGroups"], E: ["rules"], G: ["goTo"], "?": ["help"] });
  expect(Object.fromEntries(["F", "T", "K"].map((name) => [name, does(name).filter((id) => id !== undefined)])))
    .toEqual({ F: ["followUp"], T: ["find"], K: ["rule"] });
});

describe("Caps Lock", () => {
  it("takes labels as labels, and the app says that it is on", async () => {
    const { app } = testApp(fakeSite({ a: [1, 1], b: [1] }).site, "#/group/a");
    await app.start();
    await settled();
    app.measure(9);
    app.setCaps(true);
    app.press(press("A", "KeyA"), "page");
    expect([...app.state.visit!.chosen]).toEqual([1]);
    expect(app.state.caps).toBe(true);
    app.press(press("n", "KeyN", "S"), "page");
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    app.setCaps(false);
    expect(app.state.caps).toBe(false);
  });
});

describe("without letters, digits and signs", () => {
  async function quiet() {
    const test = testApp({ ...fakeSite({ a: [1, 3], b: [1] }).site, settings: async () => ({ "single-keys": false }) }, "#/group/a");
    await test.app.start();
    await settled();
    test.app.measure(9);
    const take = async (...names: string[]) => {
      const taken = names.map((name) => test.app.press(key(name), "page"));
      await settled();
      return taken;
    };
    return { ...test, take };
  }

  it("they do nothing", async () => {
    const { app, take } = await quiet();
    expect(await take("a", "1", ".", "X", "N", "(", "?", "G")).toEqual(Array(8).fill(false));
    expect([app.state.visit!.chosen.size, app.state.dialog, app.state.place]).toEqual([0, undefined, { screen: "group", group: "a" }]);
  });

  it("the other keys lead through a group", async () => {
    const { app, take } = await quiet();
    await take("ArrowDown", "ArrowRight", "ArrowDown", "Enter", " ");
    expect(app.shown).toEqual({ group: "a", number: 2 });
    await take(" ");
    expect(app.state.place).toEqual({ screen: "group", group: "b" });
    app.press(key("z", { ctrl: true }), "page");
    expect(app.state.place).toEqual({ screen: "group", group: "a" });
  });

  it("every command is still there, and no key is shown that does not work", () => {
    for (const screen of Object.keys(commands) as ScreenName[]) {
      const left = commandsOf(screen, false);
      expect(left.flatMap(({ keys }) => keys).filter(isSingle)).toEqual([]);
      const missing = commands[screen].filter(({ id }) => !left.some((command) => command.id === id)).map(({ id }) => id);
      expect(missing).toEqual(screen === "menu" ? ["openLabel"] : []); // It needs a label.
    }
  });

  it("can be turned on again", async () => {
    const { app, take } = await quiet();
    app.changeSetting("single-keys", true);
    expect(await take("b")).toEqual([true]);
    expect(app.state.visit!.chosen.size).toBe(3);
  });
});

it("a screen reader hears the keys in its own spelling", () => {
  expect(shortcutsOf(["Space", "N", "?", "Undo", "Shift+Space"])).toBe("Space Shift+N ? Control+Z Meta+Z Shift+Space");
  expect(texts.capsLock).toBeTruthy();
});

it("a narrow window has no commands that wait for a label", () => {
  const menu = commandsOf("menu", true, true);
  expect(menu.map(({ id }) => id)).not.toContain("openLabel");
  expect(menu.find(({ id }) => id === "later")?.label).not.toContain("label");
});
