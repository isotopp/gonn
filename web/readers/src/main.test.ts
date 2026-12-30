// @vitest-environment happy-dom
// The whole newsreader as a browser starts it, with its page and a server that the test plays.
// The keys themselves are tested in logic/, and the screens in views/. Here is what only
// main.tsx does: it ties the app to the browser.
//
// happy-dom has no layout and no pointer. So nothing here tests real scrolling (whether Space
// moves the text, and what lies below), a message that stays while the pointer is on it
// (:hover), the width that makes a window narrow, or where the browser itself puts the focus
// after a key or a click. Nor does it test what the page does when another window changes the
// draft, or at the moment when it is closed.

import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import article from "../../../internal/readerapi/testdata/article.json";
import groups from "../../../internal/readerapi/testdata/groups.json";
import menu from "../../../internal/readerapi/testdata/menu.json";
import session from "../../../internal/readerapi/testdata/session.json";
import settings from "../../../internal/readerapi/testdata/settings.json";
import page from "../index.html?raw";
import { texts } from "./logic/texts";

const base = "/readers/api/v1";
const answers: Readonly<Record<string, unknown>> = {
  "GET /session": session,
  "GET /groups": groups,
  "GET /groups/local.talk/menu": menu,
  "GET /settings": settings,
  "PUT /settings": {},
  "GET /rules": { rules: [] },
  "POST /marks": { groups: [{ name: "local.talk", unread: 0 }] },
};

const fetch = vi.fn<typeof globalThis.fetch>(async (path, { method = "GET" } = {}) => {
  const call = `${method} ${String(path).slice(base.length)}`;
  const answer = call.startsWith("GET /groups/local.talk/articles/") ? article : answers[call];
  return answer ? Response.json(answer) : Response.json({ error: { code: "not_found", text: `The test has no answer to ${call}.` } }, { status: 404 });
});

const one = <T extends HTMLElement = HTMLElement>(selector: string) => document.querySelector<T>(selector)!;
const button = (text: string) => [...document.querySelectorAll("button")].find(({ textContent }) => textContent!.startsWith(text))!;
const soon = (check: () => void) => vi.waitFor(check, { interval: 5 });
/** Lets the page do what it does after an event. */
const settled = () => new Promise((resolve) => setTimeout(resolve, 20));

/** What main.tsx has told the window and the document to call. A page that is left takes it along. */
let listening: (() => void)[] = [];

/** Loads the page, and waits for the menu, or for the form if a text waits there. */
async function load(): Promise<void> {
  vi.resetModules();
  for (const target of [window, document]) {
    const add = target.addEventListener.bind(target) as typeof window.addEventListener;
    vi.spyOn(target, "addEventListener").mockImplementation((...listener: Parameters<typeof add>) => {
      add(...listener);
      listening.push(() => target.removeEventListener(...listener));
    });
  }
  document.body.innerHTML = /<body>(.*)<\/body>/s.exec(page)![1]!.replace(/<script.*<\/script>/, "");
  await import("./main");
  vi.mocked(window.addEventListener).mockRestore();
  vi.mocked(document.addEventListener).mockRestore();
  await soon(() => expect(one("#menu, #write")).not.toBeNull());
}

/** Leaves the page. What the browser has stored stays. */
function leave(): void {
  window.dispatchEvent(new Event("pagehide"));
  listening.forEach((stop) => stop());
  listening = [];
  document.body.innerHTML = "";
}

/** Presses a key where the focus is, and returns whether the app took it from the browser. */
async function press(key: string, shift = false): Promise<boolean> {
  const event = new KeyboardEvent("keydown", { key, code: key === " " ? "Space" : `Key${key.toUpperCase()}`, shiftKey: shift, bubbles: true, cancelable: true });
  document.activeElement!.dispatchEvent(event);
  await settled();
  return event.defaultPrevented;
}

/** A click by keyboard has the detail 0. */
async function click(element: Element, detail = 1): Promise<void> {
  element.dispatchEvent(new MouseEvent("click", { detail, bubbles: true, cancelable: true }));
  await settled();
}

/** Writes into the form for a new thread. */
async function write(text: string): Promise<void> {
  const field = one<HTMLTextAreaElement>("#write-text");
  field.value = text;
  field.dispatchEvent(new Event("input", { bubbles: true }));
  await settled();
}

