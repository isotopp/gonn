// @vitest-environment happy-dom
import { afterEach, describe, expect, it } from "vitest";
import bufferExample from "../../../../internal/adminapi/examples/storage-buffer.json";
import planExample from "../../../../internal/adminapi/examples/storage-plan.json";
import example from "../../../../internal/adminapi/examples/storage.json";
import statsExample from "../../../../internal/adminapi/examples/metrics.json";
import { ApiError } from "../logic/api";
import type { JobDetails } from "../logic/jobs";
import { choicesFor, lostText, namePattern, type StorageAnswer } from "../logic/storage";
import { refusal } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

afterEach(cleanUp);

const site = example as StorageAnswer;
const job = (kind: string, more: Partial<JobDetails> = {}): JobDetails => ({ id: 7, kind, about: [], by: "kris", state: "running", can_stop: false, started: "2026-12-30T10:00:00Z", result_count: 0, results: [], ...more });

/** The page with what a gonn answers. `sent` has the changes with their marks. */
async function open(own: Record<string, unknown> = {}, hash = "#/storage") {
  const sent: unknown[] = [];
  const answers = Object.fromEntries(Object.entries(own).map(([call, answer]) => [call, call.startsWith("GET ") ? answer : (body: unknown, _: string, headers: Record<string, string>) => {
    sent.push([call, body, ...(headers["Gonn-Mark"] ? [headers["Gonn-Mark"]] : [])]);
    return answer;
  }]));
  const page = await showApp({
    "GET /stats": statsExample.stats, "GET /metrics/history": { from: 0, to: 120, step: 60, series: [] }, "GET /storage": site, "GET /storage/plan": planExample,
    "GET /storage/buffers/main1": bufferExample, "POST /patterns/try": { valid: true, count: 0, groups: [] }, ...answers,
  }, hash);
  const labelled = (label: string) => page.wait(() => page.one(`[aria-label="${label}"]`).click());
  const pick = (selector: string, value: string) => page.wait(() => {
    const field = page.one<HTMLSelectElement>(selector);
    field.value = value;
    field.dispatchEvent(new Event("change", { bubbles: true }));
  });
  const field = (label: string) => `#${CSS.escape(page.all(".form-label").find((each) => each.textContent === label)!.getAttribute("for")!)}`;
  return { ...page, sent, labelled, pick, field };
}

describe("what is staged", () => {
  it("is applied after a question that says what gonn makes and how much space that takes", async () => {
    const { press, one, all, sent, asked } = await open({ "POST /storage/apply": job("storage.sync"), "GET /jobs/7": job("storage.sync", { progress: { done: 1, total: 2 } }) });
    expect(asked).not.toContain("GET /storage/plan");
    await press("Apply…");
    expect([...one(".dialog .staged-list").children].map((line) => line.textContent)).toEqual([
      "Makes metabuf local", "Makes buffer local of 10 GiB in metabuf local", "Deletes metabuf old, which has no buffers", "Puts the change of a rule in effect, for articles that come from then on",
    ]);
    expect(one(".plan-facts").textContent).toBe("Space it takes10 GiBFree now30 GiBHas to stay free1 GiB");
    await press("Apply");
    expect(sent).toEqual([["POST /storage/apply", { shown: planExample.shown }]]);
    expect(all(".dialog")).toEqual([]);
    expect(one(".job").textContent).toContain("1 of 2");
    expect(one(".staged-actions .is-main").textContent).toBe("Applying…");
  });

  it("cannot be applied if gonn says why not", async () => {
    const { press, one, all } = await open({ "GET /storage/plan": { ...planExample, refusal: "too little space" } });
    await press("Apply…");
    expect(one(".dialog .error").textContent).toBe("too little space");
    expect(all(".dialog button").map((button) => button.textContent)).toEqual(["Close"]);
  });

  it("can be dropped if gonn cannot read how much space is free", async () => {
    const { press, one, sent } = await open({ "GET /storage/plan": { ...planExample, free_bytes: null, refusal: "gonn cannot read how much space is free" }, "POST /storage/discard": { text: "" } });
    await press("Apply…");
    expect(one(".plan-facts").textContent).toBe("Space it takes10 GiBFree nowNot knownHas to stay free1 GiB");
    await press("Close");
    await press("Drop…");
    await press("Drop it");
    expect(sent).toEqual([["POST /storage/discard", { shown: planExample.shown }]]);
  });

  it("is dropped, with the plan that was shown", async () => {
    const { press, one, sent } = await open({ "POST /storage/discard": { text: "dropped the staged changes\n" } });
    await press("Drop…");
    await press("Drop it");
    expect(sent).toEqual([["POST /storage/discard", { shown: planExample.shown }]]);
    expect(one(".outcome").textContent).toBe("What was staged is dropped.");
  });

  it("can only be dropped if gonn cannot read it", async () => {
    const { all, one } = await open({ "GET /storage": { metabufs: site.metabufs, rules: null, rules_error: "it is broken" } });
    expect(all(".staged-actions button").map((button) => button.textContent)).toEqual(["Drop…"]);
    expect(one(".staged").textContent).toContain("it is broken");
    expect(all(".space button, .rules button")).toEqual([]);
  });
});

