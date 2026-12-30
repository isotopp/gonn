import { afterEach, beforeEach, expect, it, vi } from "vitest";
import examples from "../../../../internal/adminapi/examples/patterns.json";
import { probeWait } from "./app";
import { PatternTrial, typingPause } from "./patterns";
import { offline, refusal, settled, testApp } from "./testing";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

const answer = (count: number) => ({ valid: true, count, groups: [] });

async function trying(own: unknown) {
  const test = testApp({ "POST /patterns/try": own });
  await test.app.start();
  test.asked.length = test.bodies.length = 0;
  const trial = new PatternTrial(test.app);
  trial.start();
  trial.look("a.*");
  await settled();
  return { ...test, trial };
}

it("asks at once for what is there, and then after a pause in typing", async () => {
  const { trial, bodies } = await trying(examples[0]);
  expect(trial.state).toEqual({ answer: examples[0], current: true, problem: "" });
  for (const typed of ["b", "b.", "b.*"]) {
    trial.look(typed);
    await vi.advanceTimersByTimeAsync(typingPause - 1);
  }
  expect(trial.state).toEqual({ answer: examples[0], current: false, problem: "" });
  await vi.advanceTimersByTimeAsync(1);
  expect(trial.state.current).toBe(true);
  expect(bodies).toEqual([{ patterns: "a.*" }, { patterns: "b.*" }]);
});

it("never shows an older answer after a newer one", async () => {
  const waiting: ((answer: unknown) => void)[] = [];
  const { trial } = await trying(() => new Promise((done) => waiting.push(done)));
  trial.look("b.*");
  await vi.advanceTimersByTimeAsync(typingPause);
  waiting[1]!(answer(2));
  await settled();
  waiting[0]!(answer(1));
  await settled();
  expect(trial.state).toEqual({ answer: answer(2), current: true, problem: "" });
  // Nor one that comes while the next text has not been asked for.
  trial.look("c.*");
  await vi.advanceTimersByTimeAsync(typingPause);
  trial.look("d.*");
  waiting[2]!(answer(3));
  await settled();
  expect(trial.state).toEqual({ answer: answer(2), current: false, problem: "" });
});

it("says why there is no answer, and asks again when gonn is back", async () => {
  const { trial, answers } = await trying(refusal("busy"));
  expect(trial.state).toEqual({ answer: undefined, current: false, problem: refusal("busy").message });
  answers["POST /patterns/try"] = answers["GET /session"] = offline();
  trial.look("b.*");
  await vi.advanceTimersByTimeAsync(typingPause);
  expect(trial.state.problem).toBe("");
  answers["POST /patterns/try"] = answer(2);
  answers["GET /session"] = { name: "kris", access: "full" };
  await vi.advanceTimersByTimeAsync(probeWait);
  expect(trial.state).toEqual({ answer: answer(2), current: true, problem: "" });
});

it("asks nothing after its field has gone", async () => {
  const { trial, asked } = await trying(answer(1));
  trial.look("b.*");
  trial.stop();
  await vi.advanceTimersByTimeAsync(probeWait);
  expect(asked).toHaveLength(1);
});
