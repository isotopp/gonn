// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import details from "../../../../internal/adminapi/examples/job.json";
import list from "../../../../internal/adminapi/examples/jobs.json";
import { idleWait, runningWait, type Job } from "../logic/jobs";
import type { Page } from "../logic/pages";
import { readOnly, refusal, type Answer } from "../logic/testing";
import { JobPanel, useJob } from "./jobs";
import { cleanUp, showApp } from "./testing";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => {
  cleanUp();
  vi.useRealTimers();
});

const bad = '<img src=x onerror=boom()><script>boom()</script>';
const jobs = list.jobs as unknown as Job[];
const [, , drain, , done] = jobs as [Job, Job, Job, Job, Job];
const ended: Job = { ...drain, state: "done", ended: "2000-01-01T00:05:00Z" };
const texts = (elements: HTMLElement[]) => elements.map((element) => element.textContent!.replace(/\s+/g, " ").trim());

async function open(jobs: Job[], hash = "", own: Record<string, Answer> = {}, pages?: readonly Page[]) {
  const shown = await showApp({ "GET /jobs": { jobs }, ...own }, hash, pages);
  /** What gonn answers next, long enough after the last time. */
  const later = (...jobs: Job[]) => shown.wait(async () => {
    shown.answers["GET /jobs"] = { jobs };
    await vi.advanceTimersByTimeAsync(idleWait);
  });
  return { ...shown, later };
}

describe("the line on every page", () => {
  it("is empty without a job, and names those that run", async () => {
    const { one, all, later } = await open([done]);
    expect([one(".jobs-bar").textContent, all(".jobs-line").length]).toEqual(["", 0]);
    await later(...jobs);
    expect(texts(all(".jobs-line:not(.is-ended)"))).toEqual(["3 jobs are runningDelete a buffer: b3 · 1,700 so farDelete all buffers that are readyDrain a buffer: b2 · 37 %"]);
    expect(one(".jobs-line a").getAttribute("href")).toBe("#/jobs");
  });

  it("tells an end once in a region that was there before, and leaves the focus where it is", async () => {
    const { one, all, later, press } = await open([drain, done]);
    const region = one(".jobs-bar [role=status]");
    expect([region.textContent, region.getAttribute("aria-atomic")]).toEqual(["", "false"]);
    one(".logout").focus();
    await later(ended, done);
    expect(one(".jobs-bar [role=status]")).toBe(region);
    expect(region.textContent).toBe("Done: Drain a buffer: b2, started by kris");
    expect(document.activeElement).toBe(one(".logout"));
    const told = one(".jobs-end");
    await later({ ...drain, id: 7, started: "2000-01-01T00:06:00Z", state: "failed" }, ended, done);
    expect(all(".jobs-end")).toHaveLength(2);
    expect(one(".jobs-end")).toBe(told); // It is not made again, so nobody hears it twice.
    await press("Hide");
    expect(one(".jobs-bar").textContent).toBe("");
    expect(document.activeElement).toBe(one("h1"));
  });

  it("tells nothing again after the page was loaded again", async () => {
    const { one } = await open([ended, done]);
    expect(one(".jobs-bar").textContent).toBe("");
  });

  it("is not there for a read-only account, which asks for no jobs", async () => {
    const { all, asked, wait } = await open(jobs, "#/jobs", { "GET /session": readOnly });
    await wait(() => vi.advanceTimersByTimeAsync(120_000));
    expect(all(".jobs-bar, .job, .pages-link[href='#/jobs']")).toHaveLength(0);
    expect(asked.filter((path) => path.includes("jobs"))).toEqual([]);
  });
});

