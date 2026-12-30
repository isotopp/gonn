import { expect, it } from "vitest";
import actions from "../../../../internal/adminapi/examples/actions.json";
import { areas, wordsFor } from "./actions";

const named = areas.flatMap((area) => Object.keys(area.actions));
const texts = areas.flatMap((area) => Object.values(area.actions));

it("each action that the journal can have has words, and no other", () => {
  expect(actions.filter((action) => !wordsFor(action)), "actions without words in actions.ts").toEqual([]);
  expect(named.filter((action) => !actions.includes(action)), "words for actions that gonn does not have").toEqual([]);
  expect(named).toHaveLength(new Set(named).size);
  expect(wordsFor("constructor")).toBeUndefined();
});

it("the words tell the actions apart, and are no technical names", () => {
  expect(new Set(texts).size).toBe(texts.length);
  expect(texts.filter((text) => !/^[A-Z][a-z']+ [a-z]/.test(text) || /\w\.\w/.test(text))).toEqual([]);
});
