import { describe, expect, it } from "vitest";
import daemon from "../../../../internal/admission/group_find.go?raw";
import { pages } from "../pages";
import { matches } from "./filter";
import { removalText } from "./groups";
import { findPage, handbookOf, menuOf, type Page } from "./pages";
import { clock, duration } from "./time";

const chapters = Object.keys(import.meta.glob("../../../../docs/handbook/*.md"));

it("says what removing a group does as gonn does", () => {
  expect(daemon).toContain(`const removalText = \`${removalText}\``);
});

describe("the pages", () => {
  it("have an address of their own, and a chapter of the handbook that is there", () => {
    expect(new Set(pages.map(({ path }) => path)).size).toBe(pages.length);
    for (const { path, chapter } of pages) {
      expect(path).toMatch(/^\//);
      expect(chapters).toContain(`../../../../docs/handbook/${chapter}.md`);
    }
    expect(handbookOf("11-monitoring")).toBe("/handbooks/operator/handbook/11-monitoring");
    expect(handbookOf(undefined)).toBe("/handbooks/operator/");
  });

  it("begin with one for every account", () => {
    expect(findPage(pages, "/")?.page.access).toBe("read-only");
  });

  it("are in the menu if the account may open them, and not if they are about one thing", () => {
    const view = () => null;
    const some: Page[] = [
      { path: "/", title: "Overview", access: "read-only", view },
      { path: "/journal", title: "Journal", access: "full", view },
      { path: "/peers/:peer", title: ({ peer }) => `Peer ${peer}`, access: "read-only", view },
    ];
    expect(menuOf(some, "full").map(({ title }) => title)).toEqual(["Overview", "Journal"]);
    expect(menuOf(some, "read-only").map(({ title }) => title)).toEqual(["Overview"]);
    expect(findPage(some, "/peers/news.example")?.title).toBe("Peer news.example");
    expect(findPage(some, "/nothing")).toBeUndefined();
  });
});

it("a time span has its two largest units", () => {
  expect([0, 1, 59, 60, 3_661, 86_400, 273_900, 90_061].map(duration)).toEqual([
    "0 seconds", "1 second", "59 seconds", "1 minute", "1 hour 1 minute", "1 day", "3 days 4 hours", "1 day 1 hour",
  ]);
});

it("a time has its date if that is not today", () => {
  const now = new Date(2026, 11, 30, 14, 5, 9).getTime();
  expect(clock(now - 60_000, now)).toBe("14:04:09");
  expect(clock(now - 86_400_000, now)).toBe("29 Dec 2026, 14:05:09");
});

it("a filter wants all its words, in any place and case", () => {
  const row = ["news.Example", "paused"];
  expect(["", " ", "EXAMPLE", "paused news", "exa pau"].every((filter) => matches(filter, row))).toBe(true);
  expect(matches("example running", row)).toBe(false);
});
