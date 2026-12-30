import { expect, it } from "vitest";
import list from "../../../../internal/adminapi/examples/control-messages.json";
import answer from "../../../../internal/adminapi/examples/control-results.json";
import { canApprove, decide, effectText, goneText, groupChanges, shellQuoted, signatureWords, visible, visiblePattern, type ControlMessages, type Waiting } from "./control";
import characters from "../../../../internal/articletext/testdata/visible.json";
import { offline, testApp } from "./testing";

const { messages } = list as ControlMessages;

it("has words for every state of a signature, and only one state is genuine", () => {
  const words = messages.map(({ state }) => signatureWords(state.signature.state));
  expect(words).toHaveLength(7);
  for (const { meaning } of words) {
    expect(meaning).not.toContain("does not know this state");
  }
  expect(new Set(words.map(({ label }) => label)).size).toBe(7);
  expect(messages.filter(({ state }) => signatureWords(state.signature.state).proof === "genuine").map(({ state }) => state.signature.state)).toEqual(["good signature"]);
  // The mark tells the kinds apart without a colour.
  expect(new Set(words.map(({ proof, mark }) => proof + mark))).toEqual(new Set(["genuine✓", "rejected✕", "unproven?", "unsigned–"]));
  expect(messages.filter(({ state }) => signatureWords(state.signature.state).mark === "–").map(({ state }) => state.signature.state)).toEqual(["unsigned"]);
  for (const state of ["bad signature", "Good signature", "constructor", ""]) {
    expect(signatureWords(state).proof).toBe("unproven");
  }
});

it("says what approving does", () => {
  expect(messages.map(({ state }) => effectText(state))).toEqual([
    "Changes de.talk: moderation, mail to the moderator", "Removes alt.old", "You choose its changes", "Adds comp.lang.zig",
    "Changes nothing", "Adds alt.flood", "Cannot be approved",
  ]);
  expect(messages.map(({ state }) => canApprove(state))).toEqual([true, true, false, true, true, true, false]);
  expect(groupChanges(undefined, { name: "a", moderated: false, description: "\u202eevil" })).toEqual([
    { field: "Moderation", before: "", after: "unmoderated" }, { field: "Description", before: "", after: "[U+202E]evil" },
  ]);
});

it("shows what acts without being seen, and leaves the scripts of the world alone", () => {
  expect(visible("a\u202eb\u2066c\u200b\u001b[1m\u0007\u{e0041}")).toBe("a[U+202E]b[U+2066]c[U+200B][U+001B][1m[U+0007][U+E0041]");
  const fine = "Grüße, שלום, می‌خواهم, 日本語, 👩‍👩‍👧\n\tand more";
  expect(visible(fine)).toBe(fine);
});

it.each(characters)("marks $about as gonn does", ({ text, shown }) => {
  expect(visible(text)).toBe(shown);
});

it("marks all of them in a pattern", () => {
  expect(visiblePattern("a\u00adb\u200dc❤\ufe0f\t\u3164")).toBe("a[U+00AD]b[U+200D]c❤[U+FE0F][U+0009][U+3164]");
});

it("quotes a Message-ID for a shell", () => {
  expect(shellQuoted("<a'$(b)`c`@example.org>")).toBe("'<a'\\''$(b)`c`@example.org>'");
});

const some = (count: number): Waiting[] => Array.from({ length: count }, (_, at) => ({ mark: `m${at}`, state: { ...messages[0]!.state, message_id: `<${at}@example.org>` } }));

it("sends the marks that the page showed, and has a result for each", async () => {
  const chosen = [5, 1, 3, 2].map((at) => messages[at]!);
  const { app, bodies } = testApp({ "POST /control-messages/approve": answer });
  await app.start();
  const { results } = await decide(app, "approve", chosen);
  expect(bodies.at(-1)).toEqual({ messages: chosen.map(({ mark, state }) => ({ message_id: state.message_id, mark })) });
  expect(results.map(({ message, done, text }) => [message.state.scope, done, text])).toEqual([
    ["alt.flood", true, ""],
    ["alt.old", false, goneText],
    ["comp.lang.zig", false, "Something else changed first, so nothing was done. Now approving it means: Changes comp.lang.zig: moderation, mail to the moderator."],
    ["de", false, "approving a checkgroups changes no group"],
  ]);
});

it("asks for many in parts, and stops at a part that fails as a whole", async () => {
  let calls = 0;
  const { app } = testApp({
    "POST /control-messages/ignore": (body: { messages: { message_id: string }[] }) =>
      ++calls === 2 ? offline() : { results: body.messages.map(({ message_id }) => ({ message_id, result: "done" })) },
  });
  await app.start();
  const { results } = await decide(app, "ignore", some(60));
  expect(calls).toBe(2);
  expect(results.map(({ done }) => done)).toEqual(some(60).map((_, at) => at < 25));
  expect(results.every(({ done, text }) => done || text !== "")).toBe(true);
});
