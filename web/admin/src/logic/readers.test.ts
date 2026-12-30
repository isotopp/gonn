import { expect, it } from "vitest";
import command from "../../../../cmd/gonn/reader_commands.go?raw";
import handbook from "../../../../docs/handbook/10-readers.md?raw";
import names from "../../../../internal/password/testdata/usernames.json";
import { limitProblem, limitToSend, nameProblem, ownLimitsText, pathOf, removed, sessionsEnd, siteLimitsText } from "./readers";

it("what is lost is said in the words of the command and the handbook", () => {
  expect(command).toContain(`Remove reader %s and ${removed}`);
  expect(handbook).toContain(sessionsEnd);
});

it("a name may have what gonn takes, and is one part of the address", () => {
  for (const name of ["alice", "a", "a/b?c%#", "<img>", "~!", "x".repeat(255)]) {
    expect([name, nameProblem(name)]).toEqual([name, ""]);
  }
  for (const name of ["", ".", "..", "a b", "a:b", "ü", "a\n", "x".repeat(256)]) {
    expect([name, nameProblem(name) !== ""]).toEqual([name, true]);
  }
  expect(pathOf("a/b?c%#")).toBe("/reader-accounts/a%2Fb%3Fc%25%23");
});

it("an account may have the names that gonn takes, but for two that browsers take out of an address", () => {
  expect(names.good.filter((name) => nameProblem(name) !== "")).toEqual([]);
  expect([...names.bad, ...names.goodButNotInTheBrowser].filter((name) => nameProblem(name) === "")).toEqual([]);
});

it("limits: nothing is the site's, 0 is none, and what is the same is left alone", () => {
  expect([["", undefined], ["", 5], [" 7 ", 5], ["5", 5], ["0", undefined], ["0", 0], ["007", 5]].map(([text, present]) => limitToSend(text as string, present as number | undefined)))
    .toEqual(["", "site", "7", "", "0", "", "7"]);
  expect(["", "0", " 60 "].map(limitProblem)).toEqual(["", "", ""]);
  expect(["-1", "1.5", "x", "1e3", "9999999999"].filter((text) => limitProblem(text) === "")).toEqual([]);
});

it("limits have words", () => {
  expect(ownLimitsText({})).toBe("");
  expect(ownLimitsText({ posts_per_hour: 3000, moderated_posts_per_hour: 0 })).toBe("posts: 3,000, to moderators: no limit");
  expect(siteLimitsText({ posts_per_hour: 0, moderated_posts_per_hour: 10 })).toBe("any number of posts an hour, and at most 10 to moderators");
});
