// The way to gonn for one login. Two tabs of a browser share the cookie, so
// another user may log in in a second tab. Nothing of the first user may then
// reach the account of the second, and nothing of the second this page.
//
// What remains: a change is sent to the wrong account if the other login
// falls between the question whose session it is and the change itself, or if
// the change was already on its way or was sent as the page closed. And the
// browser must tell that this page lost the focus.

import { ApiError, type Api, type MarksRequest, type Session } from "./api";

export interface LineEvents {
  /** gonn answered, if only with an error. */
  reached(): void;
  missed(): void;
  /** The browser has the session of another user now. */
  otherUser(session: Session): void;
  /** gonn has told the session of this user again, which may have changed on another device. */
  session(session: Session): void;
}

const attempts = 4;
/** Seconds. A longer wait is for the reader to know, and the caller tells him. */
const longestRest = 5;
/** The reader waits for these in front of a form that is locked, or a page without rows. */
const hasty: readonly string[] = ["post", "cancel", "search", "thread"];
const writes: readonly string[] = ["marks", "subscribe", "saveSettings", "logout", "addRule", "changeRule", "deleteRule", "post", "cancel"];
const never = new Promise<never>(() => undefined);

type Call = (...args: never[]) => Promise<unknown>;

export class Line {
  /** The calls of gonn. Once the line has ended, none is made and none answers. */
  readonly api: Api;
  /** Set when the login is known. */
  username: string | undefined;
  /** Whether the reader is elsewhere, and may log in there. Then gonn is asked before each change. */
  away = false;
  private over = false;
  private unsure = false;
  private asking: Promise<Session> | undefined;

  constructor(
    private readonly calls: Api,
    private readonly events: LineEvents,
    private readonly sleep: (milliseconds: number) => Promise<void>,
  ) {
    this.api = Object.fromEntries(Object.keys(calls).map((name) => [name, (...args: never[]) => this.call(name, args)])) as unknown as Api;
  }

  end(): void {
    this.over = true;
  }

  /**
   * The session may be another one by now. Before the next change, gonn is
   * asked whose it is. Reading goes on, since a wrong answer is dropped then.
   */
  doubt(): void {
    this.unsure = true;
    this.asking = undefined;
  }

  /** A login has just said whose session it is. */
  trust(username: string): void {
    this.username = username;
    this.unsure = false;
    this.asking = undefined;
  }

  // Too many requests at once, and a busy server: gonn has done nothing of
  // the request, so it can be sent again whatever it is.
  private async call(name: string, args: never[]): Promise<unknown> {
    const closing = name === "marks" && (args as unknown as [MarksRequest, boolean?])[1] === true;
    for (let attempt = 1; ; attempt++) {
      if (this.over || (closing && this.away && this.unsure)) {
        return never; // A page that closes cannot wait for the answer.
      }
      try {
        if ((this.unsure || this.away) && writes.includes(name) && !closing) {
          await this.ask();
        }
        const answer = name === "session" ? await this.ask() : await (this.calls as unknown as Record<string, Call>)[name]!(...args);
        if (this.over) {
          return never;
        }
        this.events.reached();
        return answer;
      } catch (error) {
        if (this.over) {
          return never;
        }
        if (!(error instanceof ApiError)) {
          throw error;
        }
        if (error.code === "replaced") {
          throw error; // It tells nothing about gonn.
        }
        (error.offline ? this.events.missed : this.events.reached)();
        if (error.passing) {
          this.unsure = true; // Until the next attempt, somebody else may log in.
        }
        if (closing || attempt >= (hasty.includes(name) ? 2 : attempts) || error.retryAfter > longestRest || !["too_many_requests", "busy", "unavailable"].includes(error.code)) {
          throw error;
        }
        await this.sleep(Math.max(error.retryAfter, 1) * 1000 + attempt * 250);
      }
    }
  }

  private ask(): Promise<Session> {
    if (this.asking) {
      return this.asking;
    }
    const asking: Promise<Session> = this.calls.session().then((session) => {
      if (this.over) {
        return never;
      }
      if (this.username !== undefined && session.username !== this.username) {
        this.events.otherUser(session);
        return never;
      }
      if (this.asking === asking) {
        this.unsure = false;
      }
      if (this.username !== undefined) {
        this.events.session(session);
      }
      return session;
    }).finally(() => {
      if (this.asking === asking) {
        this.asking = undefined;
      }
    });
    this.asking = asking;
    return asking;
  }
}
