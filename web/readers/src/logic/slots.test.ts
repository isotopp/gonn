import { expect, it } from "vitest";
import { Slots } from "./slots";
import { settled } from "./testing";

it("no more than the given number run at once, and the rest follow", async () => {
  const slots = new Slots(4);
  const running: (() => void)[] = [];
  for (let i = 0; i < 6; i++) {
    void slots.take().then((give) => running.push(give));
  }
  await settled();
  expect(running).toHaveLength(4);
  running[0]!();
  running[0]!(); // Twice is once.
  await settled();
  expect(running).toHaveLength(5);
  running.slice(1).forEach((give) => give());
  await settled();
  expect(running).toHaveLength(6);
});
