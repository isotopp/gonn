import { useLayoutEffect, useRef } from "preact/hooks";
import type { Rule } from "../logic/api";
import type { App, State } from "../logic/app";
import { authorOf, loadRules, type Draft } from "../logic/rules";
import { texts } from "../logic/texts";
import { dayOf } from "../logic/time";
import { classes } from "../../../shared/views/classes";
import { Dialog } from "../../../shared/views/dialog";
import { CommandButton } from "./command";
import { useCursor } from "./groups";

/** The dialogue behind K. Enter takes what it offers, from each of its fields. */
export function RuleView({ app, draft }: { app: App; draft: Draft }) {
  const form = useRef<HTMLFormElement>(null);
  useLayoutEffect(() => form.current!.querySelector<HTMLElement>(draft.typed === undefined ? "input:checked" : "#rule-value")?.focus(), []);
  const author = authorOf(app, draft) || draft.from;
  const fields = { thread: texts.ruleThread(draft.subject || draft.root), subject: texts.ruleSubject(draft.subject), author: texts.ruleAuthor(author) };
  const days = draft.rule ? ["keep" as const, 7, 30, 365, null] : [7, 30, 365, null];
  const daysText = (days: Draft["days"]) => texts.days(days, draft.rule?.expires ? dayOf(draft.rule.expires) : "");
  return (
    <Dialog id="rule" title={draft.rule ? texts.ruleChangeTitle : draft.typed !== undefined ? texts.newRule : texts.ruleTitle} onClose={() => app.closeDialog()}>
      <form ref={form} class="rule-form" onSubmit={(event) => {
        event.preventDefault();
        void app.makeRule();
      }}>
        <Choice legend={texts.ruleEffect} name="effect" value={draft.effect} options={[["hide", texts.ruleHide], ["select", texts.ruleSelect]]} choose={(effect) => app.changeDraft({ effect })} />
        {draft.rule ? <p class="rule-about"><bdi>{fields[draft.field]}</bdi></p> : draft.typed !== undefined ? (
          <>
            <Choice legend={texts.ruleField} name="field" value={draft.field} options={[["author", texts.ruleByAuthor], ["subject", texts.ruleBySubject]]} choose={(field) => app.changeDraft({ field })} />
            <p class="rule-groups">
              <input id="rule-value" class="field filter" type="text" aria-label={draft.field === "author" ? texts.ruleByAuthor : texts.ruleBySubject} aria-describedby="rule-value-help" autocomplete="off" autocapitalize="none" spellcheck={false}
                value={draft.typed} onInput={(event) => app.changeDraft({ typed: event.currentTarget.value })} />
              <span id="rule-value-help" class="setting-help quiet">{draft.field === "author" ? texts.ruleAuthorHelp : texts.ruleSubjectHelp}</span>
            </p>
          </>
        ) : (
          <Choice legend={texts.ruleField} name="field" value={draft.field} options={[["thread", fields.thread], ["subject", fields.subject], ["author", fields.author]]} choose={(field) => app.changeDraft({ field })} />
        )}
        <Choice legend={texts.ruleWhere} name="where" value={draft.where} choose={(where) => app.changeDraft({ where })}
          options={draft.rule || draft.typed !== undefined ? [["other", texts.ruleInOther], ["all", texts.ruleInAll]] : [["group", texts.ruleInGroup(draft.group)], ["all", texts.ruleInAll]]} />
        {draft.where === "other" && (
          <p class="rule-groups">
            <input class="field filter" type="text" required aria-label={texts.ruleInOther} aria-describedby="rule-pattern" autocomplete="off" autocapitalize="none" spellcheck={false}
              value={draft.groups} onInput={(event) => app.changeDraft({ groups: event.currentTarget.value })} />
            <span id="rule-pattern" class="setting-help quiet">{texts.rulePattern}</span>
          </p>
        )}
        <p class="rule-days">
          <label class="rule-legend" for="rule-days">{texts.ruleDays}</label>
          <select id="rule-days" class="field" value={String(draft.days)} onChange={(event) => app.changeDraft({ days: days.find((days) => String(days) === event.currentTarget.value)! })}>
            {days.map((days) => <option key={String(days)} value={String(days)}>{daysText(days)}</option>)}
          </select>
        </p>
        <p class="error rule-error" role="alert">{draft.error}</p>
        <p class="dialog-actions">
          <button class="button is-main" type="submit" disabled={draft.busy}>{draft.rule ? texts.ruleSave : texts.ruleDo(draft.effect, daysText(draft.days))}</button>
          {draft.rule && <button class="button is-framed" type="button" disabled={draft.busy} onClick={() => void app.deleteRule()}>{texts.ruleDelete}</button>}
        </p>
      </form>
    </Dialog>
  );
}