describe("the page with the jobs", () => {
  it("says what each does, who started it, how far it is and how it ended", async () => {
    const { all } = await open(jobs, "#/jobs");
    expect(texts(all(".job-title"))).toEqual([
      "Delete a buffer: b3", "Delete all buffers that are ready", "Drain a buffer: b2", "Drain a buffer: b1", "Run expiry", "Check the stores",
    ]);
    expect(texts(all(".job-title + .job-text"))).toEqual([
      "Stopping · 1,700 so far · 1 result", "Running", "Running · 4,500 of 12,000, 37 %", "Stopped by ann", "Done · 2 results", "Failed",
    ]);
    expect(texts(all(".job-text.quiet"))[4]).toMatch(/^Started by ann, .+\. Ended .+, after 5 seconds$/);
    expect(texts(all(".job-text.error"))).toEqual(["the article store is damaged; admission stopped until a restart"]);
    expect(all("progress").map((bar) => [bar.getAttribute("value"), bar.getAttribute("max")])).toEqual([["4500", "12000"]]);
    expect(all(".job").map((job) => job.querySelector("button")?.textContent)).toEqual(["Stopping…", undefined, "Stop", undefined, undefined, undefined]);
  });

  it("says so if there is none, and if they cannot be read", async () => {
    const { one } = await open([], "#/jobs");
    expect(one(".page").textContent).toContain("No job is running, and none has ended in the last hour.");
    cleanUp();
    const failed = await showApp({ "GET /jobs": refusal("busy") }, "#/jobs");
    expect(failed.one("[role=alert]").textContent).toBe("The server is busy. Try again.");
  });

  it("stops a job, and keeps the focus in it when the button goes", async () => {
    const { one, later, press, asked } = await open([drain], "#/jobs", { "GET /jobs/4": { ...drain, results: [] }, "DELETE /jobs/4": drain });
    one(".job-stop").focus();
    await press("Stop");
    expect(asked).toContain("DELETE /jobs/4");
    expect([one(".job-stop").textContent, one(".job-stop").getAttribute("aria-disabled")]).toEqual(["Stopping…", "true"]);
    expect(document.activeElement).toBe(one(".job-stop"));
    await press("Stopping…");
    expect(asked.filter((path) => path.startsWith("DELETE"))).toHaveLength(1);
    await later({ ...ended, state: "stopped", stopped_by: "kris" });
    expect(document.activeElement).toBe(one(".job-title"));
  });

  it("says why a job was not stopped", async () => {
    const { one, press } = await open([drain], "#/jobs", { "GET /jobs/4": { ...drain, results: [] }, "DELETE /jobs/4": refusal("refused") });
    await press("Stop");
    expect(one(".job [role=alert]").textContent).toBe("the group local.test does not exist");
    expect(one(".job-stop").textContent).toBe("Stop");
  });

  it("shows all that comes from gonn as text", async () => {
    const { root, all } = await open([{ ...drain, kind: bad, about: [bad], by: bad, state: "failed", stopped_by: bad, failure: { code: "refused", text: bad } }], "#/jobs");
    expect(root.querySelectorAll("img, script")).toHaveLength(0);
    expect(all(".job")[0]!.textContent!.split(bad)).toHaveLength(5);
  });
});

it("a page starts a job, shows its results as they come and then its answer", async () => {
  const running = { ...details, state: "running", ended: undefined, answer: undefined, results: details.results.slice(0, 1), result_count: 1001 };
  const view: Page["view"] = ({ app }) => {
    const expiry = useJob<{ buffer: string }, { text: string }>(app, "operator.expire");
    return (
      <>
        <button disabled={expiry.state.starting} onClick={() => expiry.begin("/expire")}>Expire now</button>
        <JobPanel app={app} run={expiry}>
          {({ results, answer }) => <p class="content">{results.map(({ buffer }) => buffer).join(" ")}{answer?.text}</p>}
        </JobPanel>
      </>
    );
  };
  const { one, press, answers, wait } = await open([], "", { "POST /expire": refusal("busy"), "GET /jobs/2": running }, [{ path: "/", title: "Expiry", access: "full", view }]);
  await press("Expire now");
  expect(one("[role=alert]").textContent).toBe("The server is busy. Try again.");
  answers["POST /expire"] = running;
  await press("Expire now");
  expect(one(".content").textContent).toBe("main");
  expect(one(".job").textContent).toContain("These are the first");
  answers["GET /jobs/2"] = details;
  await wait(() => vi.advanceTimersByTimeAsync(runningWait));
  expect(one(".content").textContent).toBe("main binaries1234 articles expired\n");
});
