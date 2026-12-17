import { useLayoutEffect, useRef } from "preact/hooks";
import type { App, State } from "../logic/app";
import { choices, type Asking, type ChoiceId } from "../logic/catchup";
import { texts } from "../logic/texts";
import { Choice } from "./rules";

/** The question before a very long menu. Arrows choose, and Space does it. */
export function AskingView({ app, asking }: { app: App; asking: Asking }) {
  const form = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => form.current!.querySelector<HTMLElement>("input:checked")?.focus(), [asking.group, asking.choice]);
  return (
    <div ref={form} id="asking" class="page asking">
      <Choice legend={texts.tooMany(asking.group, asking.unread)} name="catch-up" value={asking.choice} home disabled={asking.busy}
        options={choices.map((choice) => [choice, texts.choices[choice]] as const)} choose={(choice) => app.chooseCatchUp(choice)} />
      <p class="quiet">{texts.tooManyHelp}</p>
    </div>
  );
}

/** One decision for each group. */
export function CatchUpView({ app, state }: { app: App; state: State }) {
  const home = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => home.current?.focus(), []);
  const groups = app.catchUpGroups;
  const { choices: chosen, busy } = state.catchUp;
  const decisions = groups.map(({ name }) => chosen[name] ?? "leave");
  const same = decisions.every((choice) => choice === decisions[0]) ? decisions[0] : "";
  return (
    <div ref={home} class="page" role="group" aria-labelledby="title" tabIndex={-1} data-home>
      <p class="first-visit">{groups.length === 0 ? texts.catchUpNone : texts.catchUpIntro}</p>
      {groups.length > 1 && (
        <p class="catch-up-all">
          <label for="catch-up-all">{texts.catchUpAll}</label>
          <Decision id="catch-up-all" value={same} disabled={busy !== undefined} choose={(choice) => app.decideAll(choice)} />
        </p>
      )}
      <ul id="catch-up" class="groups">
        {groups.map(({ name, unread }) => (
          <li key={name} class="group catch-up" aria-busy={busy === name}>
            <label class="group-text" for={`decide-${name}`}>
              <bdi class="group-name">{name}</bdi>
              <span class="group-description quiet">{texts.unread(unread)}</span>
            </label>
            <Decision id={`decide-${name}`} value={chosen[name] ?? "leave"} disabled={busy !== undefined} choose={(choice) => app.decide(name, choice)} />
          </li>
        ))}
      </ul>
    </div>
  );
}

function Decision({ id, value, disabled, choose }: { id: string; value: ChoiceId | "leave" | "" | undefined; disabled: boolean; choose: (choice: ChoiceId | "leave") => void }) {
  return (
    <select id={id} class="field catch-up-choice" value={value ?? "leave"} disabled={disabled} onChange={(event) => choose(event.currentTarget.value as ChoiceId | "leave")}>
      {value === "" && <option value="">–</option>}
      <option value="leave">{texts.leaveAsIs}</option>
      {/* To show all is to leave it as it is. */}
      {choices.filter((choice) => choice !== "all").map((choice) => <option key={choice} value={choice}>{texts.choices[choice]}</option>)}
    </select>
  );
}
