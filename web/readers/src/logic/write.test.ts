import { afterEach, describe, expect, it, vi } from "vitest";
import example from "../../../../internal/readerapi/testdata/post-request.json";
import type { Api, Article, PostRequest, Session } from "./api";
import { fakeSite, key, memory, offline, refusal, settled, testApp } from "./testing";
import { mailOf, quoteOf, requestOf, subjectOf } from "./write";

const ada: Session = { username: "ada", postIdentity: { name: "Ada", address: "ada@example.net" }, motd: null };
const bob: Session = { username: "bob", postIdentity: null, motd: null };

const article = (headers: Record<string, string> = {}, more: Partial<Article> = {}): Article => ({
  messageId: "<q@example.net>", groups: [{ group: "a", number: 1 }], answers: null,
  headers: Object.entries({ From: "Anna Baker <anna@example.net>", Subject: "Tea", Newsgroups: "a", ...headers }).map(([name, value]) => ({ name, value })),
  parts: [{ kind: "quote", level: 1, text: "Which?" }, { kind: "text", text: "Green.\n\nOr black." }, { kind: "signature", text: "Anna" }], ...more,
});

/** A gonn that files each key once, as the reference describes. */
function desk() {
  const filed = new Map<string, string>();
  const post = async (request: PostRequest) => {
    const { key, ...rest } = request;
    const body = JSON.stringify(rest);
    if (filed.has(key) && filed.get(key) !== body) {
      throw refusal("key_used", 409);
    }
    filed.set(key, body);
    return { messageId: `<${key}@news.example>`, result: "filed" as const };
  };
  return { filed, post };
}

async function site(api: Partial<Api> = {}, store = memory(), session = ada, hash = "#/group/a") {
  const gonn = fakeSite({ a: [1, 1], b: [1] });
  const test = testApp({ ...gonn.site, session: async () => session, article: async () => article(), ...api }, hash, store);
  await test.app.start();
  await settled();
  const press = async (...names: string[]) => {
    for (const name of names) {
      test.app.press(key(name), "page");
      await settled();
    }
  };
  const post = async () => {
    await test.app.post();
    await settled();
  };
  return { ...test, gonn, store, press, post, posts: () => test.api.post.mock.calls.map(([request]) => request) };
}

/** Reading the first article, with a text begun. */
async function writing(api: Partial<Api> = {}, store = memory()) {
  const test = await site(api, store);
  await test.press("a", " ", "F");
  test.app.changeWriting({ text: `${test.app.state.writing!.text}Mint!` });
  return test;
}

afterEach(() => void vi.useRealTimers());

describe("an answer", () => {
  it("quotes the text without the signature, and leaves room below", () => {
    expect(quoteOf(article())).toBe("Anna Baker wrote:\n>> Which?\n>\n> Green.\n>\n> Or black.\n\n");
  });

  it("has one Re:", () => {
    expect(["Tea", "Re: Tea", "RE: Aw: re[2]: Tea", "Reading"].map(subjectOf)).toEqual(["Re: Tea", "Re: Tea", "Re: Tea", "Re: Reading"]);
  });

  it("is gonn's example of a request", () => {
    const { followupTo: _, ...expected } = example;
    expect(requestOf({ key: example.key, answers: example.answers, groups: " local.talk, local.other ", subject: example.subject, text: example.text })).toEqual(expected);
  });

  it("goes to the groups, and the reader is back at the article", async () => {
    const { app, posts, post, store } = await writing();
    expect([app.screen, app.state.writing]).toEqual(["write", expect.objectContaining({ groups: "a", subject: "Re: Tea" })]);
    expect(app.state.writing!.key).toMatch(/^[\w-]{22}$/);
    await post();
    expect(posts()).toEqual([expect.objectContaining({ answers: "<q@example.net>", groups: ["a"], subject: "Re: Tea", text: expect.stringMatching(/black\.\n\nMint!$/) })]);
    expect([app.screen, app.shown, app.state.writing, store.value]).toEqual(["article", { group: "a", number: 1 }, undefined, undefined]);
    expect(app.state.message?.text).toBe("Posted to a");
  });

  it("warns if the author wants the answers elsewhere or by mail, and names groups that are not here", async () => {
    const open = async (headers: Record<string, string>, more: Partial<Article> = {}) => {
      const { app, press } = await site({ article: async () => article(headers, more) });
      await press("a", " ", "F");
      return app.state.writing!;
    };
    expect(await open({ Newsgroups: "a,b", "Followup-To": "b" })).toMatchObject({ groups: "b", asked: ["b"] });
    expect(await open({ Newsgroups: "a", "Followup-To": "a" })).toMatchObject({ groups: "a", asked: undefined });
    expect(await open({ "Followup-To": "poster" })).toMatchObject({ groups: "a", asked: "poster" });
    expect(await open({ Newsgroups: "a,far.away" })).toMatchObject({ groups: "a", notHere: ["far.away"] });
  });

  it("by mail goes to Reply-To before From", async () => {
    expect(mailOf(article({ "Reply-To": "box@example.net" }))).toMatch(/^mailto:box@example\.net\?subject=Re%3A%20Tea&body=Anna%20Baker%20wrote%3A%0D%0A/);
    expect(mailOf(article({ From: "Nobody <me@nowhere.invalid>" }))).toBeUndefined();
    const { press, mail } = await site();
    await press("a", " ", "R");
    expect(mail).toHaveBeenCalledWith(expect.stringContaining("mailto:anna@example.net?"));
  });
});

