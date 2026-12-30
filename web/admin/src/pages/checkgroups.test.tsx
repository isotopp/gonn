// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vitest";
import example from "../../../../internal/adminapi/examples/control-comparison.json";
import { ApiError } from "../logic/api";
import type { Comparison } from "../logic/checkgroups";
import { removalText } from "../logic/groups";
import { full, readOnly, refusal } from "../logic/testing";
import { cleanUp, showApp, type Shown } from "../views/testing";
import { pageSize } from "./checkgroups";

afterEach(cleanUp);

const comparison = example as Comparison;
const call = `/control-messages/${encodeURIComponent("<cg@example.org>")}/checkgroups`;
const open = (answers = {}, shown: unknown = comparison) => showApp({ [`GET ${call}`]: shown, [`POST ${call}`]: { text: "applied" }, ...answers }, `#${call}`);
const later = () => new Promise((resolve) => setTimeout(resolve, 20));

const part = (page: Shown, title: string) => page.all(".changes-part").find((section) => section.querySelector("h3")!.textContent === title)!;
const boxes = (section: HTMLElement) => [...section.querySelectorAll<HTMLInputElement>("input[type=checkbox]")];
const names = (section: HTMLElement) => [...section.querySelectorAll(".change-name")].map((name) => name.textContent);
const press = (page: Shown, section: HTMLElement, text: string) => page.wait(() => [...section.querySelectorAll("button")].find((button) => button.textContent === text)!.click());
const total = (page: Shown) => page.one(".change-total").textContent;
const refusedWith = (text: string) => new ApiError(422, "refused", text);
const sent = (page: { bodies: unknown[] }) => page.bodies.filter(Boolean);

describe("the changes of a checkgroups", () => {
  it("are in four parts, all ticked but the removals", async () => {
    const page = await open();
    expect(page.all(".changes-title").map((title) => title.textContent)).toEqual(["Groups to add", "Groups to remove", "Moderation to change", "Descriptions to change"]);
    expect(page.all(".changes-part").map((section) => boxes(section).map(({ checked }) => checked))).toEqual([[true, true, true], [false, false], [true], [true, true]]);
    expect(names(part(page, "Groups to remove"))).toEqual(["de.alt.weg", "de.weg"]);
    expect(part(page, "Moderation to change").querySelector(".change-what")!.textContent).toBe("unmoderated →  becomes moderatedReden.");
    expect(total(page)).toBe("6 of 8 changes ticked, 2 left out");
    // The signature in the words of the page before, and what is new here.
    expect(page.one(".proof-box").textContent).toContain("The signature is good, but its key is not for all groups of this message");
    expect(page.root.textContent).toContain("You carry no group in de yet, so this would add all of it.");
    expect(page.root.textContent).toContain("1 description cannot be used and is left out, since it begins with #, is not UTF-8, or has characters that cannot be seen: de.leer");
  });

  it("are applied as they are ticked, after the page has said what is left out and what that means", async () => {
    const page = await open();
    await page.wait(() => boxes(part(page, "Groups to add"))[2]!.click());
    await page.wait(() => boxes(part(page, "Groups to remove"))[1]!.click());
    expect(total(page)).toBe("6 of 8 changes ticked, 2 left out 1 group will be removed");
    await page.press("Apply 6 changes…");
    const question = page.one("#confirm").textContent;
    expect(question).toContain("Make 6 changes?");
    expect(question).toContain("This message is not proven to be genuine (key is for other groups).");
    expect(question).toContain("1 group removed: de.weg");
    expect(question).toContain(`For each group that is removed:${removalText.replaceAll("\n", "")}`);
    expect(question).toContain("You carry no group in de yet.");
    expect(question).toContain("Left out: 1 of 3 groups to add, 1 of 2 groups to remove. They stay as they are.");
    expect(question).toContain("gonn then records the serial 2026121401 as applied for de. This checkgroups does not come again, and no older one does. What you left out comes up again only with a newer one.");
    expect(sent(page)).toEqual([]);
    await page.press("Apply 6 changes");
    expect(sent(page)).toEqual([{
      mark: comparison.mark,
      choice: { add: { except: ["de.leer"] }, remove: { only: ["de.weg"] }, moderate: { except: [] }, describe: { except: [] } },
      counts: { add: 2, remove: 1, moderate: 1, describe: 2, left_out: 2 },
    }]);
    expect(page.one(".outcome").textContent).toContain("6 changes made2 groups added1 group removed1 group with another moderation2 groups with another description2 changes were left out.");
    expect(page.all("input")).toEqual([]);
    await page.wait(later);
    expect(document.activeElement).toBe(page.one(".outcome"));
  });

  it("can all be left out, and there may be none", async () => {
    const page = await open();
    for (const title of ["Groups to add", "Descriptions to change", "Moderation to change"]) {
      const section = part(page, title);
      await press(page, section, `Untick all ${boxes(section).length}`);
    }
    await page.press("Record it as applied…");
    expect(page.one("#confirm").textContent).toContain("Your groups stay as they are.");
    await page.press("Record it as applied");
    expect(page.one(".outcome").textContent).toContain("Recorded, and no group was changed");
    cleanUp();
    const none = await open({}, { ...comparison, message: { ...comparison.message, serial: undefined, new_hierarchies: undefined }, add: [], remove: [], moderate: [], describe: [], descriptions_left_out: [] });
    expect(none.root.textContent).toContain("Your groups are already as it lists them.");
    expect(none.all(".changes-part")).toEqual([]);
    await none.press("Record it as applied…");
    expect(none.one("#confirm").textContent).toContain("The message then goes from the list and does not come again. It has no serial number, so an older one can still come.");
  });
});

