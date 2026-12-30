// Background jobs: which there are, which have just ended, and one that a page follows.
// gonn runs them, so they go on without this app.

import { ApiError } from "./api";
import type { App } from "./app";
import { Loader, type Loaded } from "./loader";

/** A job in the list of GET /jobs, and the answer to a call that starts one. */
export interface Job {
  /** gonn counts from 1 again after a restart. jobKey tells two jobs apart. */
  readonly id: number;
  /** The control action. jobTitle has words for it. */
  readonly kind: string;
  readonly about: readonly string[];
  /** What it was started with, for the kinds that show it. */
  readonly input?: unknown;
  readonly by: string;
  /** `gone` is not from gonn: it no longer knows a job that this app saw running. */
  readonly state: "running" | "done" | "failed" | "stopped" | "gone";
  readonly can_stop: boolean;
  /** Who stopped it. A job that still runs has been told to stop. */
  readonly stopped_by?: string;
  readonly started: string;
  readonly ended?: string;
  /** `total` is 0 if nobody knows it. */
  readonly progress?: { readonly done: number; readonly total: number };
  /** Also counts the results that gonn does not keep. */
  readonly result_count: number;
  readonly failure?: { readonly code: string; readonly text: string };
}

/** The answer of GET /jobs/{id}. */
export interface JobDetails<Result = unknown, Answer = unknown> extends Job {
  readonly results: readonly Result[];
  /** The reply of the action, once it is done. */
  readonly answer?: Answer;
}

interface JobList {
  readonly jobs: readonly Job[];
}

/** How long the app waits before it asks again, while a job runs and while none does. */
export const runningWait = 2_000;
export const idleWait = 30_000;

export const isRunning = (job: Job) => job.state === "running";
export const jobKey = ({ id, started }: Job) => `${started} ${id}`;

/** Something with a state that views show with useApp. */
class Kept<S> {
  private readonly listeners = new Set<() => void>();

  constructor(public state: S) {}

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  }

  protected set(change: Partial<S>): void {
    this.state = { ...this.state, ...change };
    for (const listener of [...this.listeners]) {
      listener();
    }
  }
}

export interface JobsState {
  /** The latest first. It is undefined before the first answer. */
  readonly jobs: readonly Job[] | undefined;
  /** Jobs whose end the user has not put away yet, the first first. */
  readonly ended: readonly Job[];
  readonly error: unknown;
}

/** More ends than this are not shown at once. The page with the jobs has all. */
const shownEnds = 5;
const nothing: JobsState = { jobs: undefined, ended: [], error: undefined };

/** The jobs of all accounts. It is App.jobs. */
export class Jobs extends Kept<JobsState> {
  private loader: Loader<JobList> | undefined;

  constructor(private readonly app: App) {
    super(nothing);
  }

  /** Begins to watch. What has ended before the first answer is no news, so a reload of the page tells nothing twice. */
  start(): void {
    const loader = this.loader = new Loader<JobList>(this.app, "/jobs", {
      byItself: true, every: (list) => (list?.jobs.some(isRunning) ? runningWait : idleWait),
    });
    loader.subscribe(() => this.take(loader.state));
    loader.start();
  }

  stop(): void {
    this.loader?.stop();
    this.loader = undefined;
    this.set(nothing);
  }

  /** Asks now, such as after a job was started. */
  async reload(): Promise<void> {
    await this.loader?.reload();
  }

  private take({ data, error, loading }: Loaded<JobList>): void {
    if (loading) {
      return;
    }
    const { jobs: before } = this.state;
    const jobs = data?.jobs;
    if (!before || !jobs || jobs === before) {
      this.set({ jobs, error });
      return;
    }
    const running = new Set(before.filter(isRunning).map(jobKey));
    const seen = new Set(before.map(jobKey));
    const present = new Set(jobs.map(jobKey));
    // A short one may never have been seen while it ran.
    const news = [
      ...before.filter((job) => isRunning(job) && !present.has(jobKey(job))).map((job): Job => ({ ...job, state: "gone" })),
      ...jobs.filter((job) => !isRunning(job) && (running.has(jobKey(job)) || !seen.has(jobKey(job)))).reverse(),
    ];
    this.set({ jobs, error, ended: news.length > 0 ? [...this.state.ended, ...news].slice(-shownEnds) : this.state.ended });
  }

