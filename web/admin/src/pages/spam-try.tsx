import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { useApp } from "../../../shared/views/use";
import type { App } from "../logic/app";
import { visible } from "../logic/control";
import { isRunning, jobKey, type Job, type JobRun } from "../logic/jobs";
import { triedForm, type Rule } from "../logic/spam-rules";
import { articleAddress } from "../logic/spam-hits";
import { daysOf, formAddress, formOf, mostDays, periodText, tryKind, tryOf, tryText, usualDays, type TriedHit, type Try, type TryAnswer, type TryInput } from "../logic/spam-try";
import { clock } from "../logic/time";
import { numberText } from "../logic/words";
import { Field } from "../views/field";
import { JobView, useJob } from "../views/jobs";
import { Part } from "../views/part";
import { Problem } from "../views/problem";

type Run = JobRun<TriedHit, TryAnswer>;

/**
 * The try of a rule in this form: the one that runs, or the last one of the last hour,
 * whoever started it. `tried` is whether one came to its end. The page remembers that for
 * each form, also when gonn has forgotten the job.
 */
export function useTry(app: App, rule: Rule): { readonly run: Run; readonly tried: boolean } {
  const form = triedForm(rule);
  const run = useJob<TriedHit, TryAnswer>(app, tryKind, { about: form, aboutOf: formOf });
  const { jobs = [] } = useApp(app.jobs);
  const [known, setKnown] = useState<ReadonlySet<string>>(new Set());
  const { job } = run.state;
  const done = [...jobs, ...(job ? [job] : [])].some((each) => each.state === "done" && formOf(each) === form);
  useLayoutEffect(() => {
    if (done && !known.has(form)) {
      setKnown(new Set([...known, form]));
    }
  }, [done, known, form]);
  return { run, tried: done || known.has(form) };
}

/**
 * The part of the form that tries the rule on the stored articles. `isRight` says whether
 * gonn could try it, and shows what is wrong. `onLeave` is called before the page may be left.
 */
export function TryStored({ app, run, rule, isNew, isRight, onLeave }: {
  app: App; run: Run; rule: Rule; isNew: boolean; isRight: () => Promise<boolean>; onLeave: () => void;
}) {
  const [typed, setTyped] = useState(String(usualDays));
  const [wrongDays, setWrongDays] = useState(false);
  const [busy, setBusy] = useState(false);
  const { jobs = [] } = useApp(app.jobs);
  const { job, error } = run.state;
  const other = jobs.find((each) => each.kind === tryKind && isRunning(each) && formOf(each) !== triedForm(rule));
  const start = async () => {
    if (job && isRunning(job)) {
      return "This form is being tried already: see below.";
    }
    const days = daysOf(typed);
    setWrongDays(days === undefined);
    if (days === undefined) {
      return false;
    }
    if (!await isRight()) {
      return "The rule has to be right first: see above.";
    }
    onLeave();
    const { name, field, pattern, groups } = rule;
    await run.start("/spam/rules/try", { rule: isNew ? "" : name, field, pattern, groups, days } satisfies TryInput);
    return false;
  };
  return (
    <>
      <Part title="Try it on the stored articles" action="Try the rule" busy={busy} onBusy={setBusy} onSave={start}>
        <p class="account-text quiet">This only looks: it counts no hit and changes nothing. It gives way to the feed, and goes on if you leave this page.</p>
        <Field label="Days" hint="gonn looks at the articles that arrived in so many days." error={wrongDays ? `This must be a number from 1 to ${numberText(mostDays)}.` : undefined}>
          {(input) => <input {...input} class="field form-input try-days" inputMode="numeric" autocomplete="off" value={typed} onInput={(event) => {
            setTyped(event.currentTarget.value);
            setWrongDays(false);
          }} />}
        </Field>
        {other && <OtherTry key={jobKey(other)} app={app} job={other} />}
      </Part>
      <Problem error={error} />
      {job && tryOf(job) && <JobView key={jobKey(job)} app={app} job={job}><Found job={job} onLeave={onLeave} /></JobView>}
    </>
  );
}

/** gonn tries one rule at a time. This is another one, or another form of this one. */
function OtherTry({ app, job }: { app: App; job: Job }) {
  const [stopping, setStopping] = useState(false);
  const [error, setError] = useState<unknown>();
  const stop = async () => {
    setStopping(true);
    setError(undefined);
    try {
      await app.jobs.end(job);
    } catch (reason) {
      setStopping(false);
      setError(reason);
    }
  };
  return (
    <div class="try-other">
      <p class="account-text">gonn tries one rule at a time. Now it tries this one, which <bdi>{job.by}</bdi> started:</p>
      <TriedRule job={job} />
      <Problem error={error} />
      <p class="account-text"><button type="button" class="button is-framed" aria-disabled={stopping} onClick={() => !stopping && void stop()}>{stopping ? "Stopping…" : "Stop that one"}</button></p>
    </div>
  );
}

/** Which form of a rule a job has tried, with the way back to it. */
export function TriedRule({ job }: { job: Job }) {
  const input = tryOf(job);
  if (!input) {
    return null;
  }
  const { rule, field, pattern, groups, days } = input;
  return (
    <p class="job-text tried-rule">
      <span class="quiet">{field}: </span><bdi class="code">{visible(pattern)}</bdi>{groups && <>, only in <bdi>{visible(groups)}</bdi></>}, on the articles of {periodText(days)}.{" "}
      <a class="link" href={formAddress(input)}>{rule ? <>The form of the rule <bdi>{rule}</bdi></> : "The form for this rule"}</a>
    </p>
  );
}

/** More hits than this are shown only if somebody wants them. */
const atFirst = 50;

function Found({ job, onLeave }: { job: Try; onLeave: () => void }) {
  const [all, setAll] = useState(false);
  const list = useRef<HTMLUListElement>(null);
  const { results, result_count } = job;
  const shown = all ? results : results.slice(0, atFirst);
  const wasAll = useRef(all);
  useLayoutEffect(() => {
    if (all && !wasAll.current) {
      list.current?.querySelectorAll("a")[atFirst]?.focus(); // The button is gone.
    }
    wasAll.current = all;
  }, [all]);
  return (
    <>
      <p class="job-text">{tryText(job, Date.now())}</p>
      {shown.length > 0 && (
        <ul ref={list} class="hits is-tried" aria-label="Articles that the rule fits, the latest first">
          {shown.map((hit) => (
            <li key={hit.message_id} class="hit-row">
              <div class="hit">
                <time class="hit-time" dateTime={hit.time}>{clock(Date.parse(hit.time), Date.now())}</time>
                <div class="hit-what">
                  <a class="link hit-subject" href={articleAddress(hit.message_id)} onClick={onLeave}><bdi>{visible(hit.subject) || "(no subject)"}</bdi></a>
                  <span class="hit-line"><bdi>{visible(hit.sender)}</bdi></span>
                  <span class="hit-line quiet"><bdi>{visible(hit.groups.join(", "))}</bdi></span>
                </div>
              </div>
            </li>
          ))}
        </ul>
      )}
      {!all && results.length > atFirst && <p class="job-text"><button type="button" class="button is-framed" onClick={() => setAll(true)}>Show all {numberText(results.length)}</button></p>}
      {result_count > results.length && results.length > 0 && (
        <p class="job-text">There are more: gonn keeps the latest {numberText(results.length)} hits, and only counts the others.</p>
      )}
    </>
  );
}