describe("many changes", () => {
  const many: Comparison = { ...comparison, add: Array.from({ length: 10_000 }, (_, at) => ({ name: `de.g${String(at).padStart(5, "0")}`, moderated: false, description: at % 100 === 0 ? "Hundert" : "Eine Gruppe" })) };

  it("are shown in pages, and ticks that are out of sight stay and count", async () => {
    const page = await open({}, many);
    const add = part(page, "Groups to add");
    expect(boxes(add)).toHaveLength(pageSize);
    await page.wait(() => boxes(add)[0]!.click());
    await press(page, add, "Last");
    expect(add.querySelector(".changes-range")!.textContent).toBe("9,951 to 10,000 of 10,000");
    await page.wait(() => boxes(add)[49]!.click());
    await press(page, add, "First");
    expect(boxes(add).map(({ checked }) => checked).indexOf(true)).toBe(1);
    expect(total(page)).toBe("10,001 of 10,005 changes ticked, 4 left out");
    await press(page, add, "Go on with the next 50");
    expect(names(add)[0]).toBe("de.g00050");
    expect(document.activeElement).toBe(add.querySelector(".changes-range"));
  });

  it("can be ticked by part or by what the filter shows, and the button says which", async () => {
    const page = await open({}, many);
    const add = part(page, "Groups to add");
    await press(page, add, "Untick all 10,000");
    await page.type("#change-filter", "hundert");
    expect(add.querySelector(".changes-range")!.textContent).toBe("1 to 50 of 100 that match");
    await press(page, add, "Tick the 100 that match");
    expect(add.querySelector(".decide")!.textContent).toContain("100 of 10,000 ticked");
    expect(part(page, "Groups to remove").textContent).toContain("None match the filter");
    await page.type("#change-filter", "");
    expect(total(page)).toContain("103 of 10,005 changes ticked");
    await page.press("Apply 103 changes…");
    await page.press("Apply 103 changes");
    const { choice } = sent(page)[0] as { choice: { add: { only: string[] } } };
    expect(choice.add.only).toHaveLength(100);
    expect(choice.add.only[1]).toBe("de.g00100");
  });
});

