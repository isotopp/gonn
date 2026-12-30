import { useLayoutEffect, useMemo, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { useApp } from "../../../shared/views/use";
import type { App } from "../logic/app";
import { patternProblem, PatternTrial, type PatternAnswer } from "../logic/patterns";
import { Field } from "./field";

/** How many groups are named before "Show more". */
const named = 5;

function useTrial(app: App, patterns: string, also?: string) {
  const trial = useMemo(() => new PatternTrial(app), [app]);
  useLayoutEffect(() => {
    trial.start();
    return () => trial.stop();
  }, [trial]);
  useLayoutEffect(() => trial.look(patterns, also), [trial, patterns, also]);
  return useApp(trial);
}

/** Says how many carried groups match both patterns, and which come first. */
export function BothPatterns({ app, patterns, also }: { app: App; patterns: string; also: string }) {
  const { answer, current, problem } = useTrial(app, patterns, also);
  return (
    <div class={classes("trial", !current && "is-old")}>
      <p class="trial-count" role="status">{problem || (answer && countText(answer))}</p>
      {answer?.valid && answer.count > 0 && <Groups answer={answer} />}
    </div>
  );
}

/** The question before patterns are saved. Its field then says what is wrong, also if it has the focus, and the button need not say it again. */
export interface PatternCheck {
  readonly problem: string;
  /** Whether gonn takes the patterns, as far as it can say. */
  passes(patterns: string): Promise<boolean>;
  clear(): void;
}

export function usePatternCheck(app: App): PatternCheck {
  const [problem, setProblem] = useState("");
  return {
    problem,
    passes: async (patterns) => {
      const found = await patternProblem(app, patterns);
      setProblem(found);
      return found === "";
    },
    clear: () => setProblem(""),
  };
}

/** A field for group patterns. While one types, it says how many carried groups they give, and which come first. */
export function PatternField({ app, check, label, hint = "Such as comp.*,!comp.test. A ! excludes groups.", empty, value, onInput }: {
  app: App; check?: PatternCheck; label: string; hint?: string; /** What no pattern means, if not no group. */ empty?: string; value: string; onInput: (value: string) => void;
}) {
  const { answer, current, problem } = useTrial(app, value);
  const [typing, setTyping] = useState(false);
  // What is wrong is an error only when the field is left: half a pattern is no mistake.
  const wrong = check?.problem || (current && !typing && answer?.valid === false ? answer.problem : undefined);
  return (
    <Field label={label} hint={hint} error={wrong}
      below={(
        <div class={classes("trial", !current && "is-old")}>
          <p class="trial-count" role="status">{value === "" && empty ? empty : problem || (answer && !wrong && countText(answer))}</p>
          {answer?.valid && answer.count > 0 && !(value === "" && empty) && <Groups answer={answer} />}
        </div>
      )}>
      {(input) => (
        <input {...input} autocomplete="off" autocapitalize="none" spellcheck={false} value={value}
          onFocus={() => setTyping(true)} onBlur={() => setTyping(false)} onInput={(event) => {
            check?.clear();
            onInput(event.currentTarget.value);
          }} />
      )}
    </Field>
  );
}

function countText({ valid, count }: PatternAnswer): string {
  if (!valid) {
    return "Not a complete pattern yet.";
  }
  return count === 0 ? "No group here matches." : count === 1 ? "1 group matches:" : `${count.toLocaleString("en")} groups match:`;
}

function Groups({ answer: { count, groups } }: { answer: PatternAnswer }) {
  const [all, setAll] = useState(false);
  const shown = all ? groups : groups.slice(0, named);
  return (
    <>
      <ul class="trial-groups quiet">{shown.map((group) => <li key={group}><bdi>{group}</bdi></li>)}</ul>
      {groups.length > named && (
        <button type="button" class="button is-framed" aria-expanded={all} onClick={() => setAll(!all)}>
          {all ? "Show fewer" : groups.length < count ? `Show the first ${groups.length}` : "Show all"}
        </button>
      )}
    </>
  );
}