describe("a new thread", () => {
  it("is offered only where the reader may post", async () => {
    const { app, press, posts, post } = await site();
    await press("W");
    expect(app.state.writing).toMatchObject({ groups: "a", subject: "", text: "" });
    await post();
    expect([posts(), app.state.writing!.error]).toEqual([[], "The subject is missing."]);
    app.changeWriting({ subject: "Cake", text: "Who bakes?" });
    await post();
    expect(posts()[0]).toEqual({ key: expect.any(String), groups: ["a"], subject: "Cake", text: "Who bakes?" });
    const { site: api } = fakeSite({ a: [1] });
    const closed = await site({ groups: async () => ({ version: "1", groups: (await api.groups!()).groups.map((group) => ({ ...group, posting: "closed" as const })) }) });
    expect(closed.app.mayPost).toBe(false);
    await closed.press("W");
    expect(closed.app.state.writing).toBeUndefined();
  });
});

describe("the name and address", () => {
  it("are asked before the first post, and kept before it", async () => {
    const { app, press, post, api, posts } = await site({}, memory(), bob);
    await press("a", " ", "F");
    expect(app.state.writing!.identity).toEqual({ name: "", address: "" });
    await post();
    expect([app.state.writing!.error, posts()]).toEqual(["Enter an address such as name@example.net.", []]);
    app.changeWriting({ identity: { name: "Bob", address: "bob@example.net" } });
    await post();
    expect(api.saveSettings).toHaveBeenCalledWith({ "post-identity": { name: "Bob", address: "bob@example.net" } });
    expect([posts().length, app.state.session!.postIdentity]).toEqual([1, { name: "Bob", address: "bob@example.net" }]);
    await press("F");
    expect(app.state.writing!.identity).toBeUndefined();
  });

  it("can be changed later", async () => {
    const { app, api, post } = await writing();
    app.changeWriting({ identity: { name: "Ada L.", address: "ada@example.net" } });
    await post();
    expect(api.saveSettings).toHaveBeenCalledWith({ "post-identity": { name: "Ada L.", address: "ada@example.net" } });
  });

  it("refused by gonn, nothing is posted", async () => {
    const { app, press, post, posts } = await site({ saveSettings: (changes) => "post-identity" in changes ? Promise.reject(refusal("bad_request", 400)) : Promise.resolve() }, memory(), bob);
    await press("a", " ", "F");
    app.changeWriting({ identity: { name: "Bob", address: "bob@example.net" } });
    await post();
    expect([app.state.writing!.error, posts()]).toEqual(["Text of bad_request.", []]);
  });
});

