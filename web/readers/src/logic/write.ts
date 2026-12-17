// Writing: answers and new threads. There is one text at a time. The browser
// keeps it for the user who writes it, until it is posted or discarded.

import { ApiError, type Article, type Identity, type PostRequest } from "./api";
import type { App } from "./app";
import { headerOf } from "./article";
import { addressOf } from "./rules";
import { texts } from "./texts";

export interface Writing {
  /** The same for each attempt to send this post, so that gonn files it once. */
  readonly key: string;
  /** The Message-ID of the article that this one answers. */
  readonly answers?: string;
  /** Names with commas between them, as the reader sees them. */
  readonly groups: string;
  readonly subject: string;
  readonly text: string;
  /** Subject and text as the app made them, to tell whether the reader has written anything. */
  readonly began: string;
  /** Where the author asked for answers, if that is not where his article is. */
  readonly asked?: "poster" | readonly string[] | undefined;
  /** Groups of the answered article that this site does not show to the reader. */
  readonly notHere?: readonly string[];
  /** His name and address while he enters them. */
  readonly identity?: Identity | undefined;
  /** Whether the form shows, or the text waits. */
  readonly open: boolean;
  readonly busy: boolean;
  readonly error: string;
  /** This or an earlier text with the key may be out. The next attempt is another post. */
  readonly again: boolean;
}

/** Where the browser keeps the text. It is shared between tabs. */
export interface DraftStore {
  read(): string | undefined;
  /** Returns whether it worked. */
  write(text: string | undefined): boolean;
}

// ---------- text ----------

/** The text of an article as a quotation, with the name of its author. Signatures stay out. */
export function quoteOf(article: Article): string {
  let last = 0;
  const lines = article.parts.flatMap(({ kind, level = 1, text = "" }) => {
    if (kind !== "text" && kind !== "quote") {
      return [];
    }
    const depth = kind === "quote" ? level + 1 : 1;
    const sign = ">".repeat(depth);
    // gonn takes out the blank line between a quotation and what is said to it.
    const gap = depth < last ? [sign] : [];
    last = depth;
    return [...gap, ...text.replace(/^\n+|\s+$/g, "").split("\n").map((line) => `${sign} ${line}`.trimEnd())];
  });
  return `${texts.wrote(nameOf(article))}\n${lines.join("\n")}\n\n`;
}

/** The author as readers see him: the name, or the address without one. */
export function nameOf({ headers }: Article): string {
  const from = headerOf(headers, "From");
  return from.replace(/<[^<>]*>\s*$/, "").trim().replace(/^"(.*)"$/, "$1") || addressOf(from) || from;
}

export function subjectOf(subject: string): string {
  return `Re: ${subject.replace(/^\s*(?:(?:re|aw)(?:\[\d+\])?:\s*)+/i, "")}`.slice(0, 500);
}

const namesOf = (groups: string) => groups.split(/[\s,]+/).filter((name) => name !== "");

export function requestOf({ key, answers, groups, subject, text }: Pick<Writing, "key" | "answers" | "groups" | "subject" | "text">): PostRequest {
  return { key, ...(answers === undefined ? {} : { answers }), groups: namesOf(groups), subject: subject.trim(), text };
}

/** Mail programs take only short addresses, so a long quotation is cut. */
const longestMail = 1200;

/** Opens an answer to the author in the mail program, if he gives an address. */
export function mailOf(article: Article): string | undefined {
  const address = addressOf(headerOf(article.headers, "Reply-To")) || addressOf(headerOf(article.headers, "From"));
  if (!address || /\.invalid$/i.test(address)) {
    return undefined;
  }
  const quote = quoteOf(article);
  const text = quote.length > longestMail ? `${quote.slice(0, quote.lastIndexOf("\n", longestMail))}\n> […]\n\n` : quote;
  const subject = subjectOf(headerOf(article.headers, "Subject"));
  return `mailto:${encodeURIComponent(address).replace("%40", "@")}?subject=${encodeURIComponent(subject)}&body=${encodeURIComponent(text.replace(/\n/g, "\r\n"))}`;
}

