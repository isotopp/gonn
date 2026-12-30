// @vitest-environment happy-dom
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import example from "../../../../internal/adminapi/examples/maintenance.json";
import { ApiError } from "../logic/api";
import type { Job } from "../logic/jobs";
import { readOnly } from "../logic/testing";
import { cleanUp, showApp } from "../views/testing";

beforeEach(() => void vi.useFakeTimers({ now: new Date("2026-12-30T10:00:00Z"), toFake: ["Date", "setTimeout", "clearTimeout"] }));
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const quiet = { ...example, search: { ...example.search, rebuild: null } };
const job = (kind: string, more: Partial<Job> = {}): Job => ({
  id: 3, kind, about: [], by: "kris", state: "running", can_stop: true, started: "2026-12-30T10:00:00Z", result_count: 0, ...more,
});
const open = async (own: Record<string, unknown> = {}) => {
  const shown = await showApp({ "GET /maintenance": quiet, ...own }, "#/maintenance");
  const part = (name: string) => shown.all(".maintenance-job").find((part) => part.querySelector("h2")!.textContent === name)!;
  const facts = (name: string) => Object.fromEntries([...part(name).querySelectorAll(".fact")].map((fact) => [fact.children[0]!.textContent, fact.children[1]!.textContent]));
  return { ...shown, part, facts };
};

it("says of each job what it does, how long it takes, and what happens if something is wrong", async () => {
  const { all, facts } = await open();
  expect(all(".maintenance-job h2").map((title) => title.textContent)).toEqual(["Expiry", "Check of the stores", "Header file for searches"]);
  for (const name of ["Expiry", "Check of the stores", "Header file for searches"]) {
    expect(Object.keys(facts(name)).slice(0, 3), name).toEqual(["What it does", "How long", "If something is wrong"]);
  }
  expect(facts("Check of the stores")["If something is wrong"]).toContain("gonn takes no articles and no posts any more");
});

it("shows the last end of each job from the journal, as text", async () => {
  const { part, root } = await open();
  expect(part("Expiry").querySelector(".maintenance-last")!.textContent).toMatch(/^Last run by hand: Done, .*, by command.*cleared 3 body references, 1 weeks of history/);
  const check = part("Check of the stores").querySelector(".maintenance-last")!;
  expect(check.textContent).toMatch(/Failed, .*, by zoe/);
  expect(check.textContent).toContain('"/srv/<b>gonn</b>": damaged: 000018.sst; admission stopped');
  expect(root.querySelector(".maintenance-last b")).toBeNull();
  expect(part("Header file for searches").querySelector(".maintenance-last")!.textContent).toBe("Nobody has started this yet, as far as the journal goes back.");
  expect(check.querySelector("a")!.getAttribute("href")).toBe("#/journal?action=storage.check");
});

it("shows a run that somebody stopped as stopped, and not as a failure", async () => {
  const entry = { ...example.last["storage.check"], error: "stopped by zoe: check article store", stopped: true };
  const { part } = await open({ "GET /maintenance": { ...quiet, last: { "storage.check": entry } } });
  const last = part("Check of the stores").querySelector(".maintenance-last")!;
  expect(last.textContent).toMatch(/^Last run: Stopped, .*stopped by zoe: check article store$/);
  expect(last.querySelector(".error")).toBeNull();
});

