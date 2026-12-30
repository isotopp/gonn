import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { ApiError } from "../logic/api";
import type { App } from "../logic/app";
import { visible, visiblePattern } from "../logic/control";
import { differences, type Edit } from "../logic/edit";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import type { DropPlan } from "../logic/spam";
import {
  actions, around, articleText, countText, cutText, fields, filledIn, inAddress, largestArticle, lastHitText, newRule, outOfAddress, rulePath, rulesOf, untilText, untriedText,
  type Place, type Rule, type RuleCheck, type RuleList, type RuleQuestion, type ShownRule,
} from "../logic/spam-rules";
import { Trial, type Trying } from "../logic/trial";
import { numberText, seeAbove, unchanged } from "../logic/words";
import { Confirm, focusHeading } from "../views/confirm";
import { DropNotes } from "../views/drop";
import { EditNotes, useEdit, type FieldNames } from "../views/edit";
import { Fact } from "../views/fact";
import { Choice, Field } from "../views/field";
import { PageLink } from "../views/link";
import { useLoaded } from "../views/load";
import { OutcomeNotice } from "../views/outcome";
import { Part } from "../views/part";
import { PatternField } from "../views/patterns";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { Table } from "../views/table";
import { TryStored, useTry } from "./spam-try";
import { useTrial } from "../views/trial";

const names: FieldNames = { name: "Name", field: "Looks at", pattern: "Pattern", action: "Action", groups: "Groups", comment: "Comment", until: "Last day" };

const everyRule = <a class="link" href={addressOf("/spam/rules")}>All spam rules</a>;

// The list

export function SpamRulesPage({ app }: PageProps) {
  const { data, error, reload } = useLoaded<RuleList>(app, "/spam/rules", { every: 60_000 });
  const filter = useQuery(app, "filter");
  const [which, setWhich] = useQuery(app, "show");
  const rules = data && rulesOf(data.rules, which);
  const cut = data ? cutText(data.articles_cut) : "";
  return (
    <>
      <div class="accounts-bar">
        <Field label="Which">
          {(input) => (
            <select {...input} value={which} onChange={(event) => setWhich(event.currentTarget.value)}>
              <option value="">All</option>
              <option value="never">Without a hit</option>
              <option value="over">Past their last day</option>
            </select>
          )}
        </Field>
        <a class="button is-main accounts-add" href={addressOf("/spam/new-rule")}>Add a rule</a>
      </div>
      <Problem error={error} onRetry={() => void reload()} />
      {!data && !error && <p class="quiet">Loading…</p>}
      {data && rules && (
        <div class="rules">
          <Table<ShownRule> label="Spam rules" rows={rules} rowId={({ state }) => state.name} filter={filter}
            empty={data.rules.length === 0 ? "There are no rules yet." : which === "over" ? "No rule is past its last day." : "Every rule had a hit."} columns={[
              { title: "Rule", long: true, text: ({ state }) => `${state.name} ${visible(state.comment)}`, show: (rule) => <>
                <a class="link" href={addressOf("/spam/rules/:rule", { rule: rule.state.name })}><bdi>{rule.state.name}</bdi></a>
                {rule.state.comment && <span class="fact-hint quiet"><bdi>{visible(rule.state.comment)}</bdi></span>}
                <Below rule={rule} />
              </> },
              { title: "Action", wide: true, text: ({ state }) => state.action },
              { title: "Pattern", wide: true, long: true, text: ({ state }) => `${state.field} ${state.pattern} ${state.groups}`, show: ({ state }) => <Finds rule={state} /> },
              { title: "Last day", wide: true, text: untilText, show: (rule) => <Until rule={rule} /> },
              { title: "Hits", number: true, text: ({ now }) => numberText(now.hits) },
              { title: "Last hit", wide: true, text: ({ now }) => lastHitText(now, Date.now()) },
            ]} />
          <p class="spam-text quiet">
            The rules are in the order of the file. An article goes through all of them, so for “report” and “drop” the order does not matter: each that fits counts, and one “drop” is enough.
            An “accept” rule beats everything else in the filter, wherever it stands. If several fit, the first one gets the hit.
          </p>
          {cut && <p class="spam-text">{cut}</p>}
        </div>
      )}
    </>
  );
}