describe("the forms", () => {
  it("stage a buffer for a metabuf", async () => {
    const { labelled, type, press, field, one, all, sent, address } = await open({ "POST /storage/buffers/main3": { text: "" } });
    await labelled("Add a buffer to main…");
    expect(address.hash).toContain("change=buffer");
    expect(one<HTMLSelectElement>(field("Metabuf")).value).toBe("main");
    await type(field("Name"), "main3");
    await type(field("Size"), "50");
    await press("Stage it");
    expect(sent).toEqual([["POST /storage/buffers/main3", { size: "50GiB", metabuf: "main" }, "none"]]);
    expect(all(".storage-form")).toEqual([]);
    expect(one(".outcome").textContent).toBe("Buffer main3 is staged.");
  });

  it("stage a metabuf, and say what gonn has against it", async () => {
    const { press, type, field, one, answers } = await open({ "POST /storage/metabufs/trash": new ApiError(422, "refused", "trash is reserved") });
    await press("New metabuf…");
    await type(field("Name"), "trash");
    await press("Stage it");
    expect(one(".storage-form .problem").textContent).toContain("trash is reserved");
    answers["POST /storage/metabufs/cold"] = { text: "" };
    await type(field("Name"), "cold");
    await press("Stage it");
    expect(one(".outcome").textContent).toContain("Metabuf cold is staged. It needs a buffer");
  });

  const rule = { mark: "r1", state: { name: "binaries", groups: "alt.binaries.*", to: "bin", before: "default" } };

  it("stage a changed rule, which stays where it is", async () => {
    const { labelled, pick, press, field, sent, all, one } = await open({ "GET /storage/rules/binaries": rule, "PUT /storage/rules/binaries": { text: "" } });
    await labelled("Change rule binaries…");
    expect(all(`${field("Goes to")} option`).map((option) => option.textContent)).toEqual([...choicesFor(site.rules!.proposed!), "trash"]);
    await pick(field("Goes to"), "trash");
    await press("Stage the change");
    expect(sent.at(-1)).toEqual(["PUT /storage/rules/binaries", { groups: "alt.binaries.*", to: "trash", before: "" }, "r1"]);
    expect(one(".outcome").textContent).toBe("Rule binaries is staged.");
  });

  it("offer no metabuf that gonn fills by itself", () => {
    const active = (name: string) => ({ ...site.rules!.active.buffers[0]!, name, state: "active" as const });
    const metabufs = ["main", "junk", "spam"].map((name) => ({ name, members: [name] }));
    expect(choicesFor({ ...site.rules!.active, metabufs, buffers: [active("main"), active("junk"), active("spam")] })).toEqual(["main"]);
  });

  it("stage the removal of a rule, but not of the last one", async () => {
    const last = { mark: "r2", state: { name: "default", groups: "*", to: "main", before: "" } };
    const { labelled, press, sent, all } = await open({ "GET /storage/rules/binaries": rule, "DELETE /storage/rules/binaries": { text: "" }, "GET /storage/rules/default": last });
    await labelled("Change rule binaries…");
    await press("Stage its removal");
    expect(sent.at(-1)).toEqual(["DELETE /storage/rules/binaries", undefined, "r1"]);
    await labelled("Change rule default…");
    expect(all(".storage-form .form-label").map((label) => label.textContent)).toEqual(["Goes to"]);
    expect(all(".storage-form button").map((button) => button.textContent)).toEqual(["Stage the change", "Cancel"]);
  });

  it("keep what was typed when somebody else changed the rule", async () => {
    const changed = refusal("changed");
    const { labelled, pick, press, field, one } = await open({ "GET /storage/rules/binaries": rule, "PUT /storage/rules/binaries": new ApiError(409, "changed", changed.message, 0, { mark: "r9", state: { ...rule.state, groups: "alt.*" } }) });
    await labelled("Change rule binaries…");
    await pick(field("Goes to"), "trash");
    await press("Stage the change");
    expect(one(".stale").textContent).toContain("alt.binaries.*alt.*");
    expect(one<HTMLSelectElement>(field("Goes to")).value).toBe("trash");
  });

  it("stage the removal of a metabuf without buffers", async () => {
    const { labelled, press, sent, all } = await open({
      "GET /storage": { ...site, rules: { ...site.rules, proposed: null } }, "GET /storage/metabufs/old": { mark: "m1", state: { name: "old", members: [] } }, "DELETE /storage/metabufs/old": { text: "" },
    });
    expect(all("[aria-label^='Remove metabuf']").map((button) => button.getAttribute("aria-label"))).toEqual(["Remove metabuf old…"]);
    await labelled("Remove metabuf old…");
    await press("Stage its removal");
    expect(sent).toEqual([["DELETE /storage/metabufs/old", undefined, "m1"]]);
  });
});

