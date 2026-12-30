import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import actions from "../../../../internal/control/actions.go?raw";
import details from "../../../../internal/adminapi/examples/job.json";
import list from "../../../../internal/adminapi/examples/jobs.json";
import { jobNames, jobTitle } from "./job-names";
import { idleWait, JobRun, runningWait, type Job, type JobDetails } from "./jobs";
import { full, offline, refusal, settled, testApp, type Answer } from "./testing";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

const jobs = list.jobs as unknown as Job[];
const [, , drain, stopped, done] = jobs as [Job, Job, Job, Job, Job];
const over = (job: Job): Job => ({ ...job, state: "done", ended: "2000-01-01T00:05:00Z" });
const ends = (app: ReturnType<typeof testApp>["app"]) => app.jobs.state.ended.map(({ id, state }) => `${id} ${state}`);

async function watching(answer: Answer, own: Record<string, Answer> = {}) {
  const test = testApp({ "GET /jobs": answer, ...own });
  await test.app.start();
  test.asked.length = 0;
  test.app.jobs.start();
  await settled();
  return { ...test, show: (...jobs: Job[]) => void (test.answers["GET /jobs"] = { jobs }) };
}

describe("the watch", () => {
  it("asks rarely while no job runs and often while one does, and never uses the session", async () => {
    const { asked, show } = await watching({ jobs: [done] });
    expect(asked).toEqual(["r GET /jobs"]);
    await vi.advanceTimersByTimeAsync(idleWait - 1);
    expect(asked).toHaveLength(1);
    show(drain, done);
    await vi.advanceTimersByTimeAsync(1);
    expect(asked).toHaveLength(2);
    await vi.advanceTimersByTimeAsync(3 * runningWait);
    expect(asked).toEqual(Array(5).fill("r GET /jobs"));
  });

  it("asks for nothing while the page is hidden, and tells afterwards what has ended", async () => {
    const { app, asked, show } = await watching({ jobs: [drain] });
    app.setVisible(false);
    show(over(drain));
    await vi.advanceTimersByTimeAsync(600_000);
    expect(asked).toHaveLength(1);
    app.setVisible(true);
    await settled();
    expect(ends(app)).toEqual(["4 done"]);
  });

  it("tells each end once, also that of a job nobody saw running, and none from before", async () => {
    const { app, show } = await watching({ jobs: [drain, stopped, done] });
    expect(ends(app)).toEqual([]);
    show({ ...done, id: 6, started: "2000-01-01T00:04:59Z", state: "failed" }, over(drain), stopped, done);
    await vi.advanceTimersByTimeAsync(runningWait);
    expect(ends(app)).toEqual(["4 done", "6 failed"]);
    app.jobs.putAway();
    await vi.advanceTimersByTimeAsync(3 * idleWait);
    expect(ends(app)).toEqual([]);
  });

  it("knows a job by its start too, since gonn counts from 1 again after a restart", async () => {
    const { app, show } = await watching({ jobs: [drain] });
    show({ ...over(drain), started: "2000-01-02T00:00:00Z" });
    await vi.advanceTimersByTimeAsync(runningWait);
    expect(ends(app)).toEqual(["4 gone", "4 done"]);
  });

  it("keeps the jobs through an error, and forgets them when it stops", async () => {
    const { app, answers, asked } = await watching({ jobs: [drain] });
    answers["GET /jobs"] = refusal("busy");
    await vi.advanceTimersByTimeAsync(runningWait);
    expect(app.jobs.state).toMatchObject({ jobs: [drain], ended: [], error: { code: "busy" } });
    app.jobs.stop();
    expect(app.jobs.state).toEqual({ jobs: undefined, ended: [], error: undefined });
    const before = asked.length;
    await vi.advanceTimersByTimeAsync(idleWait);
    expect(asked).toHaveLength(before);
  });

  it("stops a job, but never another one that has its number now", async () => {
    const { app, asked, answers } = await watching({ jobs: [drain] }, { "GET /jobs/4": { ...drain, results: [] }, "DELETE /jobs/4": drain });
    await app.jobs.end(drain);
    expect(asked).toEqual(["r GET /jobs", "GET /jobs/4", "DELETE /jobs/4", "r GET /jobs"]);
    answers["GET /jobs/4"] = { ...drain, started: "2000-01-02T00:00:00Z", results: [] };
    await expect(app.jobs.end(drain)).rejects.toThrow("This job ended when gonn was stopped.");
    expect(asked.filter((path) => path.startsWith("DELETE"))).toHaveLength(1);
  });
});

