// Changes of the subscribed groups on their way to gonn: one after the other,
// each on the list that the last answer had.

import { ApiError, type Subscriptions } from "./api";
import { applyEdit, type Edit } from "./groups";

export interface SubscriptionEvents {
  /** Nothing is on its way any more, and gonn's list is the one to show. */
  done(): void;
  /** gonn did not take a change. It and those after it are dropped. */
  refused(error: ApiError): void;
  /** The session has ended; `resume` goes on after the login. */
  sessionEnded(error: ApiError): void;
}

export class SubscriptionQueue {
  private readonly edits: Edit[] = [];
  private present: Subscriptions | undefined;
  private sending = false;
  private idle: (() => void)[] = [];

  constructor(
    private readonly send: (list: Subscriptions) => Promise<Subscriptions>,
    private readonly events: SubscriptionEvents,
  ) {}

  get empty(): boolean {
    return this.edits.length === 0;
  }

  /** `present` is the list before the edit, with its version. Only the first edit of several needs it. */
  push(edit: Edit, present: Subscriptions): void {
    if (this.empty) {
      this.present = present;
    }
    this.edits.push(edit);
    this.resume();
  }

  resume(): void {
    if (!this.sending && !this.empty) {
      void this.run();
    }
  }

  /** Ends when all was sent, or waits for a login. */
  async settled(): Promise<void> {
    if (this.sending) {
      await new Promise<void>((resolve) => this.idle.push(resolve));
    }
  }

  private async run(): Promise<void> {
    this.sending = true;
    let ended: ApiError | undefined;
    try {
      while (this.edits[0]) {
        this.present = await this.change(this.present!, this.edits[0]);
        this.edits.shift();
      }
    } catch (error) {
      if (!(error instanceof ApiError)) {
        throw error;
      }
      if (error.code === "no_session") {
        ended = error;
      } else {
        this.edits.length = 0;
        this.events.refused(error);
      }
    } finally {
      this.sending = false;
      this.idle.splice(0).forEach((resolve) => resolve());
    }
    if (ended) {
      this.events.sessionEnded(ended);
    } else {
      this.events.done();
    }
  }

  /** Another device may have changed the list meanwhile. Then the edit is made on that one. */
  private async change(present: Subscriptions, edit: Edit): Promise<Subscriptions> {
    for (let attempt = 1; ; attempt++) {
      try {
        return await this.send({ version: present.version, groups: applyEdit(present.groups, edit) });
      } catch (error) {
        if (!(error instanceof ApiError) || error.code !== "changed" || !error.present || attempt >= 5) {
          throw error;
        }
        present = error.present as Subscriptions;
      }
    }
  }
}
