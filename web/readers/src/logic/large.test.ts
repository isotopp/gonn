// Strangers write the texts and the headers. The browser shows nothing else
// while it goes through them, so that has to end soon, whatever is in them.
// And what is short must look as it always did.

import { describe, expect, it } from "vitest";
import type { Article, Part } from "./api";
import { blocksOf, piecesOf, trimmed } from "./article";
import { addressOf } from "./rules";
import { testApp } from "./testing";
import { mailOf, quoteOf } from "./write";

const articleOf = (from: string, text: string) =>
  ({ messageId: "<a@example.org>", groups: [], headers: [{ name: "From", value: from }], parts: [{ kind: "text", text }] }) as unknown as Article;

describe("a large text", () => {
  // On a quiet machine, each takes less than a tenth of a second.
  const most = 1000;
  const mib = 1 << 20;
  const texts: readonly (readonly [string, (length: number) => string])[] = [
    ["brackets after an address", (length) => `https://a.example/${")".repeat(length)}`],
    ["blanks", (length) => `x${" ".repeat(length)}x`],
    ["empty lines", (length) => `x${"\n".repeat(length)}x`],
    ["an open bracket and many @", (length) => `<${"@".repeat(length)}`],
    ["letters without @", (length) => "a".repeat(length)],
    ["words that are cut in a quotation", (length) => `${"e\u0301".repeat(2001)} `.repeat(length / 4003)],
  ];
  const uses: readonly (readonly [string, (text: string) => unknown])[] = [
    ["shown", (text) => blocksOf([{ kind: "text", text }])],
    ["quoted", (text) => quoteOf(articleOf("Anna <anna@example.org>", text))],
    ["mailed to", (text) => mailOf(articleOf(text, "x"))],
    ["looked through for an address", addressOf],
  ];

  // The small one comes first, so that a slow way fails before it takes for ever.
  it.each(texts.flatMap(([what, textOf]) => uses.map(([how, use]) => [what, how, textOf, use] as const)))("of %s is soon %s", (_what, _how, textOf, use) => {
    for (const length of [mib / 16, mib]) {
      const text = textOf(length);
      const began = performance.now();
      use(text);
      expect(performance.now() - began).toBeLessThan(most);
    }
  });

  it("of names of groups is soon compared with the groups of the site", () => {
    const { app } = testApp();
    app.set({ all: Array.from({ length: 20_000 }, (_, at) => ({ name: `local.group${at}`, description: "", posting: at === 7 ? "moderated" : "open", subscribed: false })) });
    const began = performance.now();
    expect(app.moderatedOf(`${"a,".repeat(mib / 16)}local.group7`)).toEqual(["local.group7"]);
    expect(performance.now() - began).toBeLessThan(most);
  });
});

/** The first form of each function. It took too long, but what it found was right. */
const model = {
  trimmed: (text: string) => text.replace(/^\n+|\s+$/g, ""),
  addressOf: (from: string) => /<([^<>\s]+@[^<>\s]+)>[^<>]*$/.exec(from)?.[1] ?? /[^\s<>()",]+@[^\s<>()",]+/.exec(from)?.[0] ?? "",
  withoutTail(found: string): string {
    for (;;) {
      const last = found.at(-1)!;
      const open = { ")": "(", "]": "[", "}": "{" }[last];
      const balanced = open !== undefined && found.split(open).length >= found.split(last).length;
      if (!/[.,;:!?'*_)\]}]/.test(last) || balanced) {
        return found;
      }
      found = found.slice(0, -1);
    }
  },
};

describe("a short text gives the same as with the first form", () => {
  /** Texts of these parts, the same in each run. */
  function* mixed(parts: readonly string[], count: number): Generator<string> {
    let seed = 1;
    const below = (most: number) => {
      seed = (seed * 48271) % 2147483647;
      return seed % most;
    };
    for (let i = 0; i < count; i++) {
      yield Array.from({ length: below(12) }, () => parts[below(parts.length)]).join("");
    }
  }

  it("without the empty lines around it", () => {
    const byHand = ["", "\n", " ", "\n\n x \n\n", " \n x", "\n \n", "x", "\u00a0x\u00a0", "\ufeffx\ufeff", "x\u200b", "x\u0085", "x\u2028\u2029", "\r\nx\r\n"];
    for (const text of [...byHand, ...mixed(["\n", " ", "\t", "\r", "\v", "\f", "\u00a0", "\u1680", "\u180e", "\u2003", "\u2028", "\u202f", "\u3000", "\ufeff", "\u200b", "x", "ü"], 20_000)]) {
      expect(trimmed(text), JSON.stringify(text)).toBe(model.trimmed(text));
    }
  });

  it("with the same end of an address", () => {
    const byHand = ["a_(b)", "a_(b))", "(a", "a)(", "a]", "[a]].", "{a}},", "a(b[c)]", "a'*_", "a)))(((", "((a)))", "a).)", "a.)", "?!"];
    for (const tail of [...byHand, ...mixed(["(", ")", "[", "]", "{", "}", ".", ",", ";", ":", "!", "?", "'", "*", "_", "a", "/", "ü", "😀"], 20_000)]) {
      const text = `https://a.example/${tail}`;
      const [link, ...rest] = piecesOf(text);
      const found = model.withoutTail(text);
      expect([link, ...rest], text).toEqual([expect.objectContaining({ text: found }), ...(found === text ? [] : [text.slice(found.length)])]);
    }
  });

  it("with the same address of the author", () => {
    const byHand = [
      "Anna <anna@example.org>", "anna@example.org (Anna)", "\"Doe, Anna\" <anna@example.org> (home)", "<a@b> <c@d>", "<a@b> <c>", "<a@b> c@d", "a@b <c@d", "a@b> c",
      "<a b@c>", "<@a>", "<a@>", "<@@@>", "<a@@>", "@", "@@", "@@@", "a@", "@a", "a@b@c", "x,a@b,c@d", "Anna", "", "<>", "<<a@b>>", "<a@b>>", "<a@b(c)>", "<a,b@c>", "a@b\u00a0c@d",
    ];
    for (const from of [...byHand, ...mixed(["<", ">", "@", "@", "a", "b.c", " ", "\u00a0", "(", ")", "\"", ",", "ü"], 40_000)]) {
      expect(addressOf(from), JSON.stringify(from)).toBe(model.addressOf(from));
    }
  });
});

it("a quotation has no empty lines around it", () => {
  const parts: Part[] = [{ kind: "text", text: "\n\n  a\n\nb \n \n" }];
  expect(quoteOf({ ...articleOf("Anna", ""), parts })).toBe("Anna wrote:\n>   a\n>\n> b\n\n");
});