interface ChoiceProps<Value extends string> {
  legend: string;
  name: string;
  value: Value;
  options: readonly (readonly [Value, string])[];
  choose: (value: Value) => void;
  disabled?: boolean;
  /** Whether the focus of the screen is here. */
  home?: boolean;
}

/** One of a few, each of them visible. */
export function Choice<Value extends string>({ legend, name, value, options, choose, disabled, home }: ChoiceProps<Value>) {
  return (
    <fieldset class="choice">
      <legend class="rule-legend">{legend}</legend>
      {options.map(([option, text]) => (
        <label key={option} class="setting-label choice-label">
          <input class="setting-box" type="radio" name={name} checked={option === value} disabled={disabled} data-home={(home && option === value) || undefined} onChange={() => choose(option)} />
          <bdi class="choice-text">{text}</bdi>
        </label>
      ))}
    </fieldset>
  );
}

/** All rules, with a way to change each. */
export function RulesView({ app, state }: { app: App; state: State }) {
  const { rules, rulesProblem } = state;
  const list = useCursor(state.cursor, (rules ?? []).map(({ id }) => id).join());
  const home = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => home.current?.focus(), []);
  return (
    <div ref={home} class="page" role="group" aria-labelledby="title" tabIndex={-1} data-home>
      <p class="page-actions">
        <CommandButton app={app} id="rule" class="button is-framed" popup="dialog">{texts.newRule}</CommandButton>
      </p>
      <div role="status">
        {rulesProblem ? (
          <p class="kept-note">
            <span class="error">{rulesProblem}</span>{" "}
            <button class="button is-framed" onClick={() => void loadRules(app)}>{texts.tryAgain}</button>
          </p>
        ) : !rules ? <p class="kept-note quiet">{texts.starting}</p> : rules.length === 0 && <p class="kept-note">{texts.rulesEmpty}</p>}
      </div>
      <ul ref={list} id="rules" class="groups" aria-label={texts.rulesList}>
        {(rules ?? []).map((rule, at) => <RuleRow key={rule.id} app={app} rule={rule} current={state.cursor === undefined ? at === 0 : state.cursor === `${rule.id}`} />)}
      </ul>
    </div>
  );
}

function RuleRow({ app, rule, current }: { app: App; rule: Rule; current: boolean }) {
  const ended = rule.expires !== null && Date.parse(rule.expires) <= Date.now();
  const text = app.ruleText(rule.id);
  return (
    <li class={classes("group rule", ended && "is-ended")} onFocusIn={() => app.setCursor(`${rule.id}`)}>
      <button data-group={`${rule.id}`} tabIndex={current ? 0 : -1} class="group-open" aria-haspopup="dialog" onClick={() => app.editRule(rule)}>
        <span class="group-text">
          <bdi class="rule-text">{text}</bdi>
          {ended && <span class="rule-ended quiet">{texts.ruleEnded}</span>}
        </span>
        <span class="group-mark" aria-hidden="true">{texts.change}</span>
      </button>
      <button class="button" tabIndex={current ? 0 : -1} aria-label={`${texts.ruleDelete}: ${text}`} onClick={() => void app.deleteRule(rule)}>{texts.ruleDelete}</button>
    </li>
  );
}
