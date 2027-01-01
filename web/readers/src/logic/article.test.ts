import { describe, expect, it } from "vitest";
import example from "../../../../internal/readerapi/testdata/article.json";
import type { Article, Part } from "./api";
import { blocksOf, notesOf, piecesOf, sizeText, type Link } from "./article";

const parts = example.parts as Part[];

describe("blocks", () => {
  it("are those of gonn's example", () => {
    expect(blocksOf(parts)).toEqual([
      { kind: "quote", quotes: [{ level: 1, pieces: ["Which tea?"] }], lines: 1, long: false, deep: false },
      { kind: "text", pieces: ["Grüner."] },
      { kind: "signature", pieces: ["Jürgen"] },
      { kind: "attachment", number: 3, name: "tea.png", type: "image/png", size: 8, image: true },
    ]);
  });

  describe("of a quotation", () => {
    const quote = (level: number, lines: number): Part => ({ kind: "quote", level, text: Array(lines).fill("x").join("\n") });
    const shown = (...parts: Part[]) => blocksOf(parts).map((block) => block.kind === "quote" && [block.quotes.map(({ level }) => level), block.lines, block.long ? "folded" : "open"]);

    it("are one if it has up to eight lines", () => {
      expect(shown(quote(1, 1), quote(2, 4), quote(3, 2), quote(1, 1))).toEqual([[[1, 2, 3, 1], 8, "open"]]);
    });

    it("fold the levels below the first if it is longer", () => {
      expect(shown(quote(1, 1), quote(2, 1), quote(3, 5), quote(2, 1), quote(1, 1))).toEqual([[[1], 1, "open"], [[2, 3, 2], 7, "folded"], [[1], 1, "open"]]);
    });

    it("never fold the first level", () => {
      expect(shown(quote(1, 50))).toEqual([[[1], 50, "open"]]);
    });
  });

  it("fold quotations of more than eight levels on their own, however short, without the marks that are left in them", () => {
    const quote = (level: number, text: string): Part => ({ kind: "quote", level, text });
    expect(blocksOf([quote(8, "eight"), quote(9, "  nine"), quote(100, `${">".repeat(999_900)} many\n> > more\na > b`), quote(1, "one")])).toEqual([
      { kind: "quote", quotes: [{ level: 8, pieces: ["eight"] }], lines: 1, long: false, deep: false },
      { kind: "quote", quotes: [{ level: 9, pieces: ["  nine"] }, { level: 100, pieces: ["many\nmore\na > b"] }], lines: 4, long: true, deep: true },
      { kind: "quote", quotes: [{ level: 1, pieces: ["one"] }], lines: 1, long: false, deep: false },
    ]);
  });

  it("show an article inside an article, and only four types as images", () => {
    const inner: Part = { kind: "article", headers: [{ name: "subject", value: "Inner" }, { name: "From", value: "A" }], parts: [{ kind: "text", text: "t" }] };
    expect(blocksOf([inner])).toEqual([{ kind: "article", subject: "Inner", from: "A", date: "", blocks: [{ kind: "text", pieces: ["t"] }] }]);
    for (const [type, image] of [["image/svg+xml", false], ["text/html", false], ["IMAGE/JPEG", true]] as const) {
      expect(blocksOf([{ kind: "attachment", number: 1, type }])).toMatchObject([{ image }]);
    }
  });
});

it("notes are found in inner articles too", () => {
  const article = { ...example, cut: ["text"], parts: [{ kind: "article", parts: [{ kind: "text", text: "x", bidi: true, signed: true, unknownCharset: "x-strange" }] }] };
  expect(notesOf(article as unknown as Article)).toEqual({ bidi: true, signed: true, unknownCharsets: ["x-strange"], cut: true });
  expect(notesOf(example as unknown as Article)).toEqual({ bidi: false, signed: false, unknownCharsets: [], cut: false });
});

it.each([
  ["Subject", true], ["From", true], ["X-Other", false],
])("the note on the direction of writing is also for %s: %s", (name, shown) => {
  const headers = [{ name, value: "x", bidi: true }];
  const { bidi } = notesOf({ headers, parts: [] } as unknown as Article);
  const inner = notesOf({ headers: [], parts: [{ kind: "article", headers, parts: [] }] } as unknown as Article);
  expect([bidi, inner.bidi]).toEqual([shown, shown]);
});

describe("links", () => {
  const links = (text: string) => piecesOf(text).filter((piece): piece is Link => typeof piece !== "string").map(({ text }) => text);

  it("are found in the text, which stays whole", () => {
    const text = "See https://example.org/a_(b), (http://example.net/x?y=1#z). And https://example.org.";
    expect(links(text)).toEqual(["https://example.org/a_(b)", "http://example.net/x?y=1#z", "https://example.org"]);
    expect(piecesOf(text).map((piece) => (typeof piece === "string" ? piece : piece.text)).join("")).toBe(text);
  });

  it("are only of http and https", () => {
    expect(links("javascript:alert(1) data:text/html,x file:///etc/passwd mailto:a@example.org HTTPS://EXAMPLE.ORG/")).toEqual(["HTTPS://EXAMPLE.ORG/"]);
    expect(links("https:// http://[ https://%")).toEqual([]);
  });

  it("end where the text could lie about them", () => {
    expect(links('https://example.org/?q=<b>x</b>" https://example.org/‮gnp.exe')).toEqual(["https://example.org/?q=", "https://example.org/"]);
  });

  it("tell the real host if the text does not", () => {
    const host = (text: string) => (piecesOf(text)[0] as Link).host;
    expect(host("https://example.org/x")).toBeUndefined();
    expect(host("https://example.org@evil.example/")).toBe("evil.example");
    expect(host("https://ехample.org/")).toMatch(/^xn--.*\.org$/);
  });
});

it("sizes are short", () => {
  expect([8, 1536, 20480, 3 * 1024 * 1024].map(sizeText)).toEqual(["8 bytes", "1.5 KiB", "20 KiB", "3.0 MiB"]);
});