/** A pattern. Characters that cannot be seen are written out. */
const Code = ({ text }: { text: string }) => <bdi class="code rule-code">{visiblePattern(text)}</bdi>;

function Finds({ rule: { field, pattern, groups } }: { rule: Rule }) {
  return <><span class="quiet">{field}: </span><Code text={pattern} />{groups && <span class="fact-hint quiet">only in <bdi>{groups}</bdi></span>}</>;
}

function Until({ rule }: { rule: ShownRule }) {
  return <span class="rule-until">{rule.state.until || "–"}{rule.now.over && <strong>, over</strong>}</span>;
}

/** What a phone has no columns for. */
function Below({ rule }: { rule: ShownRule }) {
  const { state, now } = rule;
  return (
    <span class="spam-below">
      <span class="rule-line">{state.action}{now.last_hit && `, last hit ${lastHitText(now, Date.now())}`}</span>
      <span class="rule-line"><Finds rule={state} /></span>
      {state.until && <span class="rule-line">until <Until rule={rule} /></span>}
    </span>
  );
}

// One rule

export function SpamRulePage({ app, params, query }: PageProps) {
  const name = params.rule!;
  const edit = useEdit<Rule>(app, rulePath(name));
  const [asked, setAsked] = useState(false);
  const [busy, setBusy] = useState(false);
  const [saved, setSaved] = useState<string>();
  const { data, loadError, stale } = edit.state;
  const restored = useRef(false);
  useLayoutEffect(() => {
    // The way back from a hit of a try, or a link from the jobs, has what was typed.
    if (data && !restored.current) {
      restored.current = true;
      if (query.pattern !== undefined && !edit.isTyped) {
        for (const [part, value] of Object.entries(filledIn(data, query))) {
          if (value !== data[part as keyof Rule]) {
            edit.type(part, value);
          }
        }
      }
    }
  }, [data]);
  if (!data && loadError instanceof ApiError && loadError.code === "not_found") {
    return <><p>There is no rule <bdi>{name}</bdi>.</p><p>{everyRule}</p></>;
  }
  const gone = stale?.now === null;
  return (
    <>
      {saved !== undefined && <OutcomeNotice title="The rule is saved" about={saved}><Said text={saved} /></OutcomeNotice>}
      <EditNotes edit={edit} names={names} />
      {!data && !loadError && <p class="quiet">Loading…</p>}
      {gone ? <p>{everyRule}</p> : data && (
        <>
          <Hits app={app} name={name} saved={saved} />
          <RuleForm app={app} edit={edit} saved={data} start={data} busy={busy} onBusy={(now) => {
            setBusy(now);
            if (now) {
              setSaved(undefined);
            }
          }} onSaved={(_, text) => {
            app.setQuery(outOfAddress);
            setSaved(text);
          }} />
          <p class="group-actions">
            <button class="button is-framed is-danger" disabled={busy} onClick={() => setAsked(true)}>Remove the rule…</button>
            {everyRule}
          </p>
        </>
      )}
      {asked && (
        <Confirm title={`Remove the rule ${name}?`} action="Remove the rule" onConfirm={() => edit.change("DELETE", rulePath(name))} onClose={(done) => {
          setAsked(false);
          if (done) {
            app.go(addressOf("/spam/rules"));
          }
        }}>
          Its count of hits goes with it. Articles that it dropped do not come back.
          If you only want to stop it, set it to “report”, or give it a last day.
        </Confirm>
      )}
    </>
  );
}

/** How often it hit. This is loaded apart from the form, which does not change by itself. */
function Hits({ app, name, saved }: { app: App; name: string; saved: string | undefined }) {
  const { data, reload } = useLoaded<ShownRule>(app, rulePath(name), { every: 60_000 });
  const before = useRef(saved);
  useLayoutEffect(() => {
    if (before.current !== saved) {
      before.current = saved;
      void reload(); // A rule that finds others counts from the start.
    }
  }, [saved]);
  return data ? (
    <dl class="facts account-facts">
      {data.state.action === "accept" ? <Fact name="Hits" hint="gonn does not list what a rule accepts." value={numberText(data.now.hits)} />
        : <Fact name="Hits" value={<PageLink to="/spam/hits" query={{ rule: name }}>{numberText(data.now.hits)}</PageLink>} />}
      <Fact name="Last hit" value={lastHitText(data.now, Date.now())} />
      {data.now.over && <Fact name="Last day" value={<strong>Has passed: the rule does nothing</strong>} />}
      <Fact name="Changes" value={<a class="link" href={addressOf("/journal", {}, { about: name })}>In the journal</a>} />
    </dl>
  ) : null;
}