/** Whether the browser asks the reader before it leaves the page. */
function asks(): boolean {
  const event = new Event("beforeunload", { cancelable: true });
  window.dispatchEvent(event);
  return event.defaultPrevented;
}

beforeEach(async () => {
  vi.stubGlobal("fetch", fetch);
  // happy-dom has it only for keys.
  Object.assign(MouseEvent.prototype, { getModifierState: () => false });
  localStorage.clear();
  history.replaceState(null, "", "#/group/local.talk");
  await load();
});

afterEach(() => {
  leave();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

describe("a key", () => {
  it("opens an article, and the browser does nothing with it", async () => {
    expect(await press(" ")).toBe(true);
    await soon(() => expect(one("#article-title").textContent).toBe("Re: Tea für alle"));
  });

  it("belongs to the field that has the focus", async () => {
    await press("/");
    expect(document.activeElement).toBe(one("#find"));
    expect([await press(" "), await press("W", true)]).toEqual([false, false]);
    expect([one("#article"), one("#write"), document.activeElement]).toEqual([null, null, one("#find")]);

    await press("Escape");
    await press("F", true);
    one("#search-groups").focus();
    expect([await press("?"), await press("G", true)]).toEqual([false, false]);
    expect([one("dialog"), document.activeElement]).toEqual([null, one("#search-groups")]);
  });

  it("belongs to the button that has the focus, if it presses that", async () => {
    button(texts.introNext).focus();
    expect(await press(" ")).toBe(false);
    expect(one("#article")).toBeNull();
  });
});

describe("a text that is not posted", () => {
  it("is there again after a reload, until it is discarded", async () => {
    await press("W", true);
    await write("Green tea, please.");
    leave();
    await load();
    expect(one<HTMLTextAreaElement>("#write-text").value).toBe("Green tea, please.");

    await click(button(texts.discard));
    leave();
    await load();
    expect([one("#write"), one("#draft")]).toEqual([null, null]);
  });

  it("makes the browser ask before the page goes, only if it would be lost", async () => {
    await press("W", true);
    await write("Green tea, please.");
    expect(asks()).toBe(false);
    const full = () => {
      throw new DOMException("There is no room.", "QuotaExceededError");
    };
    vi.stubGlobal("localStorage", { getItem: () => null, setItem: full, removeItem: () => undefined });
    await write("Black tea, please.");
    expect(asks()).toBe(true);
  });
});

describe("the browser", () => {
  it("changes the screen with its Back key", async () => {
    // happy-dom would load the page again. A browser only does this:
    history.replaceState(null, "", "#/rules");
    window.dispatchEvent(new PopStateEvent("popstate"));
    await soon(() => expect(one("#menu")).toBeNull());
    history.replaceState(null, "", "#/group/local.talk");
    window.dispatchEvent(new PopStateEvent("popstate"));
    await soon(() => expect(one("#menu")).not.toBeNull());
  });
});

describe("the focus", () => {
  const home = () => one("#menu [data-home]");

  it("goes back to the screen after a click on a button, so that Space goes on", async () => {
    const next = button(texts.introNext);
    next.focus(); // As a browser does that does not ask the app.
    await click(next);
    expect(one("#intro-title").textContent).toBe(texts.introOf(1));
    expect(document.activeElement).toBe(home());
    expect(await press(" ")).toBe(true);
  });

  it("does not go to a button that the mouse presses", () => {
    const down = new MouseEvent("mousedown", { bubbles: true, cancelable: true });
    button(texts.introNext).dispatchEvent(down);
    expect(down.defaultPrevented).toBe(true);
  });

  it("stays on a button that was pressed by a key, and goes back if that is gone", async () => {
    button(texts.introNext).focus();
    await click(button(texts.introNext), 0);
    expect(document.activeElement).toBe(button(texts.introNext));
    button(texts.introSkip).focus();
    await click(button(texts.introSkip), 0);
    expect([one("#intro"), document.activeElement]).toEqual([null, home()]);
  });

  it("stays in a field after a click there", async () => {
    await press("F", true);
    one("#search-groups").focus(); // The home of this screen is the field for the subject.
    await click(one("#search-groups"));
    expect(document.activeElement).toBe(one("#search-groups"));
  });
});