describe("a job on a page", () => {
  const running = { ...details, state: "running", ended: undefined, answer: undefined, results: details.results.slice(0, 1), result_count: 1 } as unknown as JobDetails;
  async function page(answers: Record<string, Answer>) {
    const { "GET /jobs": listed = { jobs: [] }, ...own } = answers;
    const test = await watching(listed, own);
    const run = new JobRun(test.app, "operator.expire");
    run.attach();
    await settled();
    return { ...test, run };
  }

  it("is started, followed with its results, and left alone after its end", async () => {
    const { run, asked, answers, bodies } = await page({ "POST /expire": running, "GET /jobs/2": running });
    asked.length = bodies.length = 0;
    await run.start("/expire", { days: 7 });
    await settled();
    expect([asked, bodies[0]]).toEqual([["POST /expire", "r GET /jobs/2", "r GET /jobs"], { days: 7 }]);
    expect(run.state).toMatchObject({ starting: false, job: { state: "running", results: [{ buffer: "main" }] } });
    answers["GET /jobs/2"] = details;
    await vi.advanceTimersByTimeAsync(runningWait);
    expect(run.state.job).toEqual(details);
    const before = asked.length;
    await vi.advanceTimersByTimeAsync(10 * runningWait);
    expect(asked.slice(before).filter((path) => path.endsWith("/2"))).toEqual([]);
  });

  it("is taken up if it runs already, and one of another kind is not", async () => {
    const { run } = await page({ "GET /jobs": { jobs: [drain, running] }, "GET /jobs/2": running });
    expect(run.state.job?.id).toBe(2);
    const other = await page({ "GET /jobs": { jobs: [drain, done] } });
    expect(other.run.state.job).toBeUndefined();
  });

  it("goes on without the page, which asks no more", async () => {
    const { run, asked } = await page({ "GET /jobs": { jobs: [running] }, "GET /jobs/2": running });
    run.detach();
    const before = asked.length;
    await vi.advanceTimersByTimeAsync(3 * runningWait);
    expect(asked.slice(before)).toEqual(Array(3).fill("r GET /jobs"));
  });

  it.each([
    ["the number is free", refusal("not_found")],
    ["another job has the number", { ...details, started: "2000-01-02T00:00:00Z" }],
  ])("is gone after a restart of gonn: %s", async (_, answer) => {
    const { run, answers } = await page({ "GET /jobs": { jobs: [running] }, "GET /jobs/2": running });
    answers["GET /jobs/2"] = answer;
    await vi.advanceTimersByTimeAsync(runningWait);
    expect(run.state).toMatchObject({ job: { state: "gone", results: running.results }, error: undefined });
  });

  it("throws why it could not start, or keeps that for the page", async () => {
    const { run } = await page({ "POST /expire": refusal("refused") });
    await expect(run.start("/expire")).rejects.toMatchObject({ code: "refused" });
    expect(run.state).toEqual({ job: undefined, starting: false, error: undefined });
    run.begin("/expire");
    await settled();
    expect(run.state).toMatchObject({ starting: false, error: { code: "refused" } });
  });

  it("waits while gonn is away", async () => {
    const { run, answers } = await page({ "GET /jobs": { jobs: [running] }, "GET /jobs/2": running });
    answers["GET /jobs/2"] = answers["GET /jobs"] = answers["GET /session"] = offline();
    await vi.advanceTimersByTimeAsync(60_000);
    expect(run.state).toMatchObject({ job: { state: "running" }, error: undefined });
    answers["GET /jobs/2"] = details;
    answers["GET /jobs"] = { jobs: [done] };
    answers["GET /session"] = full;
    await vi.advanceTimersByTimeAsync(10_000);
    expect(run.state.job?.state).toBe("done");
  });
});

it("a job has words, or the name of its action", () => {
  expect(jobTitle(drain)).toBe("Drain a buffer: b2");
  expect(jobTitle({ kind: "constructor", about: [] })).toBe("constructor");
  for (const name of Object.keys(jobNames)) {
    expect(actions).toContain(`"${name}":`);
  }
});