it("runs a job to its end, and then shows the end from the journal", async () => {
  const running = job("storage.check");
  const { part, wait, answers, asked, bodies } = await open({ "GET /jobs": { jobs: [] }, "POST /maintenance/check": running, "GET /jobs/3": { ...running, results: [] } });
  const button = part("Check of the stores").querySelector<HTMLButtonElement>(".is-main")!;
  await wait(() => button.click());
  expect(bodies[asked.indexOf("POST /maintenance/check")]).toEqual({});
  expect(part("Check of the stores").querySelector(".job")!.textContent).toContain("Running");
  // The button keeps the focus, and starts no second one.
  expect([button.getAttribute("aria-disabled"), button.disabled]).toEqual(["true", false]);
  await wait(() => button.click());
  expect(asked.filter((each) => each === "POST /maintenance/check")).toHaveLength(1);

  const failure = { code: "refused", text: "The article store is damaged." };
  answers["GET /jobs/3"] = { ...running, state: "failed", ended: "2026-12-30T10:00:02Z", failure, results: [] };
  answers["GET /maintenance"] = { ...quiet, last: { "storage.check": { ...example.last["storage.check"], by: "ann" } } };
  await wait(() => vi.advanceTimersByTimeAsync(2_000));
  expect(part("Check of the stores").querySelector(".job")!.textContent).toContain("The article store is damaged.");
  expect(part("Check of the stores").querySelector(".maintenance-last")!.textContent).toContain("by ann");
  expect(button.getAttribute("aria-disabled")).toBe("false");
});

it("shows what a job said, and why one did not start", async () => {
  const done = job("operator.expire", { state: "done", ended: "2026-12-30T10:00:02Z" });
  const { part, wait, answers } = await open({
    "GET /jobs": { jobs: [] }, "POST /maintenance/expiry": new ApiError(422, "refused", "This is running already. zoe started it as job 2."),
    "GET /jobs/3": { ...done, results: [], answer: { text: "cleared 3 body references\n" } },
  });
  const button = part("Expiry").querySelector<HTMLButtonElement>(".is-main")!;
  await wait(() => button.click());
  expect(part("Expiry").querySelector("[role=alert]")!.textContent).toContain("zoe started it");
  answers["POST /maintenance/expiry"] = done;
  await wait(() => button.click());
  expect(part("Expiry").querySelector(".job-content")!.textContent).toBe("cleared 3 body references");
});

it("shows the header file, and how far a new one is", async () => {
  const { part, facts, wait, answers, asked } = await open({ "GET /maintenance": example });
  const file = "Header file for searches";
  expect(facts(file)).toMatchObject({
    "Articles in it": "5,000", "Not in it yet": "12 articles", "Parts that cannot be read": "4",
    "New file": expect.stringMatching(/^2,000 articles are in it, and 3,012 are left to look at\. Begun /),
  });
  expect(part(file).querySelector(".is-main")!.getAttribute("aria-disabled")).toBe("true");
  expect(part(file).textContent).toContain("deletes the header file with its 5,000 rows");
  expect([...part(file).querySelectorAll("a")].find((link) => link.textContent === "Switch search off…")!.getAttribute("href")).toBe("#/settings?open=search.enabled");
  // It is asked for more often while one is made.
  answers["GET /maintenance"] = quiet;
  asked.length = 0;
  await wait(() => vi.advanceTimersByTimeAsync(2_000));
  expect(asked).toContain("r GET /maintenance");
  expect(facts(file)["New file"]).toBeUndefined();
  expect(part(file).querySelector(".is-main")!.getAttribute("aria-disabled")).toBe("false");
});

it("offers no new header file while search is off", async () => {
  const { part } = await open({ "GET /maintenance": { ...quiet, search: { ...quiet.search, enabled: false, state: "off", complete: false, rows: 0 } } });
  const file = part("Header file for searches");
  expect(file.querySelector(".is-main")).toBeNull();
  expect(file.textContent).toContain("Search is off, so there is no header file.");
  expect([...file.querySelectorAll("a")].map((link) => link.textContent)).toContain("Switch search on…");
});

it("works without the journal, which can be what is damaged", async () => {
  const { all, one } = await open({ "GET /maintenance": { ...quiet, last: {}, last_error: { code: "internal", text: "Something went wrong." } } });
  expect(all(".maintenance-last")).toHaveLength(0);
  expect(one(".maintenance-unknown").textContent).toBe("The journal cannot be read, so the last runs are not known: Something went wrong.");
  expect(all(".maintenance-job .is-main")).toHaveLength(3);
});

it("is not for read-only accounts", async () => {
  const { all, asked } = await open({ "GET /session": readOnly });
  expect(all(".maintenance-job, a[href='#/maintenance']")).toHaveLength(0);
  expect(asked).not.toContain("GET /maintenance");
});