  /** The user has seen the ends. */
  putAway(): void {
    this.set({ ended: [] });
  }

  /** Tells a job to stop. It may run on for a moment. */
  async end(job: Job): Promise<void> {
    const path = `/jobs/${job.id}`;
    // Not another job that has its number after a restart.
    const present = await this.app.get<Job>(path);
    if (jobKey(present) !== jobKey(job)) {
      throw new ApiError(404, "not_found", "This job ended when gonn was stopped.");
    }
    await this.app.change("DELETE", path);
    await this.reload();
  }
}

/** What App.change takes after its method: the path, the body and all that it may take later. */
type Call = Parameters<App["change"]> extends [unknown, ...infer Rest] ? Rest : never;

export interface JobRunState<Result, Answer> {
  /** The job that runs, or the last one that this page saw. */
  readonly job: JobDetails<Result, Answer> | undefined;
  /** Whether a start is on its way. */
  readonly starting: boolean;
  /** Why the job could not be started with `begin`, or could not be asked for. */
  readonly error: unknown;
}

/** A job of one kind on a page: starts it, and follows it to its end. In a view, use useJob. */
export class JobRun<Result, Answer> extends Kept<JobRunState<Result, Answer>> {
  private loader: Loader<JobDetails<Result, Answer>> | undefined;
  private leave: (() => void) | undefined;

  /** With `fits`, it is about those jobs of the kind only, and takes up the last one also if that has ended. */
  constructor(private readonly app: App, private readonly kind: string, private readonly fits?: (job: Job) => boolean) {
    super({ job: undefined, starting: false, error: undefined });
  }

  /** Takes up a job of the kind that is there already, such as after a reload of the page. */
  attach(): void {
    const look = () => {
      const job = this.app.jobs.state.jobs?.find((job) => job.kind === this.kind && (this.fits ? this.fits(job) : isRunning(job)));
      if (job && !this.state.job && !this.state.starting) {
        this.follow(job);
      }
    };
    this.leave = this.app.jobs.subscribe(look);
    look();
  }

  /** The page goes. The job does not. */
  detach(): void {
    this.leave?.();
    this.leave = undefined;
    this.loader?.stop();
    this.loader = undefined;
  }

  /** Starts a job with a POST, whose path and body are those of App.change. An error is thrown, as Confirm wants it. */
  async start(...call: Call): Promise<void> {
    this.set({ starting: true, error: undefined });
    try {
      const job = await this.app.change<Job>("POST", ...call);
      if (this.leave) {
        this.follow(job);
      }
      void this.app.jobs.reload();
    } finally {
      this.set({ starting: false });
    }
  }

  /** Does the same for a button. JobPanel shows the error. */
  begin(...call: Call): void {
    this.start(...call).catch((error: unknown) => this.set({ error }));
  }

  private follow(job: Job): void {
    this.loader?.stop();
    this.set({ job: { ...job, results: [] }, error: undefined });
    const loader = this.loader = new Loader<JobDetails<Result, Answer>>(this.app, `/jobs/${job.id}`, {
      byItself: true, every: () => (this.state.job && isRunning(this.state.job) ? runningWait : undefined),
    });
    loader.subscribe(() => {
      const { data, error, loading } = loader.state;
      if (loading) {
        return;
      }
      if ((error instanceof ApiError && error.code === "not_found") || (data && jobKey(data) !== jobKey(job))) {
        this.set({ job: { ...this.state.job!, state: "gone" }, error: undefined });
      } else {
        this.set({ job: data ?? this.state.job, error });
      }
    });
    loader.start();
  }
}
