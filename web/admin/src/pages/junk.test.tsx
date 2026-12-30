// @vitest-environment happy-dom
import { afterEach, describe, expect, it, vi } from "vitest";
import list from "../../../../internal/adminapi/examples/junk-list.json";
import unknown from "../../../../internal/adminapi/examples/unknown.json";
import { junked } from "../logic/junk";
import { refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

afterEach(() => {
  cleanUp();
  vi.unstubAllGlobals();
});

/** None of the proposals is on the junk list already. */
const waiting = { groups: unknown.groups.filter(({ name }) => name !== "alt.example.new") };
const open = (own: Record<string, unknown> = {}) => showApp({ "GET /junk-list": list, "GET /unknown": waiting, "POST /junk-list/add": { text: "added x\n" }, "POST /junk-list/remove": { text: "removed sci.odd\n" }, ...own }, "#/unknown/junk-list");
const submit = (shown: Awaited<ReturnType<typeof open>>) => shown.wait(() => shown.one("form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true })));

it("the junk list has a group as gonn decides it", () => {
  const patterns = ["alt.*", "!alt.good.*", "alt.good.bad", "both", "!alt.fine"];
  expect(junked(patterns, ["alt", "alt.x", "alt.x.y", "alt.good.x", "alt.good.bad", "alt.good", "alt.fine", "both", "both.x", "altx.y"])).toEqual(["alt.x", "alt.x.y", "alt.good.bad", "alt.good", "both"]);
  expect(junked(["*", "!sci.*"], ["a", "sci.x", "sci"])).toEqual(["a", "sci"]);
});

describe("the page", () => {
  it("shows the patterns, and removes one", async () => {
    const shown = await open();
    expect(shown.all("tbody th").map(({ textContent }) => textContent)).toEqual(["alt.example.*", "sci.odd"]);
    expect(shown.one("[aria-current]").textContent).toBe("Unknown groups");
    shown.answers["GET /junk-list"] = { patterns: ["alt.example.*"], subscription: "!alt.example.*" };
    await shown.press("Remove sci.odd");
    expect(shown.bodies[shown.asked.indexOf("POST /junk-list/remove")]).toEqual({ patterns: "sci.odd" });
    expect([shown.one(".unknown-done").textContent, shown.all("tbody tr").length]).toEqual(["removed sci.odd", 1]);
    expect(document.activeElement).toBe(shown.one(".unknown-done"));
  });

  it("adds patterns, and names the proposals first that they cover", async () => {
    const shown = await open();
    await shown.type("form input", "rec.x");
    await submit(shown);
    expect(shown.bodies[shown.asked.indexOf("POST /junk-list/add")]).toEqual({ patterns: "rec.x" });
    expect(shown.one<HTMLInputElement>("form input").value).toBe("");
    shown.asked.length = 0;
    await shown.type("form input", "alt.*, odd.*, !odd.group");
    await submit(shown);
    expect(shown.all("dialog li").map(({ textContent }) => textContent)).toEqual(["alt.approved"]);
    expect(shown.asked).not.toContain("POST /junk-list/add");
    await shown.press("Cancel");
    expect(shown.one<HTMLInputElement>("form input").value).toBe("alt.*, odd.*, !odd.group");
    await submit(shown);
    await shown.press("Add the patterns");
    expect(shown.asked).toContain("POST /junk-list/add");
  });

  it("keeps what was typed if gonn refuses it", async () => {
    const shown = await open({ "POST /junk-list/add": refusal("refused") });
    await shown.type("form input", "..");
    await submit(shown);
    expect([shown.one(".problem-text").textContent, shown.one<HTMLInputElement>("form input").value]).toEqual([refusal("refused").message, ".."]);
  });

  it("copies the exclusions, or selects them if there is no clipboard", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    const shown = await open();
    await shown.press("Copy");
    expect(writeText).toHaveBeenCalledWith(list.subscription);
    expect(shown.root.textContent).toContain("Copied.");
    vi.stubGlobal("navigator", {});
    document.execCommand = vi.fn(() => false);
    await shown.press("Copy");
    expect(document.activeElement).toBe(shown.one("textarea"));
    expect(shown.root.textContent).toContain("copy it with Ctrl+C or Cmd+C");
    document.execCommand = vi.fn(() => true);
    await shown.press("Copy");
    expect(shown.root.textContent).toContain("Copied.");
  });

  it("says that the list is empty", async () => {
    const shown = await open({ "GET /junk-list": { patterns: [], subscription: "" } });
    expect(shown.one(".table-empty").textContent).toBe("The junk list is empty.");
    expect(shown.all("textarea, input[type=search]")).toHaveLength(0);
  });
});