function newKey(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

// ---------- the draft ----------

const beginOf = ({ subject, text }: Pick<Writing, "subject" | "text">) => `${subject}\n${text}`;

/** Whether the reader has written anything. */
export function isTouched(writing: Writing | undefined): boolean {
  return writing !== undefined && (writing.busy || writing.again || beginOf(writing) !== writing.began);
}

function put(app: App, writing: Writing | undefined): void {
  app.set({ writing });
  const username = app.mine.line.username;
  const kept = writing && isTouched(writing) ? JSON.stringify({ username, writing: { ...writing, busy: false } }) : undefined;
  app.mine.draftLost = !app.ports.drafts.write(kept) && kept !== undefined;
}

/** The text that the browser keeps for this user. */
function keptFor(app: App, username: string): Writing | undefined {
  try {
    const draft = JSON.parse(app.ports.drafts.read() ?? "null") as { username: string; writing: Writing } | null;
    return draft?.username === username && typeof draft.writing.text === "string" ? draft.writing : undefined;
  } catch {
    return undefined; // Not from this version of the app.
  }
}

/** Brings back the text of this user. That of another one is deleted unseen. */
export function restoreDraft(app: App, username: string): void {
  const writing = keptFor(app, username);
  if (writing) {
    app.set({ writing });
  } else {
    app.ports.drafts.write(undefined);
  }
}

/** Another tab has changed, posted or discarded the text. */
export function draftChanged(app: App): void {
  const { writing, phase } = app.state;
  if (phase !== "in" || writing?.busy) {
    return;
  }
  if (app.ports.drafts.read() === undefined) {
    if (isTouched(writing)) {
      app.set({ writing: undefined });
      app.say(texts.draftGone);
    }
    return;
  }
  const other = keptFor(app, app.mine.line.username!);
  if (other) {
    app.set({ writing: { ...other, open: writing?.open ?? false } });
  }
}

function begin(app: App, writing: Pick<Writing, "answers" | "groups" | "subject" | "text" | "asked" | "notHere">): void {
  const { writing: present, session } = app.state;
  if (present && isTouched(present)) {
    put(app, { ...present, open: true });
    return app.say(present.busy ? texts.posting : texts.unfinished);
  }
  put(app, {
    ...writing, key: newKey(), began: beginOf(writing), open: true, busy: false, error: "", again: false,
    ...(session?.postIdentity ? {} : { identity: { name: "", address: "" } }),
  });
}

export function followUp(app: App, article: Article): void {
  const list = (name: string) => namesOf(headerOf(article.headers, name));
  const [newsgroups, followup] = [list("Newsgroups"), list("Followup-To")];
  const here = article.groups.map(({ group }) => group);
  const poster = followup[0]?.toLowerCase() === "poster";
  const elsewhere = !poster && followup.length > 0 && [...followup].sort().join() !== [...newsgroups].sort().join();
  begin(app, {
    answers: article.messageId,
    groups: (poster || followup.length === 0 ? here : followup).join(", "),
    subject: subjectOf(headerOf(article.headers, "Subject")),
    text: quoteOf(article),
    asked: poster ? "poster" : elsewhere ? followup : undefined,
    notHere: poster || followup.length === 0 ? newsgroups.filter((group) => !here.includes(group)) : [],
  });
}

export function newThread(app: App, group: string): void {
  begin(app, { groups: group, subject: "", text: "" });
}

export function changeWriting(app: App, changes: Partial<Pick<Writing, "groups" | "subject" | "text" | "identity">>): void {
  const { writing } = app.state;
  if (writing && !writing.busy) {
    put(app, { ...writing, ...changes });
  }
}

/** Back to where the reader was. The text waits, if there is one. */
export function closeWriting(app: App): void {
  const { writing } = app.state;
  if (writing?.open) {
    put(app, isTouched(writing) ? { ...writing, open: false } : undefined);
  }
}

export function discardWriting(app: App): void {
  const { writing } = app.state;
  if (writing && !writing.busy) {
    if (isTouched(writing)) {
      app.record({ writing });
      put(app, undefined);
      app.say(texts.discarded, true);
    } else {
      put(app, undefined);
    }
  }
}

/** Brings a discarded text back, unless there is a newer one. */
export function undoDiscard(app: App, writing: Writing): boolean {
  const { writing: present } = app.state;
  if (isTouched(present)) {
    put(app, { ...present!, open: true });
    app.say(texts.unfinished);
    return false;
  }
  put(app, { ...writing, open: true });
  return true;
}

// ---------- sending ----------

const isAddress = (address: string) => /^[!-~]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+$/i.test(address);

function missing({ groups, subject, text, identity }: Writing): string | undefined {
  return identity && !isAddress(identity.address.trim()) ? texts.needAddress
    : namesOf(groups).length === 0 ? texts.needGroup : subject.trim() === "" ? texts.needSubject : text.trim() === "" ? texts.needText : undefined;
}

export async function post(app: App): Promise<void> {
  const { writing } = app.state;
  if (!writing || writing.busy) {
    return;
  }
  const lack = missing(writing);
  if (lack !== undefined) {
    return put(app, { ...writing, error: lack });
  }
  // The key is kept before the post goes out, so that a reload sends the same.
  let sent: Writing = { ...writing, key: writing.again ? newKey() : writing.key, again: false, busy: true, error: "" };
  put(app, sent);
  const { api } = app.mine;
  const fail = (changes: Partial<Writing>) => put(app, { ...sent, open: app.state.writing?.open ?? false, busy: false, ...changes });
  try {
    if (sent.identity) {
      const postIdentity = { name: sent.identity.name.trim(), address: sent.identity.address.trim() };
      await api.saveSettings({ "post-identity": postIdentity });
      app.set({ session: { ...app.state.session!, postIdentity } });
      sent = { ...sent, identity: undefined };
      put(app, { ...sent, open: app.state.writing?.open ?? false });
    }
    const { result } = await api.post(requestOf(sent));
    put(app, undefined);
    app.say(result === "mailed" ? texts.mailed : texts.posted(namesOf(sent.groups).join(", ")));
    app.mine.ahead.drop(namesOf(sent.groups));
  } catch (error) {
    if (!(error instanceof ApiError)) {
      throw error;
    }
    if (error.code === "no_session") {
      fail({ error: "" });
      return app.failed(error);
    }
    const again = error.code === "key_used" || error.code === "unconfirmed";
    const identity = error.code === "no_post_identity" ? { identity: { name: "", address: "" } } : {};
    const told = { key_used: texts.keyUsed, unconfirmed: texts.unconfirmed }[error.code] ?? (error.offline ? texts.postOffline : error.message);
    fail({ error: told, again, ...identity });
    if (!app.state.writing?.open) {
      app.say(texts.postFailed(told));
    }
  }
}

/** Takes back an article of the reader. Nothing can undo that. */
export async function cancelArticle(app: App, { messageId }: Article): Promise<void> {
  const { api, shelf } = app.mine;
  app.closeDialog();
  try {
    await api.cancel(messageId);
  } catch (error) {
    return app.failed(error, (why) => app.say(error instanceof ApiError && !error.offline ? error.message : why));
  }
  shelf.forget(messageId);
  app.say(texts.cancelled);
  if (app.shown && !shelf.get(app.shown)) {
    void app.showArticle(false);
  }
}