describe("a change by somebody else", () => {
  const other: Comparison = { ...comparison, mark: "other", add: [...comparison.add.slice(1), { name: "de.auch", moderated: false }] };

  it("shows the new comparison, keeps the ticks, and says what is different", async () => {
    let now: unknown = comparison;
    const page = await open({ [`GET ${call}`]: () => now, [`POST ${call}`]: ({ mark }: { mark: string }) => (mark === "other" ? { text: "" } : refusedWith("something has changed since; nothing was changed")) });
    await page.wait(() => boxes(part(page, "Groups to add"))[2]!.click());
    now = other;
    await page.press("Apply 5 changes…");
    await page.press("Apply 5 changes");
    expect(page.all("#confirm")).toEqual([]);
    const notice = page.one(".outcome").textContent;
    expect(notice).toContain("something has changed since; nothing was changed");
    expect(notice).toContain("1 change is new or different, so look at it: de.auch (add)");
    expect(notice).toContain("1 change is no longer needed.");
    expect(boxes(part(page, "Groups to add")).map(({ checked }) => checked)).toEqual([true, false, true]);
    await page.press("Apply 5 changes…");
    await page.press("Apply 5 changes");
    expect((sent(page).at(-1) as { mark: string }).mark).toBe("other");
    expect(page.one(".outcome").textContent).toContain("5 changes made");
  });

  it("who decided first is not decided again", async () => {
    let gone = false;
    const page = await open({ [`GET ${call}`]: () => (gone ? refusal("not_found") : comparison), [`POST ${call}`]: () => refusedWith("this checkgroups no longer waits") });
    gone = true;
    await page.press("Apply 6 changes…");
    await page.press("Apply 6 changes");
    expect(page.one(".outcome").textContent).toContain("This checkgroups no longer waits");
    expect(page.all("#apply")).toEqual([]);
  });

  it("does not close the question if something else is in the way, such as an edit that is not loaded", async () => {
    const page = await open({ [`POST ${call}`]: () => refusedWith("groups.yaml has changes that are not loaded yet; run gonn reload, or undo them") });
    await page.press("Apply 6 changes…");
    await page.press("Apply 6 changes");
    expect(page.one("#confirm").textContent).toContain("run gonn reload");
    await page.press("Cancel");
    expect(total(page)).toBe("6 of 8 changes ticked, 2 left out");
  });

  it("the ticks outlive the end of the session", async () => {
    const page = await open({ "POST /session": full });
    await page.wait(() => boxes(part(page, "Groups to remove"))[0]!.click());
    page.answers[`POST ${call}`] = refusal("no_session");
    await page.press("Apply 7 changes…");
    await page.press("Apply 7 changes");
    expect(page.root.textContent).toContain("Your session has ended");
    page.answers[`GET ${call}`] = other;
    await page.wait(() => page.app.login(full.name, "secret"));
    expect(boxes(part(page, "Groups to remove")).map(({ checked }) => checked)).toEqual([true, false]);
    expect(page.one(".outcome").textContent).toContain("de.auch (add)");
  });
});

it("shows what a stranger wrote as text, with nothing hidden", async () => {
  const bad = "\u202e<img src=x onerror=boom()>\u0007";
  const group = { name: "de.x", moderated: true, description: bad };
  const page = await open({}, {
    ...comparison, message: { ...comparison.message, sender: bad, serial: bad, signature: { state: bad, reason: bad } },
    add: [group], remove: [group], moderate: [group], describe: [{ name: "de.x", before: bad, after: bad }],
  });
  await page.press("Apply 3 changes…");
  expect(page.root.querySelectorAll("img, script")).toHaveLength(0);
  expect(page.root.textContent).not.toMatch(/[\u202e\u0007]/);
  expect(page.one(".changes").textContent).toContain("[U+202E]<img");
});

it("is for full access only, and says why it cannot be loaded", async () => {
  const page = await open({ "GET /session": readOnly });
  expect(page.root.textContent).toContain("This page is for accounts with full access");
  expect(page.asked).not.toContain(`GET ${call}`);
  cleanUp();
  const failed = await open({}, refusal("unavailable"));
  expect(failed.one(".problem").textContent).toContain("Temporarily unavailable");
});