describe("what goes wrong", () => {
  it.each(["group_refused", "post_refused", "not_found", "too_large", "post_limit", "mail_failed"])("%s shows gonn's reason and keeps text and key", async (code) => {
    const { app, api, post, posts } = await writing();
    const { text } = app.state.writing!;
    api.post.mockRejectedValueOnce(refusal(code, code === "post_limit" ? 429 : code === "mail_failed" ? 503 : 403));
    await post();
    expect(app.state.writing).toMatchObject({ error: `Text of ${code}.`, text, busy: false });
    await post();
    expect(posts()[0]!.key).toBe(posts()[1]!.key);
  });

  it("a lost answer never makes two posts, also after a reload", async () => {
    const { filed, post: file } = desk();
    const store = memory();
    const first = await writing({ post: async (request) => { await file(request); throw offline(); } }, store);
    await first.post();
    expect(first.app.state.writing!.error).toContain("only once");
    const second = await site({ post: file }, store);
    expect([second.app.screen, second.app.state.writing!.text]).toEqual(["write", first.app.state.writing!.text]);
    await second.post();
    expect([filed.size, second.posts()[0], store.value]).toEqual([1, first.posts()[0], undefined]);
  });

  it("a text changed after a lost answer is a second post only if the reader says so", async () => {
    const { filed, post: file } = desk();
    const { app, api, post } = await writing({ post: file });
    api.post.mockImplementationOnce(async (request) => { await file(request); throw offline(); });
    await post();
    app.changeWriting({ text: "Another text" });
    await post();
    expect([app.state.writing, filed.size]).toEqual([expect.objectContaining({ again: true, text: "Another text" }), 1]);
    await post();
    expect([app.state.writing, filed.size]).toEqual([undefined, 2]);
  });

  it("an unconfirmed mail to a moderator is told, and goes again only with a new key", async () => {
    const { app, api, post, posts } = await writing();
    api.post.mockRejectedValueOnce(refusal("unconfirmed", 409));
    await post();
    expect(app.state.writing).toMatchObject({ again: true, error: expect.stringContaining("not known") });
    await post();
    expect(posts()[0]!.key).not.toBe(posts()[1]!.key);
  });

  it("a post to a moderator says that it waits", async () => {
    const { app, post } = await writing({ post: async () => ({ messageId: "<m>", result: "mailed" }) });
    await post();
    expect(app.state.message?.text).toContain("moderator");
  });

  it("the end of the session keeps the text for the same user", async () => {
    const { app, api, post, posts } = await writing();
    api.post.mockRejectedValueOnce(refusal("no_session", 401));
    await post();
    expect([app.state.phase, app.state.writing!.busy]).toEqual(["login", false]);
    api.login.mockResolvedValueOnce(ada);
    await app.login("ada", "x");
    await settled();
    expect([app.screen, app.state.writing!.text.endsWith("Mint!")]).toEqual(["write", true]);
    await post();
    expect(posts().length).toBe(2);
  });

  it("the reader may go on reading while it is on its way", async () => {
    let answer: () => void = () => undefined;
    const { app, press, store } = await writing({ post: () => new Promise((resolve) => (answer = () => resolve({ messageId: "<m>", result: "filed" }))) });
    void app.post();
    await settled();
    app.changeWriting({ text: "too late" });
    expect(app.state.writing!.text).not.toBe("too late");
    app.closeWriting();
    await press("n");
    answer();
    await settled();
    expect([app.state.writing, store.value, app.state.message?.text]).toEqual([undefined, undefined, "Posted to a"]);
  });
});