/** What gonn said, line by line. */
const Said = ({ text }: { text: string }) => <p class="rule-said"><bdi>{text.trim()}</bdi></p>;

export function NewSpamRulePage({ app, query }: PageProps) {
  const edit = useEdit<Rule>(app, "/spam/rules", { isNew: true });
  const [busy, setBusy] = useState(false);
  const [added, setAdded] = useState<{ readonly name: string; readonly text: string }>();
  if (added) {
    return (
      <>
        <OutcomeNotice title={`The rule ${added.name} is there`} about={added}><Said text={added.text} /></OutcomeNotice>
        <p class="account-actions">
          <a class="link" href={addressOf("/spam/rules/:rule", { rule: added.name })}>The rule <bdi>{added.name}</bdi></a>
          {everyRule}
          <button class="button is-framed" onClick={() => {
            app.setQuery(outOfAddress); // It was for the first one.
            setAdded(undefined);
            focusHeading();
          }}>Add another rule</button>
        </p>
      </>
    );
  }
  return (
    <>
      <EditNotes edit={edit} names={names} />
      <RuleForm app={app} edit={edit} start={newRule(query)} busy={busy} onBusy={setBusy} onSaved={(name, text) => setAdded({ name, text })} />
      <p>{everyRule}</p>
    </>
  );
}

// The form

interface FormProps {
  readonly app: App;
  readonly edit: Edit<Rule>;
  /** The rule as gonn has it, unless it is new. */
  readonly saved?: Rule;
  /** What the fields show before somebody types. */
  readonly start: Rule;
  readonly busy: boolean;
  onBusy(busy: boolean): void;
  onSaved(name: string, text: string): void;
}

/** What has to be asked before a rule is saved. */
interface Asking {
  readonly rule: Rule;
  readonly untried: string;
  /** For a rule that drops. */
  readonly plan: DropPlan | undefined;
}

