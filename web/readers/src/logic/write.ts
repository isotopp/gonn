// Writing: answers and new threads. There is one text at a time. The browser
// keeps it for the user who writes it, until it is posted or discarded.

import { ApiError, type Article, type Identity, type PostRequest } from "./api";
import type { App } from "./app";
import { deepestQuote, headerOf, trimmed } from "./article";
import { addressOf } from "./rules";
import { endOfText, signatureOf, signed } from "./signature";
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
  /** Groups, subject and text as the app made them, to tell whether the reader has written anything. */
  readonly began: string;
  /** Where the author asked for answers, if that is not where his article is. */
  readonly asked?: "poster" | readonly string[] | undefined;
  /** Groups of the answered article that this site does not show to the reader. */
  readonly notHere?: readonly string[];
  /** The name and address that the form has shown him as his. */
  readonly known: Identity | null;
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

/** Stands in a quotation for what is left out. */
const leftOut = "[…]";

/**
 * The most UTF-16 units without a blank that a quotation takes. In a text field,
 * the time that WebKit needs for some of these runs grows with the square of
 * their length. Up to here it cannot be noticed. Addresses are shorter, and so
 * are paragraphs in Japanese, which has no blanks.
 */
const longestRun = 4000;

/** WebKit does not stop at U+FEFF, though it counts as a blank in a pattern. */
const runs = /[\S\uFEFF]+/g;

/** Where a run that is too long is cut: before a character that would be cut in two. Older browsers know only the two halves of a pair, and not what else belongs together. */
function endOfCut(run: string): number {
  if ("Segmenter" in Intl) {
    return new Intl.Segmenter().segment(run.slice(0, longestRun + 2)).containing(longestRun)!.index;
  }
  return /[\uDC00-\uDFFF]/.test(run.charAt(longestRun)) ? longestRun - 1 : longestRun;
}

/** A line without the rest of each run that is too long. It ends before a character that would be cut in two. */
function withoutLongRuns(line: string): string {
  return line.length <= longestRun ? line : line.replace(runs, (run) => {
    if (run.length <= longestRun) {
      return run;
    }
    return `${run.slice(0, endOfCut(run))} ${leftOut}`;
  });
}

/** The text of an article as a quotation, with the name of its author. Signatures stay out, and so do quotations that would be too deep for gonn, and the rest of a very long run without a blank. */
export function quoteOf(article: Article): string {
  let last = 0;
  let leaves = false;
  const lines = article.parts.flatMap(({ kind, level = 1, text = "" }) => {
    if (kind !== "text" && kind !== "quote") {
      return [];
    }
    const depth = kind === "quote" ? level + 1 : 1;
    if (depth > deepestQuote) {
      const first = !leaves;
      leaves = true;
      last = deepestQuote;
      return first ? [`${">".repeat(deepestQuote)} ${leftOut}`] : [];
    }
    leaves = false;
    const sign = ">".repeat(depth);
    // gonn takes out the blank line between a quotation and what is said to it.
    const gap = depth < last ? [sign] : [];
    last = depth;
    return [...gap, ...trimmed(text).split("\n").map((line) => `${sign} ${line}`.trimEnd())];
  });
  return `${withoutLongRuns(texts.wrote(nameOf(article)))}\n${lines.map(withoutLongRuns).join("\n")}\n\n`;
}

/** The author as readers see him: the name, or the address without one. */
export function nameOf({ headers }: Article): string {
  const from = headerOf(headers, "From");
  return from.replace(/<[^<>]*>\s*$/, "").trim().replace(/^"(.*)"$/, "$1") || addressOf(from) || from;
}

export function subjectOf(subject: string): string {
  return cut(`Re: ${subject.replace(/^\s*(?:(?:re|aw)(?:\[\d+\])?:\s*)+/i, "")}`, 500);
}

/** At most so many UTF-16 units, without half a character at the end. */
const cut = (text: string, most: number) => text.slice(0, most).replace(/[\uD800-\uDBFF]$/, "");

export const namesOf = (groups: string) => groups.split(/[\s,]+/).filter((name) => name !== "");

