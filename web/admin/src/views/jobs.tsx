import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { useApp } from "../../../shared/views/use";
import { counted, jobTitle } from "../logic/actions";
import type { App } from "../logic/app";
import { isRunning, jobKey, JobRun, type Job, type JobDetails } from "../logic/jobs";
import { addressOf } from "../logic/place";
import { clock, duration } from "../logic/time";
import { Problem } from "./problem";

const count = (number: number) => number.toLocaleString("en-GB");

function stateOf({ state, stopped_by }: Job): string {
  switch (state) {
    case "running": return stopped_by ? "Stopping" : "Running";
    case "done": return "Done";
    case "failed": return "Failed";
    case "stopped": return stopped_by ? `Stopped by ${stopped_by}` : "Stopped";
    case "gone": return "No longer known";
  }
}

/** A number with what it counts, or alone. */
function countOf(number: number, words: readonly [string, string] | undefined): string {
  return words ? `${count(number)} ${words[number === 1 ? 0 : 1]}` : count(number);
}

function progressOf({ kind, progress }: Job): string {
  if (!progress) {
    return "";
  }
  const { done, total } = progress;
  return total > 0 ? `${Math.min(Math.floor((100 * done) / total), 100)} %` : `${countOf(done, counted[kind]?.done)} so far`;
}

/** The line that every page has while a job runs or after one has ended. It is only for accounts with full access. */
export function JobsBar({ app }: { app: App }) {
  const { jobs = [], ended } = useApp(app.jobs);
  useLayoutEffect(() => {
    app.jobs.start();
    return () => app.jobs.stop();
  }, [app]);
  const running = jobs.filter(isRunning);
  const page = addressOf("/jobs");
  return (
    <section class={classes("jobs-bar", running.length + ended.length === 0 && "is-empty")} aria-label="Background jobs">
      {running.length > 0 && (
        <p class="jobs-line">
          <a class="link" href={page}>{running.length === 1 ? "1 job is running" : `${running.length} jobs are running`}</a>
          {running.map((job) => <span key={jobKey(job)} class="quiet"><bdi>{jobTitle(job)}</bdi>{job.progress && ` · ${progressOf(job)}`}</span>)}
        </p>
      )}
      <div class={classes(ended.length > 0 && "jobs-line is-ended")}>
        {/* It stays in the page, so that a screen reader hears each end, and only the new one. */}
        <div class="jobs-ended" role="status" aria-atomic="false">
          {ended.map((job) => (
            <p key={jobKey(job)} class="jobs-end">
              <bdi>{stateOf(job)}</bdi>: <bdi>{jobTitle(job)}</bdi>, started by <bdi>{job.by}</bdi>
            </p>
          ))}
        </div>
        {ended.length > 0 && (
          <>
            {running.length === 0 && <a class="link" href={page}>Look at the jobs</a>}
            <button class="button is-framed" onClick={() => {
              app.jobs.putAway();
              document.getElementById("title")?.focus(); // The button is gone.
            }}>Hide</button>
          </>
        )}
      </div>
    </section>
  );
}

/** One job: what, who, since when, how far, how it ended, and the button to stop it. */
export function JobView({ app, job, children }: { app: App; job: Job; children?: ComponentChildren }) {
  const [asked, setAsked] = useState(false);
  const [error, setError] = useState<unknown>();
  const title = useRef<HTMLHeadingElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  // The button goes with the end of the job. The focus must not go with it.
  const held = button.current !== null && button.current === document.activeElement;
  useLayoutEffect(() => {
    if (held && !button.current) {
      title.current?.focus();
    }
  });
  const { progress, failure } = job;
  const running = isRunning(job);
  const stopping = running && (asked || job.stopped_by !== undefined);
  const now = Date.now();
  const stop = async () => {
    setAsked(true);
    setError(undefined);
    try {
      await app.jobs.end(job);
    } catch (reason) {
      setAsked(false);
      setError(reason);
    }
  };
  return (
    <section class="job" aria-label={jobTitle(job)}>
      <h2 class="job-title" tabIndex={-1} ref={title}><bdi>{jobTitle(job)}</bdi></h2>
      <p class="job-text">
        <strong class={classes(job.state === "failed" && "error")}><bdi>{stopping ? "Stopping" : stateOf(job)}</bdi></strong>
        {running && progress && <> · {progress.total > 0 ? `${count(progress.done)} of ${count(progress.total)}, ` : ""}{progressOf(job)}</>}
        {job.result_count > 0 && <> · {countOf(job.result_count, counted[job.kind]?.results ?? ["result", "results"])}</>}
      </p>
      {running && progress && progress.total > 0 && (
        <progress class="job-progress" aria-label="Progress" max={progress.total} value={Math.min(progress.done, progress.total)} />
      )}
      {failure && <p class="job-text error"><bdi>{failure.text}</bdi></p>}
      {job.state === "gone" && <p class="job-text">gonn was started again, or the job ended more than an hour ago. The journal has its end.</p>}
      <p class="job-text quiet">
        Started by <bdi>{job.by}</bdi>, {clock(Date.parse(job.started), now)}
        {job.ended && `. Ended ${clock(Date.parse(job.ended), now)}, after ${duration((Date.parse(job.ended) - Date.parse(job.started)) / 1_000)}`}
      </p>
      <Problem error={error} />
      {running && job.can_stop && (
        // Not disabled while it stops, since that would take the focus away.
        <button ref={button} class="button is-framed job-stop" aria-disabled={stopping} onClick={() => !stopping && void stop()}>
          {stopping ? "Stopping…" : "Stop"}
        </button>
      )}
      {children && <div class="job-content">{children}</div>}
    </section>
  );
}

/**
 * A job of one kind on a page. `begin` starts one from a button, and `start` from a
 * Confirm. If one of the kind runs already, whoever started it, it is there from the
 * beginning. JobPanel shows it. `onEnd` is called when one ends that the page has seen
 * run, for what the page has to load again.
 *
 * With `about`, it is only about jobs for which `aboutOf` gives the same, and one of those
 * that has ended is there too. `aboutOf` must always be the same function.
 */
export function useJob<Result = unknown, Answer = unknown>(app: App, kind: string, { onEnd, about, aboutOf }: {
  onEnd?: () => void; about?: string; aboutOf?: (job: Job) => string | undefined;
} = {}): JobRun<Result, Answer> {
  const run = useMemo(() => new JobRun<Result, Answer>(app, kind, aboutOf && ((job) => aboutOf(job) === about)), [app, kind, about, aboutOf]);
  useApp(run);
  useLayoutEffect(() => {
    run.attach();
    return () => run.detach();
  }, [run]);
  const { job } = run.state;
  const ended = job && !isRunning(job) ? job.id : undefined;
  const seen = useRef(ended);
  useEffect(() => {
    if (ended !== undefined && ended !== seen.current) {
      onEnd?.();
    }
    seen.current = ended;
  }, [ended]);
  return run;
}

/** Shows the job of useJob, or why it could not start. The page draws the results and the answer itself, below. */
export function JobPanel<Result, Answer>({ app, run, children }: {
  app: App;
  run: JobRun<Result, Answer>;
  children?: (job: JobDetails<Result, Answer>) => ComponentChildren;
}) {
  const { job, error } = run.state;
  return (
    <>
      <Problem error={error} />
      {job && (
        <JobView key={jobKey(job)} app={app} job={job}>
          {children && (
            <>
              {children(job)}
              {job.result_count > job.results.length && job.results.length > 0 && (
                <p class="job-text quiet">These are the first {count(job.results.length)} results.</p>
              )}
            </>
          )}
        </JobView>
      )}
    </>
  );
}