function RuleForm({ app, edit, saved, start, busy, onBusy, onSaved }: FormProps) {
  const value = (part: keyof Rule) => edit.value<string>(part, start[part]);
  const rule: Rule = {
    name: saved ? saved.name : value("name").trim(), field: value("field"), pattern: value("pattern"), action: value("action"),
    groups: value("groups").trim(), comment: value("comment").trim(), until: value("until"),
  };
  const { run, tried } = useTry(app, rule);
  const [article, setArticle] = useState<Pick<RuleQuestion, "message_id" | "article">>({});
  const { answer, current, problem } = useCheck(app, { ...rule, ...article });
  // Nothing is said of an empty field before somebody wants to save.
  const [all, setAll] = useState(false);
  const [halfDate, setHalfDate] = useState(false);
  const [asking, setAsking] = useState<Asking>();
  const input = useRef<HTMLInputElement>(null);
  const wrong = (part: keyof Rule) => (all || rule[part] !== "" ? answer?.problems.find((each) => each.part === part) : undefined);

  const change = async ({ rule, plan }: Pick<Asking, "rule" | "plan">) => {
    const { name, ...parts } = rule;
    if (!await edit.change("PUT", rulePath(name), { ...parts, buffer_bytes: plan?.buffer_bytes ?? 0 })) {
      return false;
    }
    setAll(false);
    onSaved(name, (edit.answer as { readonly text?: string } | undefined)?.text ?? "");
    return true;
  };
  const save = async () => {
    if (saved && differences(saved, rule).length === 0 && !halfDate) {
      return unchanged;
    }
    if (halfDate || !await isValid(app, rule)) {
      setAll(true);
      return seeAbove;
    }
    const plan = rule.action === "drop" ? await app.get<DropPlan>("/spam/drop") : undefined;
    const asked = { rule, plan, untried: untriedText(rule, saved, tried) };
    if (asked.untried || plan?.question) {
      setAsking(asked);
    } else {
      await change(asked);
    }
    return false;
  };
  const type = (part: keyof Rule) => (event: { readonly currentTarget: { readonly value: string } }) => edit.type(part, event.currentTarget.value);
  const plain = { autocomplete: "off", autocapitalize: "none", spellcheck: false } as const;
  const patternProblem = wrong("pattern");
  return (
    <>
      <Part title="The rule" action={saved ? "Save the rule" : "Add the rule"} main busy={busy} onBusy={onBusy} onSave={save}>
        {!saved && (
          <Field label="Name" hint="It is in the log and in the headers of a dropped article. It cannot be changed later." error={wrong("name")?.text}>
            {(field) => <input {...field} {...plain} value={value("name")} onInput={type("name")} />}
          </Field>
        )}
        <Field label="Looks at" error={wrong("field")?.text}>
          {(field) => <select {...field} value={rule.field} onChange={type("field")}>{fields.map(([name, label]) => <option key={name} value={name}>{label}</option>)}</select>}
        </Field>
        <Field label="Pattern" hint="A regular expression, such as casino|roulette. Upper and lower case are the same, and it may fit anywhere in the text."
          below={<PatternNotes pattern={rule.pattern} problem={patternProblem} notes={answer?.notes ?? []} old={!current} failed={problem} onShow={({ start, end }) => {
            input.current?.focus();
            input.current?.setSelectionRange(start, end);
          }} />}>
          {(field) => <input {...field} {...plain} ref={input} class="field form-input code" aria-invalid={patternProblem ? true : undefined} value={rule.pattern} onInput={type("pattern")} />}
        </Field>
        <Choice legend="What it does" value={rule.action} options={actions} onChange={(action) => edit.type("action", action)} />
        {rule.action === "drop" && <p class="account-text">The peers and the authors of dropped articles are not told.</p>}
        <PatternField app={app} label="Only in these groups" hint="Such as comp.*,!comp.test. A ! excludes groups." empty="The rule is for all groups." value={value("groups")} onInput={(groups) => edit.type("groups", groups)} />
        <Field label="Comment" hint="Why it is there, for whoever looks at it in a year." error={wrong("comment")?.text}>
          {(field) => <input {...field} autocomplete="off" value={value("comment")} onInput={type("comment")} />}
        </Field>
        <Field label="Last day" hint="After it, the rule does nothing. Empty for a rule without an end." error={halfDate && all ? "This is no complete date." : wrong("until")?.text}>
          {(field) => <input {...field} type="date" value={rule.until} onInput={(event) => {
            setHalfDate(event.currentTarget.validity?.badInput === true); // Its value is empty then.
            type("until")(event);
          }} />}
        </Field>
        <p class="account-text" role="status">{countText(rule, saved)}</p>
      </Part>
      <TryStored app={app} run={run} rule={rule} isNew={!saved} onLeave={() => app.setQuery(inAddress(rule, !saved))} isRight={async () => {
        const right = await isValid(app, rule, ["field", "pattern", "groups"]);
        setAll((all) => all || !right);
        return right;
      }} />
      <OneArticle field={rule.field} answer={answer} old={!current} onChange={setArticle} />
      {asking && (
        <Confirm title={asking.untried ? `Save it as “${asking.rule.action}” now?` : "Make the buffer for dropped articles?"} action={saved ? "Save the rule" : "Add the rule"}
          onConfirm={() => change(asking)} onClose={() => setAsking(undefined)}>
          {asking.untried && <p class="checks-line">{asking.untried}</p>}
          {asking.plan && <DropNotes plan={asking.plan} posts />}
        </Confirm>
      )}
    </>
  );
}

/** Whether gonn takes the rule, or these parts of it, as far as it can say. It looks again when it gets the rule. */
async function isValid(app: App, rule: Rule, parts?: readonly string[]): Promise<boolean> {
  try {
    const { valid, problems } = await app.ask<RuleCheck>("/spam/rules/check", rule, new AbortController().signal);
    return valid || (parts !== undefined && !problems.some(({ part }) => parts.includes(part)));
  } catch {
    return true;
  }
}

function useCheck(app: App, question: RuleQuestion): Trying<RuleCheck> {
  return useTrial(() => new Trial<RuleQuestion, RuleCheck>(app, "/spam/rules/check"), [app], (trial) => trial.ask(question));
}

/** How much of a pattern stands around the place of an error. */
const aroundError = 40;