export function requestOf({ key, answers, groups, subject, text }: Pick<Writing, "key" | "answers" | "groups" | "subject" | "text">): PostRequest {
  return { key, ...(answers === undefined ? {} : { answers }), groups: namesOf(groups), subject: subject.trim(), text };
}

/** Mail programs take only short addresses, so a long quotation is cut. */
const longestMail = 1200;

/** Ends with a line, or in a long one with a word, if that leaves enough. */
function shorten(quote: string): string {
  const head = cut(quote, longestMail);
  const end = ["\n", " "].map((sign) => head.lastIndexOf(sign)).find((at) => at > longestMail / 2);
  return head.slice(0, end);
}

/** Opens an answer to the author in the mail program, if he gives an address. */
export function mailOf(article: Article): string | undefined {
  // A stranger wrote these fields. What is no plain address could name a second one.
  const address = ["Reply-To", "From"].map((name) => addressOf(headerOf(article.headers, name))).find(isAddress);
  if (address === undefined || /\.invalid$/i.test(address)) {
    return undefined;
  }
  const quote = quoteOf(article);
  const text = quote.length > longestMail ? `${shorten(quote)}\n> ${leftOut}\n\n` : quote;
  const subject = subjectOf(headerOf(article.headers, "Subject"));
  return `mailto:${encodeURIComponent(address).replace("%40", "@")}?subject=${encodeURIComponent(subject)}&body=${encodeURIComponent(text.replace(/\n/g, "\r\n"))}`;
}