describe("a buffer", () => {
  const active = { ...bufferExample, state: { ...bufferExample.state, state: "active", auto_remove: false }, now: { articles: 48211, ready_for_removal: false, current: true } };

  it("is drained after its name was typed, with what is lost", async () => {
    const { labelled, press, type, one, sent } = await open({ "GET /storage/buffers/main1": active, "POST /storage/buffers/main1/drain": job("storage.buffer.drain", { about: ["main1"] }), "GET /jobs/7": job("storage.buffer.drain", { about: ["main1"] }) });
    await labelled("Change buffer main1…");
    await press("Drain…");
    expect(one(".dialog").textContent).toContain("48,211 articles in it are lost at once.");
    expect(one(".dialog").textContent).toContain("This buffer is active and is written to now.");
    const action = () => one<HTMLButtonElement>(".dialog-actions .is-danger");
    expect(action().disabled).toBe(true);
    await type(".dialog input", "main1");
    await press("Throw its articles away");
    expect(sent).toEqual([["POST /storage/buffers/main1/drain", {}, bufferExample.mark]]);
    expect(one(".job").textContent).toContain("Running");
  });

  it("offers what its state allows", async () => {
    const buttons = async (state: string, ready: boolean, auto: boolean) => {
      const { labelled, all } = await open({ "GET /storage/buffers/main1": { ...active, state: { ...active.state, state, auto_remove: auto }, now: { ...active.now, ready_for_removal: ready } } });
      await labelled("Change buffer main1…");
      const found = all(".deed button").map((button) => button.textContent);
      cleanUp();
      return found;
    };
    expect(await buttons("active", false, false)).toEqual(["Retire…", "Drain…"]);
    expect(await buttons("retired", false, false)).toEqual(["Drain…", "Delete when empty…"]);
    expect(await buttons("retired", false, true)).toEqual(["Drain…"]);
    expect(await buttons("retired", true, false)).toEqual(["Drain…", "Delete…"]);
  });

  it("is retired, unless it has changed since the dialog showed it", async () => {
    const { labelled, press, one, all, sent, answers } = await open({ "GET /storage/buffers/main1": active, "POST /storage/buffers/main1/retire": new ApiError(409, "changed", "", 0, bufferExample) });
    await labelled("Change buffer main1…");
    await press("Retire…");
    await press("Retire it");
    expect(all(".dialog")).toEqual([]);
    expect(one(".stale").textContent).toContain("activeretired");
    answers["POST /storage/buffers/main1/retire"] = { text: "retired buffer main1\n" };
    await labelled("Change buffer main1…"); // Again, with what there is now.
    await press("Retire…");
    await press("Retire it");
    expect(sent).toHaveLength(1);
    expect(one(".outcome").textContent).toContain("Buffer main1 is retired.");
  });
});

it("shows a drain that is under way when the page is loaded, and the storage anew at its end", async () => {
  const running = job("storage.buffer.drain", { about: ["main1"], progress: { done: 256, total: 1000 } });
  const { one, asked } = await open({ "GET /jobs": { jobs: [running] }, "GET /jobs/7": { ...running } });
  expect(one(".job").textContent).toContain("256 of 1,000");
  expect(asked.filter((each) => each.endsWith("GET /storage"))).toHaveLength(1);
  cleanUp();
  const ended = await open({ "GET /jobs": { jobs: [running] }, "GET /jobs/7": { ...running, state: "done", ended: "2026-12-30T10:01:00Z", answer: { text: "expired 5 articles\n" } } });
  expect(ended.one(".job").textContent).toContain("expired 5 articles");
  expect(ended.asked.filter((each) => each.endsWith("GET /storage"))).toHaveLength(2);
});

it("knows names that gonn takes, and words for what is lost", () => {
  const taken = (name: string) => new RegExp(`^(?:${namePattern})$`, "v").test(name);
  expect(["a", "main-1.x_y"].filter(taken)).toEqual(["a", "main-1.x_y"]);
  expect([".", "..", "", "a b", "a/b", "ä"].filter(taken)).toEqual([]);
  expect([null, 0, 1].map(lostText)).toEqual(["All articles in it are lost at once. gonn has not counted them yet.", "gonn counted no articles in it. Those that came since are lost at once.", "1 article in it is lost at once."]);
});