describe("a draft", () => {
  it("waits when the reader goes back, and F brings it back instead of a second one", async () => {
    const { app, press } = await writing();
    const { text } = app.state.writing!;
    app.closeWriting();
    expect([app.screen, app.hasDraft]).toEqual(["article", true]);
    await press("F");
    expect([app.screen, app.state.writing!.text, app.state.message?.text]).toEqual(["write", text, "This text is not posted yet. Post it or discard it first."]);
  });

  it("without a word of the reader is none", async () => {
    const { app, press, store } = await site();
    await press("a", " ", "F");
    app.closeWriting();
    expect([app.state.writing, store.value, app.hasDraft]).toEqual([undefined, undefined, false]);
  });

  it("can be discarded, with undo", async () => {
    const { app, store } = await writing();
    const { text } = app.state.writing!;
    app.discardWriting();
    expect([app.screen, app.state.writing, store.value, app.state.message?.undo]).toEqual(["article", undefined, undefined, true]);
    app.undo();
    expect([app.screen, app.state.writing!.text]).toEqual(["write", text]);
    expect(store.value).toContain("Mint!");
  });

  it("that was discarded does not replace a newer one", async () => {
    const { app, press } = await writing();
    app.discardWriting();
    await press("F");
    app.changeWriting({ text: "Newer" });
    app.undo();
    expect([app.screen, app.state.writing!.text]).toEqual(["write", "Newer"]);
    app.closeWriting();
    app.discardWriting();
    app.undo();
    expect(app.state.writing!.text).toBe("Newer");
    app.changeWriting({ text: app.state.writing!.began.split("\n").slice(1).join("\n") });
    app.closeWriting();
    app.undo();
    expect(app.state.writing!.text).toContain("Mint!");
  });

  it("closes when the reader goes elsewhere, and waits there", async () => {
    const { app } = await writing();
    app.go({ screen: "groups" });
    expect([app.screen, app.hasDraft]).toEqual(["groups", true]);
    app.goOnWriting();
    expect(app.screen).toBe("write");
  });

  it("is asked for before a logout, and gone after it", async () => {
    const { app, api, store } = await writing();
    await app.logout();
    expect([app.state.dialog, api.logout.mock.calls.length]).toEqual(["logout", 0]);
    await app.logout(true);
    expect([app.state.phase, app.state.writing, store.value]).toEqual(["login", undefined, undefined]);
  });

  it("is never there for another user, after a reload or a login", async () => {
    const store = memory();
    const { app, api } = await writing({}, store);
    expect(store.value).toContain("Mint!");
    const other = await site({}, memory(store.value), bob);
    expect([other.app.state.writing, other.store.value]).toEqual([undefined, undefined]);
    api.article.mockRejectedValue(refusal("no_session", 401));
    app.closeWriting();
    app.peek({ group: "b", number: 1 });
    await settled();
    expect(app.state.phase).toBe("login");
    api.login.mockResolvedValueOnce(bob);
    await app.login("bob", "x");
    expect([app.state.writing, store.value]).toEqual([undefined, undefined]);
  });

  it("is not posted for another user who logged in in another tab", async () => {
    const { app, api, posts, post, store } = await writing();
    api.session.mockResolvedValue(bob);
    app.hidden();
    void post();
    await settled();
    expect([posts(), app.state.session?.username, app.state.writing, store.value]).toEqual([[], "bob", undefined, undefined]);
  });

  it("that another tab posted or discarded is gone here too", async () => {
    const { app, store } = await writing();
    store.value = undefined;
    app.draftChanged();
    expect([app.state.writing, app.screen]).toEqual([undefined, "article"]);
  });

  it("tells if the browser keeps nothing", async () => {
    const store = memory();
    store.write = (text) => text === undefined;
    const { app } = await writing({}, store);
    expect(app.unsent).toBe(true);
  });
});

describe("cancelling", () => {
  it("asks first, and then the article is gone", async () => {
    const { app, api, press } = await site({ article: async () => article({}, { canCancel: true }) });
    await press("a", "b", " ");
    expect(app.mayCancel).toBe(true);
    app.run("cancelArticle");
    expect([app.state.dialog, api.cancel.mock.calls.length]).toEqual(["cancel", 0]);
    api.article.mockRejectedValue(refusal("not_found", 404));
    await app.cancelArticle();
    await settled();
    expect(api.cancel).toHaveBeenCalledWith("<q@example.net>");
    expect([app.state.dialog, app.state.message?.text]).toEqual([undefined, "Your article is cancelled."]);
    expect(app.slot({ group: "a", number: 1 })?.status).toBe("gone");
  });

  it("says gonn's reason, and can be tried again", async () => {
    const { app, press } = await site({ article: async () => article({}, { canCancel: true }), cancel: () => Promise.reject(refusal("moderated", 403)) });
    await press("a", " ");
    app.run("cancelArticle");
    await app.cancelArticle();
    expect([app.state.message?.text, app.mayCancel]).toEqual(["Text of moderated.", true]);
  });
});
