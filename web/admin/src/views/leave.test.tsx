// @vitest-environment happy-dom
import { options, render } from "preact";
import { act } from "preact/test-utils";
import { afterEach, beforeEach, expect, it } from "vitest";
import { releaseFocus } from "./leave";

const before = options.unmount;
beforeEach(releaseFocus);
afterEach(() => {
  options.unmount = before;
  document.body.innerHTML = "";
});

it("takes the focus from an element before it goes, and only from that", async () => {
  const root = document.body.appendChild(document.createElement("div"));
  const seen: string[] = [];
  const show = (page: string, field: boolean) => act(() => render(
    <main key={page}><button id="stays" />{field && <p><input id="goes" /></p>}</main>, root));
  await show("one", true);
  const field = document.getElementById("goes")!;
  field.addEventListener("blur", () => seen.push(field.isConnected ? "in the page" : "too late"));
  field.focus();
  await show("one", false);
  expect(seen).toEqual(["in the page"]);
  await show("one", true);
  document.getElementById("stays")!.focus();
  await show("one", false);
  expect(document.activeElement!.id).toBe("stays");
});
