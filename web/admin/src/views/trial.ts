import { useLayoutEffect, useMemo } from "preact/hooks";
import { useApp } from "../../../shared/views/use";
import type { Trial, Trying } from "../logic/trial";

/** The state of a Trial that lives as long as the view and as `on`. `ask` tells it what the fields have, after each render. */
export function useTrial<Question, Answer, T extends Trial<Question, Answer>>(make: () => T & Trial<Question, Answer>, on: readonly unknown[], ask: (trial: T) => void): Trying<Answer> {
  const trial = useMemo(make, on);
  useLayoutEffect(() => {
    trial.start();
    return () => trial.stop();
  }, [trial]);
  useLayoutEffect(() => ask(trial));
  return useApp(trial);
}