/** What gonn says of the pattern while one types: what is wrong and where, or what may not be meant. */
function PatternNotes({ pattern, problem, notes, old, failed, onShow }: {
  pattern: string; problem: RuleCheck["problems"][number] | undefined; notes: readonly string[]; old: boolean; failed: string; onShow: (place: Place) => void;
}) {
  // An older answer is about another text, in which its place means nothing.
  const place = old || !problem?.place || problem.place.end > pattern.length ? undefined : problem.place;
  return (
    <div class={classes("trial", old && "is-old")}>
      <div role="status">
        {failed && <p class="trial-count">{failed}</p>}
        {problem && <p class="trial-count error"><bdi>{visible(problem.text)}</bdi></p>}
        {!problem && notes.map((note) => <p key={note} class="trial-count"><bdi>{note}</bdi></p>)}
      </div>
      {place && (
        <p class="rule-place">
          <MarkedText text={pattern} place={place} most={aroundError} show={visiblePattern} />
          <button type="button" class="button is-framed" onClick={() => onShow(place)}>Go to the place</button>
        </p>
      )}
    </div>
  );
}

function MarkedText({ text, place, most, show = visible }: { text: string; place: Place; most: number; show?: (text: string) => string }) {
  const { before, marked, after } = around(text, place, most);
  // One <bdi> for all, or its parts could change places. `show` leaves nothing that turns the text around.
  return <bdi class="code rule-code">{show(before)}<mark class={classes("rule-mark", marked === "" && "is-empty")}>{show(marked)}</mark>{show(after)}</bdi>;
}

/** Shows what the rule finds in one article: one that gonn has, or a text. */
function OneArticle({ field, answer, old, onChange }: { field: string; answer: RuleCheck | undefined; old: boolean; onChange: (article: Pick<RuleQuestion, "message_id" | "article">) => void }) {
  const [by, setBy] = useState<"id" | "text">("id");
  const [id, setId] = useState("");
  const [text, setText] = useState("");
  const tooLong = by === "text" && text.length > largestArticle;
  const send = (by: "id" | "text", id: string, text: string) => {
    setBy(by);
    setId(id);
    setText(text);
    onChange(by === "id" ? (id.trim() ? { message_id: id.trim() } : {}) : text.trim() && text.length <= largestArticle ? { article: text } : {});
  };
  const given = by === "id" ? id.trim() !== "" : text.trim() !== "";
  const found = answer?.article;
  const box = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    // The part that fits can be below the edge of the box. The page itself does not move.
    const mark = box.current?.querySelector("mark");
    if (box.current && mark) {
      box.current.scrollTop = mark.offsetTop - box.current.clientHeight / 3;
    }
  }, [found]);
  return (
    <section class="account-part" aria-labelledby="one-article">
      <h2 id="one-article" class="account-title">Try it on one article</h2>
      <p class="account-text quiet">This only looks. It counts no hit and changes nothing.</p>
      <Choice legend="The article" value={by} options={[["id", "One that is here"], ["text", "A text"]]} onChange={(by) => send(by, id, text)} />
      {by === "id" ? (
        <Field label="Message-ID" hint="Such as <a1@example.net>">
          {(input) => <input {...input} autocomplete="off" autocapitalize="none" spellcheck={false} value={id} onInput={(event) => send(by, event.currentTarget.value, text)} />}
        </Field>
      ) : (
        <Field label="Text of the article" hint="With its header lines, an empty line, and the body." error={tooLong ? "This is larger than 256 KiB." : undefined}>
          {(input) => <textarea {...input} class="field form-input code" rows={8} autocomplete="off" autocapitalize="none" spellcheck={false} value={text} onInput={(event) => send(by, id, event.currentTarget.value)} />}
        </Field>
      )}
      {given && !tooLong && answer && (
        <div class={classes("trial", old && "is-old")}>
          <p class="trial-count" role="status"><bdi>{visible(found ? articleText(found) : answer.valid || old ? "Looking…" : "The rule has to be right first: see above.")}</bdi></p>
          {found && !found.problem && found.text !== "" && (
            <div ref={box} class="message-text rule-found" tabIndex={0} role="group" aria-label={`The ${field} of the article`}>
              {found.before && "…"}
              {found.place ? <MarkedText text={found.text} place={found.place} most={found.text.length} /> : <bdi>{visible(found.text)}</bdi>}
              {found.after && "…"}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
