// @vitest-environment happy-dom
import { render } from "preact";
import { act } from "preact/test-utils";
import { afterEach, describe, expect, it } from "vitest";
import type { Api, Article } from "../logic/api";
import { fakeSite, key, settled, testApp } from "../logic/testing";
import { AppView } from "./app";

let root: HTMLElement | undefined;

async function show(api: Partial<Api>, hash: string) {
  root = document.createElement("div");
  document.body.append(root);
  const test = testApp(api, hash);
  act(() => render(<AppView app={test.app} />, root!));
  const wait = () => act(async () => { await settled(); });
  await act(async () => { await test.app.start(); await settled(); });
  const press = async (...names: string[]) => {
    for (const name of names) {
      await act(async () => { test.app.press(key(name), "page"); await settled(); });
    }
  };
  return { ...test, press, wait, one: (selector: string) => root!.querySelector<HTMLElement>(selector)! };
}

afterEach(() => {
  act(() => render(null, root!));
  root!.remove();
});

describe("an article full of malice", () => {
  const bad = '<script>boom()</script><img src=x onerror=boom()> javascript:boom() https://example.org/"onclick=boom()';
  const article = {
    messageId: bad, groups: [{ group: "a", number: 1 }], answers: null,
    headers: ["Subject", "From", "Date"].map((name) => ({ name, value: bad })),
    parts: [
      { kind: "text", text: bad }, { kind: "quote", level: 1, text: bad }, { kind: "signature", text: bad },
      { kind: "attachment", number: 4, name: bad, type: bad, size: 1 },
      { kind: "article", headers: [{ name: "Subject", value: bad }], parts: [{ kind: "text", text: bad }] },
    ],
  } as unknown as Article;

  it("is only text", async () => {
    const { press, one } = await show({ ...fakeSite({ a: [1] }).site, article: async () => article }, "#/group/a");
    await press("a", " ");
    expect(root!.querySelectorAll("script, img, iframe, style, [onclick], [onerror]")).toHaveLength(0);
    expect(one("#article-title").textContent).toBe(bad);
    const links = [...root!.querySelectorAll<HTMLAnchorElement>(".article-link")];
    expect(links).toHaveLength(4);
    for (const link of links) {
      expect([link.getAttribute("href"), link.target, link.rel, link.getAttribute("referrerpolicy")])
        .toEqual(["https://example.org/", "_blank", "noopener noreferrer", "no-referrer"]);
    }
  });
});

describe("the focus", () => {
  it("is on the row of the cursor, then on the article, then on the next menu", async () => {
    const { press } = await show(fakeSite({ a: [1, 2], b: [1] }).site, "#/group/a");
    expect(document.activeElement?.getAttribute("role")).toBe("row");
    await press("b");
    expect(document.activeElement?.textContent).toContain("T2");
    expect(document.activeElement?.getAttribute("aria-selected")).toBe("true");
    await press(" ");
    expect(document.activeElement?.id).toBe("article");
    await press("=");
    expect(document.activeElement?.textContent).toContain("T2");
    await press("N");
    expect(document.activeElement?.textContent).toContain("T1");
  });
});