function newKey(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  return btoa(String.fromCharCode(...bytes)).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

// ---------- the draft ----------

const beginOf = ({ groups, subject, text }: Pick<Writing, "groups" | "subject" | "text">) => `${groups}\n${subject}\n${text}`;
const nobody: Identity = { name: "", address: "" };
const sameIdentity = (a: Identity | null | undefined, b: Identity | null | undefined) => a?.name === b?.name && a?.address === b?.address;
const isEdited = ({ identity, known }: Writing) => identity !== undefined && !sameIdentity(identity, known ?? nobody);

/** Whether the reader has written anything. */
export function isTouched(writing: Writing | undefined): boolean {
  return writing !== undefined && (writing.busy || writing.again || isEdited(writing) || beginOf(writing) !== writing.began);
}

interface Kept {
  readonly username: string;
  readonly writing: Writing;
}

/** What the browser keeps, whoever wrote it. */
function keptIn(app: App): Kept | undefined {
  try {
    const kept = JSON.parse(app.ports.drafts.read() ?? "null") as Kept | null;
    return typeof kept?.username === "string" && typeof kept.writing?.text === "string" ? kept : undefined;
  } catch {
    return undefined; // Not from this version of the app.
  }
}

/**
 * Shows the text, and lets the browser keep it. Other tabs use the same
 * store: the text of another user stays there, and an untouched form takes
 * away only what was kept of itself.
 */
function put(app: App, writing: Writing | undefined): void {
  const { drafts } = app.ports;
  const { username } = app.mine.line;
  const present = app.state.writing;
  app.set({ writing });
  const kept = keptIn(app);
  const foreign = kept !== undefined && kept.username !== username;
  if (writing && isTouched(writing)) {
    app.mine.draftLost = foreign || !drafts.write(JSON.stringify({ username, writing: { ...writing, busy: false } }));
  } else {
    app.mine.draftLost = false;
    if (kept && !foreign && kept.writing.key === present?.key) {
      drafts.write(undefined);
    }
  }
}

/** The text that the browser keeps for this user. */
function keptFor(app: App, username: string | undefined): Writing | undefined {
  const kept = keptIn(app);
  return kept?.username === username ? kept?.writing : undefined;
}

/**
 * After each login: brings back the text of this user, also if he wrote it
 * in another tab. That of another one is deleted unseen.
 */
export function restoreDraft(app: App, username: string): void {
  const { writing } = app.state;
  const kept = keptFor(app, username);
  if (!kept && app.ports.drafts.read() !== undefined) {
    app.ports.drafts.write(undefined);
  }
  if (writing?.busy) {
    return;
  }
  if (writing && isTouched(writing) && (!kept || app.mine.draftLost)) {
    put(app, writing);
  } else if (kept) {
    app.set({ writing: kept });
  }
}

/** The login ends on this page, and its text with it. */
export function forgetDraft(app: App): void {
  const { username } = app.mine.line;
  if (username !== undefined && keptFor(app, username)) {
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
  const other = keptFor(app, app.mine.line.username);
  if (other) {
    app.set({ writing: { ...other, open: writing?.open ?? false } });
  }
}

function begin(app: App, writing: Pick<Writing, "answers" | "groups" | "subject" | "text" | "asked" | "notHere">): void {
  const { writing: mine, session } = app.state;
  // Another tab may have begun one of which this tab has not heard.
  const present = isTouched(mine) ? mine : keptFor(app, app.mine.line.username);
  if (present) {
    showForm(app, present);
    return app.say(present.busy ? texts.posting : texts.unfinished);
  }
  const known = session?.postIdentity ?? null;
  const made = { ...writing, text: signed(writing.text, signatureOf(app.state.settings)) };
  showForm(app, {
    ...made, key: newKey(), began: beginOf(made), open: true, busy: false, error: "", again: false, known,
    ...(known ? {} : { identity: nobody }),
  });
}

/** Opens the form, and asks gonn whose name the post will have. */
function showForm(app: App, writing: Writing): void {
  put(app, { ...writing, open: true });
  askAgain(app);
}

function askAgain(app: App): void {
  app.mine.api.session().catch((error: unknown) => app.failed(error, () => undefined));
  app.knowGroups();
}

/** Shows the text that waits. */
export function goOnWriting(app: App): void {
  const { writing } = app.state;
  if (writing) {
    showForm(app, writing);
  }
}

/**
 * gonn puts the name and address of the account on a post, as they are then.
 * If they are not those that the form has shown, the reader sees the new ones
 * first. Returns whether they were the same.
 */
export function followIdentity(app: App): boolean {
  const { writing, session } = app.state;
  const now = session?.postIdentity ?? null;
  if (!writing || sameIdentity(writing.known, now)) {
    return true;
  }
  if (isEdited(writing)) {
    put(app, { ...writing, known: now }); // What he enters replaces the other one.
    return true;
  }
  put(app, { ...writing, known: now, identity: now ? undefined : nobody, busy: false, error: now ? texts.identityChanged : texts.identityGone });
  return false;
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
    if (changes.groups !== undefined) {
      app.knowGroups();
    }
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
    showForm(app, present!);
    app.say(texts.unfinished);
    return false;
  }
  showForm(app, writing);
  return true;
}

// ---------- sending ----------

const plainAddress = /^[a-z0-9!#$%&'*+/=?^_`{|}~-]+(?:\.[a-z0-9!#$%&'*+/=?^_`{|}~-]+)*@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)*$/i;

// postIdentity.check in internal/readerapi/settings.go has the same rule and says why;
// testdata/rules/addresses.json there is for both.
export const isAddress = (address: string) => address.length <= 254 && address.indexOf("@") <= 64 && plainAddress.test(address);

function wrongAddress(address: string): string | undefined {
  return address === "" ? texts.needAddress : isAddress(address) ? undefined : texts.wrongAddress;
}

function missing({ groups, subject, text, identity }: Writing): string | undefined {
  return (identity && wrongAddress(identity.address.trim()))
    ?? (namesOf(groups).length === 0 ? texts.needGroup : subject.trim() === "" ? texts.needSubject : text.trim() === "" ? texts.needText
    : text.slice(0, endOfText(text)).trim() === "" ? texts.needTextAbove : undefined);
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
      sent = { ...sent, identity: undefined, known: postIdentity };
      put(app, { ...sent, open: app.state.writing?.open ?? false });
    } else {
      await api.session();
      if (!followIdentity(app)) {
        if (!app.state.writing?.open) {
          app.say(texts.postFailed(app.state.writing!.error));
        }
        return;
      }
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
    const identity = error.code === "no_post_identity" ? { identity: nobody, known: null } : {};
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
