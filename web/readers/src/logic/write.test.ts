import { afterEach, describe, expect, it, vi } from "vitest";
import addresses from "../../../../internal/readerapi/testdata/rules/addresses.json";
import example from "../../../../internal/readerapi/testdata/post-request.json";
import type { Api, Article, PostRequest, Session } from "./api";
import { fakeSite, key, memory, offline, refusal, settled, testApp } from "./testing";
import { isAddress, mailOf, quoteOf, requestOf, subjectOf } from "./write";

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

  it("leaves out what would be deeper than eight levels, and says so once for each place", () => {
    const quote = (level: number, text: string) => ({ kind: "quote" as const, level, text });
    const parts = [quote(7, "seven"), quote(8, "eight"), quote(100, ">>> many"), quote(1, "one"), quote(9, "nine"), { kind: "text" as const, text: "new" }];
    expect(quoteOf(article({}, { parts }))).toBe("Anna Baker wrote:\n>>>>>>>> seven\n>>>>>>>> […]\n>>\n>> one\n>>>>>>>> […]\n>\n> new\n\n");
  });

  describe("to a text without blanks", () => {
    /** The quotation of a text, without the line that names the author. */
    const quoted = (text: string, kind: "text" | "quote" = "text") => quoteOf(article({}, { parts: [{ kind, text }] })).replace("Anna Baker wrote:\n", "");

    it("quotes up to 4000 characters of it as they are", () => {
      const address = `https://a.example/${"b/".repeat(1000)}`;
      const japanese = "今日は良い天気です。".repeat(400);
      const spaced = `${"a".repeat(4000)} ${"b".repeat(4000)}\t${"c".repeat(4000)}\u3000d`;
      for (const line of [address, japanese, spaced, ")".repeat(4000), "word ".repeat(2000).trimEnd()]) {
        expect(quoted(line)).toBe(`> ${line}\n\n`);
      }
    });

    it("leaves out the rest of a longer one, says so, and goes on after it", () => {
      expect(quoted(`See ${")".repeat(4001)} there\nand here`)).toBe(`> See ${")".repeat(4000)} […] there\n> and here\n\n`);
      expect(quoted("a".repeat(100_000), "quote")).toBe(`>> ${"a".repeat(4000)} […]\n\n`);
    });

    it("does not take a blank without width for a blank", () => {
      expect(quoted(`${")".repeat(3000)}\ufeff${")".repeat(3000)}`)).toBe(`> ${")".repeat(3000)}\ufeff${")".repeat(999)} […]\n\n`);
    });

    it.each([["a surrogate pair", "😀"], ["a letter with its accent", "e\u0301"], ["a family", "👩‍👩‍👧"], ["a flag", "🇩🇪"]])("does not cut through %s", (_what, sign) => {
      const text = `x${sign.repeat(4000)}`;
      const whole = Math.floor(3999 / sign.length);
      expect(quoted(text)).toBe(`> x${sign.repeat(whole)} […]\n\n`);
    });

    it("is cut in a browser that cannot split a text into characters", () => {
      vi.stubGlobal("Intl", {});
      try {
        expect(quoted(")".repeat(5000))).toBe(`> ${")".repeat(4000)} […]\n\n`);
        expect(quoted(`x${"😀".repeat(4000)}`)).toBe(`> x${"😀".repeat(1999)} […]\n\n`);
      } finally {
        vi.unstubAllGlobals();
      }
    });

    it("cuts the name of its author the same way", () => {
      expect(quoteOf(article({ From: `${"A".repeat(5000)} <anna@example.net>` }, { parts: [] }))).toBe(`${"A".repeat(4000)} […] wrote:\n\n\n`);
    });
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

describe("the signature", () => {
  const signedSite = (api: Partial<Api> = {}, store = memory()) => site({ settings: async () => ({ "seen-intro": true, signature: "Ada\nLondon" }), ...api }, store);

  it("is below each new text, and goes out as the form has it", async () => {
    const { app, press, post, posts } = await signedSite();
    await press("W");
    expect(app.state.writing!.text).toBe("\n-- \nAda\nLondon");
    app.changeWriting({ subject: "Cake", text: "Who bakes?\n-- \nAda" });
    await post();
    expect(posts()[0]!.text).toBe("Who bakes?\n-- \nAda");
    await press("a", " ", "F");
    expect(app.state.writing!.text).toMatch(/^Anna Baker wrote:\n[^]*> Or black\.\n\n\n-- \nAda\nLondon$/);
  });

  it("alone is neither a draft nor a post", async () => {
    const { app, press, post, posts, store } = await signedSite();
    await press("W");
    app.closeWriting();
    expect([app.state.writing, store.value]).toEqual([undefined, undefined]);
    await press("W");
    app.changeWriting({ subject: "Cake", text: `${app.state.writing!.text}\nWho bakes?` });
    await post();
    expect([app.state.writing!.error, posts()]).toEqual([expect.stringContaining("above the line"), []]);
  });

  it("changed in the settings leaves a text that waits as it is, so that it is sent again unchanged", async () => {
    const { app, api, press, post, posts } = await signedSite();
    await press("W");
    app.changeWriting({ subject: "Cake", text: `Who bakes?${app.state.writing!.text}` });
    api.post.mockRejectedValueOnce(offline());
    await post();
    expect(app.changeSignature("Countess")).toBeUndefined();
    await settled();
    expect(api.saveSettings).toHaveBeenCalledWith({ signature: "Countess" });
    await post();
    expect(posts()[1]).toEqual(posts()[0]);
    await press("W");
    expect(app.state.writing!.text).toBe("\n-- \nCountess");
  });

  it("can be removed, and is refused if it is too large", async () => {
    const { app, api, press } = await signedSite();
    expect(app.changeSignature("1\n2\n3\n4\n5")).toContain("5 lines");
    expect(api.saveSettings).not.toHaveBeenCalled();
    expect(app.changeSignature(" \n")).toBeUndefined();
    await settled();
    expect(api.saveSettings).toHaveBeenCalledWith({ signature: null });
    await press("W");
    expect(app.state.writing!.text).toBe("");
  });
});

describe("the name and address", () => {
  it("may have the addresses that gonn takes", () => {
    expect(addresses.good.filter((address) => !isAddress(address))).toEqual([]);
    expect(addresses.bad.filter(isAddress)).toEqual([]);
  });

  it("may be of a site with a short host name", async () => {
    const { app, press, post, api, posts } = await site({}, memory(), bob);
    await press("a", " ", "F");
    app.changeWriting({ identity: { name: "Joe", address: "joe@intranet" } });
    await post();
    expect(api.saveSettings).toHaveBeenCalledWith({ "post-identity": { name: "Joe", address: "joe@intranet" } });
    expect(posts()).toHaveLength(1);
  });

  it("say why gonn does not take an address", async () => {
    const { app, press, post, api, posts } = await site({}, memory(), bob);
    await press("a", " ", "F");
    app.changeWriting({ identity: { name: "Joe", address: "a..b@example.org" } });
    await post();
    expect(app.state.writing!.error).toContain("A dot cannot be first, last or next to another");
    expect([api.saveSettings.mock.calls, posts()]).toEqual([[], []]);
  });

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
    api.session.mockResolvedValue({ ...bob, postIdentity: { name: "Bob", address: "bob@example.net" } });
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
    app.changeWriting({ text: app.state.writing!.began.split("\n").slice(2).join("\n") });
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

describe("drafts of several tabs and users", () => {
  const kept = (store: ReturnType<typeof memory>) => JSON.parse(store.value ?? "null")?.writing.text;

  it("an old tab leaves the text of the next user alone", async () => {
    const store = memory();
    const old = await site({}, store);
    const next = await site({}, store, bob);
    await next.press("W");
    next.app.changeWriting({ text: "Bob's" });
    old.api.session.mockResolvedValue(bob);
    old.app.hidden();
    old.app.shownAgain();
    await settled();
    expect([old.app.state.session?.username, kept(store)]).toEqual(["bob", "Bob's"]);
    next.app.draftChanged();
    expect(next.app.state.writing?.text).toBe("Bob's");
  });

  it("an old tab does not write over the text of the next user", async () => {
    const store = memory();
    const old = await site({}, store);
    await old.press("W");
    const next = await site({}, store, bob);
    await next.press("W");
    next.app.changeWriting({ text: "Bob's" });
    old.app.changeWriting({ text: "Ada's" });
    expect([kept(store), old.app.unsent]).toEqual(["Bob's", true]);
  });

  it("a new form does not delete the text of another tab", async () => {
    const store = memory();
    const first = await site({}, store);
    const second = await site({}, store);
    await second.press("W");
    second.app.changeWriting({ text: "Second" });
    await first.press("W");
    expect([kept(store), first.app.state.writing?.text]).toEqual(["Second", "Second"]);
    expect(first.app.state.message?.text).toContain("not posted yet");
  });

  it("closing an untouched form does not delete the text of another tab", async () => {
    const store = memory();
    const first = await site({}, store);
    await first.press("W");
    const second = await site({}, store);
    await second.press("W");
    second.app.changeWriting({ text: "Second" });
    first.app.closeWriting();
    expect(kept(store)).toBe("Second");
  });

  it("a new login of the same user finds the text of another tab", async () => {
    const store = memory();
    const first = await site({}, store);
    first.api.groups.mockRejectedValueOnce(refusal("no_session", 401));
    first.app.go({ screen: "groups" });
    await settled();
    expect(first.app.state.phase).toBe("login");
    const second = await site({}, store);
    await second.press("W");
    second.app.changeWriting({ text: "Second" });
    first.api.login.mockResolvedValueOnce(ada);
    await first.app.login("ada", "x");
    expect(first.app.state.writing?.text).toBe("Second");
  });

  it("a name or groups alone are something written", async () => {
    const { app, press, store } = await site({}, memory(), bob);
    await press("W");
    expect(app.hasDraft).toBe(false);
    app.changeWriting({ identity: { name: "Bob", address: "" } });
    expect([app.hasDraft, store.value !== undefined]).toEqual([true, true]);
    app.changeWriting({ identity: { name: "", address: "" } });
    expect(app.hasDraft).toBe(false);
    app.changeWriting({ groups: "a, b" });
    expect(app.hasDraft).toBe(true);
  });
});

describe("a name that was changed elsewhere", () => {
  const other = { ...ada, postIdentity: { name: "Countess", address: "c@example.net" } };

  it("is shown when the form opens", async () => {
    const { app, api, press } = await site();
    api.session.mockResolvedValue(other);
    await press("W");
    expect(app.state.session?.postIdentity).toEqual(other.postIdentity);
  });

  it("is shown before the post, which goes out only with another press", async () => {
    const { app, api, press, post, posts } = await site();
    await press("W");
    app.changeWriting({ subject: "Cake", text: "Who?" });
    api.session.mockResolvedValue(other);
    await post();
    expect(posts()).toEqual([]);
    expect(app.state.writing).toMatchObject({ busy: false, text: "Who?", error: expect.stringContaining("changed") });
    expect(app.state.session?.postIdentity).toEqual(other.postIdentity);
    await post();
    expect(posts()).toHaveLength(1);
  });

  it("that is gone is asked for again", async () => {
    const { app, api, press, post, posts } = await site();
    await press("W");
    app.changeWriting({ subject: "Cake", text: "Who?" });
    api.session.mockResolvedValue({ ...ada, postIdentity: null });
    await post();
    expect([posts(), app.state.writing?.identity]).toEqual([[], { name: "", address: "" }]);
  });

  it("while a text waits for a login is shown after it", async () => {
    const { app, api, store } = await writing();
    const next = await site({}, memory(store.value), other);
    expect([app.state.session?.postIdentity?.name, next.app.state.writing?.error]).toEqual(["Ada", expect.stringContaining("changed")]);
    expect(api.post).not.toHaveBeenCalled();
  });

  it("without a connection nothing is posted", async () => {
    const { app, api, press, post, posts } = await site();
    await press("W");
    app.changeWriting({ subject: "Cake", text: "Who?" });
    api.session.mockRejectedValueOnce(offline());
    await post();
    expect([posts(), app.state.writing?.busy]).toEqual([[], false]);
  });
});

it("a busy gonn does not lock the form, and its reason shows", async () => {
  const { app, api, post, posts } = await writing();
  api.post.mockRejectedValue(refusal("unavailable", 503, 60));
  await post();
  expect([posts().length, app.state.writing?.busy, app.state.writing?.error]).toEqual([1, false, "Text of unavailable."]);
});

describe("mail", () => {
  it("goes to one address only", () => {
    expect(mailOf(article({ "Reply-To": "<a@x.org,victim@y.org>" }))).toMatch(/^mailto:anna@example\.net\?/);
    expect(mailOf(article({ From: "<a@x.org,victim@y.org>" }))).toBeUndefined();
  });

  it("goes to the addresses that gonn takes for posts", () => {
    expect(mailOf(article({ From: "Joe <joe@intranet>" }))).toMatch(/^mailto:joe@intranet\?/);
    expect(mailOf(article({ From: "A <a..b@example.org>" }))).toBeUndefined();
  });

  it("has a part of a first paragraph that is too long", () => {
    const body = (text: string) => decodeURIComponent(mailOf(article({}, { parts: [{ kind: "text", text }] }))!.split("&body=")[1]!);
    expect(body("word ".repeat(400)).length).toBeGreaterThan(1000);
    expect(body("😀".repeat(900)).length).toBeGreaterThan(1000);
    expect(body(`x${"😀".repeat(900)}`).length).toBeGreaterThan(1000);
  });

  it("cuts no character of a long subject in half", () => {
    const long = `${"x".repeat(495)}😀😀😀`;
    expect(() => encodeURIComponent(subjectOf(long))).not.toThrow();
    expect(() => encodeURIComponent(subjectOf(`x${long}`))).not.toThrow();
  });
});

it("a moderator is named for a group that the reader has not subscribed to", async () => {
  const { app, press } = await site({ allGroups: async () => [{ name: "far.review", description: "", posting: "moderated", subscribed: false }] });
  await press("W");
  app.changeWriting({ groups: "a, far.review" });
  await settled();
  expect(app.moderatedOf(app.state.writing!.groups)).toEqual(["far.review"]);
});
