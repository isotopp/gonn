// The marks on their way to gonn: one request after the other, in order.

import { ApiError, type MarksAnswer, type MarksRequest } from "./api";
import { joinBatches, requestOf, type Batch } from "./marks";

/** How long a selection waits for the next one. */
const pause = 600;
const firstWait = 2_000;
const longestWait = 30_000;
/** gonn takes eight requests at once from a user. Three may still be on their way. */
const atClose = 5;

export interface OutboxEvents {
  /** Marks of `group` are in. `waiting` has the groups with marks that are still to be sent. */
  answered(answer: MarksAnswer, waiting: ReadonlySet<string>, group: string): void;
  /** gonn does not take these marks, now or later. */
  refused(batch: Batch, error: ApiError): void;
  /** The session has ended; `resume` goes on after the login. */
  sessionEnded(error: ApiError): void;
  changed(): void;
}

export class Outbox {
  private readonly batches: Batch[] = [];
  private sending = false;
  private paused = false;
  private timer: ReturnType<typeof setTimeout> | undefined;
  private wait = 0;
  private idle: (() => void)[] = [];

  constructor(
    private readonly send: (marks: MarksRequest, closing?: boolean) => Promise<MarksAnswer>,
    private readonly events: OutboxEvents,
  ) {}

  /** Whether the last attempt failed, so that marks wait for a better time. */
  get stuck(): boolean {
    return this.wait > 0;
  }

  get empty(): boolean {
    return this.batches.length === 0;
  }

  /** Whether marks wait for a better time or for a login. */
  get waiting(): boolean {
    return !this.empty && (this.stuck || this.paused);
  }

  /** Whether gonn does not know all marks of this group yet. */
  holds(group: string): boolean {
    return this.batches.some((batch) => batch.group === group);
  }

  push(batch: Batch, urgent = true): void {
    const last = this.batches.length - 1;
    if (last >= (this.sending ? 1 : 0) && this.batches[last]!.group === batch.group) {
      this.batches[last] = joinBatches(this.batches[last]!, batch);
    } else {
      this.batches.push(batch);
    }
    if (!this.sending && !this.stuck) {
      this.schedule(urgent ? 0 : pause);
    }
    this.events.changed();
  }

  /** Sends what waits now, such as when the connection is back. */
  flush(): void {
    if (!this.sending && !this.paused && !this.empty) {
      clearTimeout(this.timer);
      void this.run();
    }
  }

  resume(): void {
    this.paused = false;
    this.flush();
  }

  /** Ends when all was sent, or cannot be sent now. */
  async settled(): Promise<void> {
    if (!this.empty && !this.paused && (this.sending || !this.stuck)) {
      const done = new Promise<void>((resolve) => this.idle.push(resolve));
      this.flush();
      await done;
    }
  }

  /**
   * The page closes: sends all at once, in a way that outlives it. What was
   * on its way goes again, since its request may end with the page. Each
   * group gets one request, so that nothing overtakes a later mark. With more
   * groups than gonn takes requests, the others follow if the page lives on.
   */
  close(): void {
    const waiting = new Map<string, Batch>();
    for (const batch of this.batches) {
      const before = waiting.get(batch.group);
      waiting.set(batch.group, before ? joinBatches(before, batch) : batch);
    }
    const rest = [...waiting.values()];
    const next = (): void => {
      const batch = rest.shift();
      if (batch) {
        this.send(requestOf(batch), true).then(next, next);
      }
    };
    for (let i = 0; i < atClose; i++) {
      next();
    }
  }

  private schedule(after: number): void {
    clearTimeout(this.timer);
    if (after === 0) {
      this.flush();
    } else {
      this.timer = setTimeout(() => this.flush(), after);
    }
  }

  private release(): void {
    this.idle.splice(0).forEach((resolve) => resolve());
  }

  private async run(): Promise<void> {
    this.sending = true;
    const mine = this.batches;
    while (mine[0]) {
      const batch = mine[0];
      let failure: unknown;
      let answer: MarksAnswer | undefined;
      try {
        answer = await this.send(requestOf(batch));
      } catch (error) {
        failure = error;
      }
      if (failure instanceof ApiError && (failure.passing || failure.code === "no_session")) {
        this.sending = false;
        if (failure.code === "no_session") {
          this.paused = true;
          this.events.sessionEnded(failure);
        } else {
          this.wait = Math.min(longestWait, this.wait === 0 ? firstWait : this.wait * 2);
          this.schedule(this.wait);
          this.events.changed();
        }
        this.release();
        return;
      }
      mine.shift();
      this.wait = 0;
      if (answer) {
        this.events.answered(answer, new Set(mine.map(({ group }) => group)), batch.group);
      } else if (failure instanceof ApiError) {
        this.events.refused(batch, failure);
      } else {
        this.sending = false;
        throw failure;
      }
    }
    this.sending = false;
    this.events.changed();
    this.release();
  }
}
