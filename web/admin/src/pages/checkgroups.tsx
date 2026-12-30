import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { ApiError } from "../logic/api";
import type { App } from "../logic/app";
import {
  choiceOf, chosenOf, countsOf, found, partNames, pick, someNames, workOn,
  type Change, type Comparison, type Counts, type PartName, type Work,
} from "../logic/checkgroups";
import { signatureWords, titleOf, visible, type ControlMessage } from "../logic/control";
import { removalText } from "../logic/groups";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import { numberText, plural } from "../logic/words";
import { Confirm } from "../views/confirm";
import { useLoaded } from "../views/load";
import { OutcomeNotice } from "../views/outcome";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { Proof } from "../views/signature";

/** So many changes of a part are shown at once. All others keep their ticks. */
export const pageSize = 50;

const parts: Readonly<Record<PartName, { readonly title: string; readonly short: string; readonly text: string }>> = {
  add: { title: "Groups to add", short: "Add", text: "The message lists them, and you do not carry them." },
  remove: { title: "Groups to remove", short: "Remove", text: "You carry them, and the message does not list them. They have no ticks at first. Readers no longer see a removed group or its articles." },
  moderate: { title: "Moderation to change", short: "Moderation", text: "You carry them, and the message has them the other way." },
  describe: { title: "Descriptions to change", short: "Descriptions", text: "The message has other descriptions for them." },
};

const headingOf = (part: PartName) => `part-${part}`;

/** The changes that a checkgroups would make. The operator chooses, and gonn makes them in one step. */
export function CheckgroupsPage({ app, params }: PageProps) {
  const id = params.id!;
  const path = `/control-messages/${encodeURIComponent(id)}/checkgroups`;
  const { data, error, reload } = useLoaded<Comparison>(app, path);
  const [work, setWork] = useWork(app, path);
  const [refused, setRefused] = useState("");
  const [gone, setGone] = useState(false);
  const [done, setDone] = useState<Counts>();
  const [asked, setAsked] = useState(false);
  const filter = useQuery(app, "filter");
  useLayoutEffect(() => {
    if (data) {
      setWork((before) => workOn(data, before));
    }
  }, [data]);

  const ways = (
    <nav class="ways" aria-label="Control messages">
      <a class="link" href={addressOf("/control-messages")}>All messages</a>
      {!gone && !done && <a class="link" href={addressOf("/control-messages/:id", { id })}>This message</a>}
    </nav>
  );
  if (gone || (error instanceof ApiError && error.code === "not_found")) {
    return (
      <>
        {ways}
        <OutcomeNotice title="This checkgroups no longer waits" about={id}>
          <p class="decide-text">Somebody decided on it, or a newer one took its place. If you applied it just now, the journal says whether that was done.</p>
        </OutcomeNotice>
      </>
    );
  }
  if (!work) {
    return <>{ways}{error === undefined ? <p class="quiet" role="status">Comparing it with your groups…</p> : <Problem error={error} onRetry={() => void reload()} />}</>;
  }
  const { comparison: { message, mark }, changes, picks, news } = work;
  const counts = countsOf(changes, picks);
  if (done) {
    return (
      <>
        {ways}
        <OutcomeNotice title={chosenOf(done) > 0 ? `${plural(chosenOf(done), "change")} made` : "Recorded, and no group was changed"} about={done}>
          <Summary counts={done} />
          {done.left_out > 0 && <p class="decide-text">{plural(done.left_out, "change was", "changes were")} left out. {done.left_out === 1 ? "That group is as it was." : "Those groups are as they were."}</p>}
          <p class="decide-text">The message is off the list.</p>
        </OutcomeNotice>
      </>
    );
  }

  const apply = async () => {
    try {
      await app.change("POST", path, choiceOf(mark, changes, picks));
    } catch (reason) {
      if (!(reason instanceof ApiError) || reason.code !== "refused") {
        throw reason;
      }
      let now: Comparison;
      try {
        now = await app.get<Comparison>(path);
      } catch (failure) {
        if (failure instanceof ApiError && failure.code === "not_found") {
          setGone(true);
          return false;
        }
        throw reason;
      }
      if (now.mark === mark) {
        throw reason; // The choice is still right, so the dialog stays and says what is in the way.
      }
      setWork(workOn(now, work));
      setRefused(reason.message);
      return false;
    }
    setDone(counts);
    return true;
  };
  const total = chosenOf(counts) + counts.left_out;
  return (
    <>
      {ways}
      {(refused || news) && <Different text={refused} about={work.comparison} news={news} />}
      <Problem error={error} onRetry={() => void reload()} />
      <h2 class="message-title"><bdi>{titleOf(message)}</bdi></h2>
      <Proof message={message} />
      <Facts comparison={work.comparison} />
      {total === 0 ? <p>Your groups are already as it lists them.</p> : (
        <>
          <nav class="decide" aria-label="Parts of this page">
            {partNames.filter((part) => changes[part].length > 0).map((part) => (
              <button key={part} class="button is-framed" onClick={() => document.getElementById(headingOf(part))?.focus()}>{parts[part].short}: {numberText(changes[part].length)}</button>
            ))}
            <button class="button is-framed" onClick={() => document.getElementById("apply")?.focus()}>To the end</button>
          </nav>
          <div class="table-filter">
            <label class="table-filter-label" for="change-filter">Filter</label>
            <input id="change-filter" class="field table-filter-field" type="search" autocomplete="off" autocapitalize="none" spellcheck={false}
              placeholder="Words of the name or description" value={filter[0]} onInput={(event) => filter[1](event.currentTarget.value)} />
          </div>
          {partNames.filter((part) => changes[part].length > 0).map((part) => (
            <Part key={part} part={part} changes={changes[part]} picks={picks[part]} filter={filter[0]}
              onPick={(some, ticked) => setWork((before) => before && { ...before, picks: pick(before.picks, part, some, ticked) })} />
          ))}
        </>
      )}
      <div class="change-bar">
        <p class="change-total" role="status">
          {total > 0 && <>{numberText(chosenOf(counts))} of {plural(total, "change")} ticked{counts.left_out > 0 && `, ${numberText(counts.left_out)} left out`}</>}
          {counts.remove > 0 && <strong class="error"> {plural(counts.remove, "group")} will be removed</strong>}
        </p>
        <button id="apply" class="button is-main" onClick={() => setAsked(true)}>{applyText(counts)}…</button>
      </div>
      {asked && (
        <Confirm title={chosenOf(counts) > 0 ? `Make ${plural(chosenOf(counts), "change")}?` : "Record it without a change?"} action={applyText(counts)}
          onClose={() => setAsked(false)} onConfirm={apply}>
          <Question message={message} work={work} counts={counts} />
        </Confirm>
      )}
    </>
  );
}

const applyText = (counts: Counts) => (chosenOf(counts) > 0 ? `Apply ${plural(chosenOf(counts), "change")}` : "Record it as applied");

/** The work outlives the end of the session, as text in a form does (logic/edit.ts). */
function useWork(app: App, path: string) {
  const key = `checkgroups ${path}`;
  const [work, setWork] = useState<Work | undefined>(() => app.kept.get(key) as Work | undefined);
  const last = useRef(work);
  last.current = work;
  useLayoutEffect(() => {
    app.kept.delete(key);
    return () => {
      const { phase, login } = app.state;
      if (phase === "login" && login.again && last.current) {
        app.kept.set(key, last.current);
      }
    };
  }, [app, key]);
  return [work, setWork] as const;
}

function Different({ text, about, news }: { text: string; about: unknown; news: Work["news"] }) {
  const names = news?.fresh.map(({ part, change }) => `${change.shown} (${parts[part].short.toLowerCase()})`) ?? [];
  return (
    <OutcomeNotice title="The comparison is not the same any more" about={about}>
      {text && <p class="decide-text"><bdi>{visible(text)}</bdi></p>}
      <p class="decide-text">Below is the present one. What is the same in both has the ticks that you gave it.</p>
      {names.length > 0 && <p class="decide-text">{plural(names.length, "change is", "changes are")} new or different, so look at {names.length === 1 ? "it" : "them"}: <bdi>{someNames(names)}</bdi></p>}
      {news !== undefined && news.gone > 0 && <p class="decide-text">{plural(news.gone, "change is", "changes are")} no longer needed.</p>}
    </OutcomeNotice>
  );
}

function Facts({ comparison: { message, listed, skipped, descriptions_left_out: unusable } }: { comparison: Comparison }) {
  const fresh = message.new_hierarchies ?? [];
  return (
    <>
      <p class="decide-text">
        It lists {plural(listed, "group")}{skipped > 0 && `, and has ${plural(skipped, "line")} that gonn cannot use`}. Tick what gonn is to change here. Groups outside <bdi>{visible(message.scope)}</bdi> stay as they are.
      </p>
      {fresh.length > 0 && <p class="decide-text error">You carry no group in <bdi>{visible(fresh.join(", "))}</bdi> yet, so this would add all of it.</p>}
      {unusable.length > 0 && (
        <p class="decide-text">{plural(unusable.length, "description")} cannot be used and {unusable.length === 1 ? "is" : "are"} left out, since {unusable.length === 1 ? "it begins with #, is not UTF-8, or has" : "they begin with #, are not UTF-8, or have"} characters that cannot be seen: <bdi>{visible(someNames(unusable))}</bdi></p>
      )}
    </>
  );
}

interface PartProps {
  readonly part: PartName;
  readonly changes: readonly Change[];
  readonly picks: ReadonlySet<string>;
  readonly filter: string;
  onPick(changes: readonly Change[], ticked: boolean): void;
}

function Part({ part, changes, picks, filter, onPick }: PartProps) {
  const [page, setPage] = useState(0);
  const range = useRef<HTMLParagraphElement>(null);
  const matching = useMemo(() => found(changes, filter), [changes, filter]);
  useEffect(() => setPage(0), [filter]);
  const filtered = matching !== changes;
  const last = Math.max(0, Math.ceil(matching.length / pageSize) - 1);
  const at = Math.min(page, last);
  const from = at * pageSize;
  const shown = matching.slice(from, from + pageSize);
  const { title, text } = parts[part];
  const all = filtered ? `the ${numberText(matching.length)} that match` : `all ${numberText(changes.length)}`;
  const way = (to: number, label: string) => (
    // It stays when it leads nowhere, since a button that goes takes the focus with it.
    <button class="button is-framed" aria-disabled={to === at} onClick={() => setPage(to)}>{label}</button>
  );
  return (
    <section class="changes-part" aria-labelledby={headingOf(part)}>
      <h3 id={headingOf(part)} class="message-part changes-title" tabIndex={-1}>{title}</h3>
      <p class="decide-text">{text}</p>
      <div class="decide" role="group" aria-labelledby={headingOf(part)}>
        <button class="button is-framed" aria-disabled={matching.length === 0} onClick={() => onPick(matching, true)}>Tick {all}</button>
        <button class="button is-framed" aria-disabled={matching.length === 0} onClick={() => onPick(matching, false)}>Untick {all}</button>
        <span class="quiet">{numberText(picks.size)} of {numberText(changes.length)} ticked</span>
      </div>
      <div class="decide">
        <p ref={range} class="changes-range quiet" tabIndex={-1} role="status">
          {matching.length === 0 ? "None match the filter" : `${numberText(from + 1)} to ${numberText(from + shown.length)} of ${numberText(matching.length)}${filtered ? " that match" : ""}`}
        </p>
        {last > 0 && <>{way(0, "First")}{way(Math.max(0, at - 1), "Previous")}{way(Math.min(last, at + 1), "Next")}{way(last, "Last")}</>}
      </div>
      {shown.length > 0 && (
        <ul class="changes" aria-labelledby={headingOf(part)}>
          {shown.map((change) => (
            <li key={change.name} class="change">
              <label class="change-name">
                <input class="pick-box change-box" type="checkbox" checked={picks.has(change.name)} onChange={(event) => onPick([change], event.currentTarget.checked)} />
                <bdi>{change.shown}</bdi>
              </label>
              <span class="change-what"><What change={change} /></span>
            </li>
          ))}
        </ul>
      )}
      {at < last && (
        <p class="decide">
          <button class="button is-framed" onClick={() => {
            setPage(at + 1);
            range.current?.focus();
          }}>Go on with the next {numberText(Math.min(pageSize, matching.length - from - pageSize))}</button>
        </p>
      )}
    </section>
  );
}

function What({ change: { before, after, description } }: { change: Change }) {
  return (
    <>
      {before && <bdi class={classes(after ? "change-before" : "change-state")}>{before}</bdi>}
      {after && <><span aria-hidden="true"> → </span><span class="spoken"> becomes </span><bdi class="change-after">{after}</bdi></>}
      {description && <bdi class="change-description">{description}</bdi>}
    </>
  );
}

function Summary({ counts, removed }: { counts: Counts; removed?: string }) {
  return (
    <ul class={classes("outcome-list", "changes-summary")}>
      {counts.add > 0 && <li>{plural(counts.add, "group")} added</li>}
      {counts.remove > 0 && <li><strong>{plural(counts.remove, "group")} removed</strong>{removed && <>: <bdi>{removed}</bdi></>}</li>}
      {counts.moderate > 0 && <li>{plural(counts.moderate, "group")} with another moderation</li>}
      {counts.describe > 0 && <li>{plural(counts.describe, "group")} with another description</li>}
    </ul>
  );
}

/** What applying means, before it is done. */
function Question({ message, work: { changes, picks }, counts }: { message: ControlMessage; work: Work; counts: Counts }) {
  const fresh = message.new_hierarchies ?? [];
  const left = partNames.filter((part) => changes[part].length > counts[part]);
  const { proof, label } = signatureWords(message.signature.state);
  return (
    <>
      {proof !== "genuine" && <p class="decide-text error">This message is not proven to be genuine ({label.toLowerCase()}).</p>}
      {chosenOf(counts) > 0 ? <Summary counts={counts} removed={visible(someNames(changes.remove.filter(({ name }) => picks.remove.has(name)).map(({ name }) => name)))} />
        : <p class="decide-text">Your groups stay as they are.</p>}
      {counts.add > 0 && fresh.length > 0 && <p class="decide-text">You carry no group in <bdi>{visible(fresh.join(", "))}</bdi> yet.</p>}
      {counts.remove > 0 && (
        <>
          <p class="decide-text">For each group that is removed:</p>
          <ul class="outcome-list">{removalText.trim().split("\n").map((line) => <li key={line}>{line}</li>)}</ul>
        </>
      )}
      {left.length > 0 && <p class="decide-text">Left out: {left.map((part) => `${numberText(changes[part].length - counts[part])} of ${numberText(changes[part].length)} ${parts[part].title.toLowerCase()}`).join(", ")}. They stay as they are.</p>}
      <p class="decide-text">
        {message.serial
          ? <>gonn then records the serial <bdi>{visible(message.serial)}</bdi> as applied for <bdi>{visible(message.scope)}</bdi>. This checkgroups does not come again, and no older one does{left.length > 0 && ". What you left out comes up again only with a newer one"}.</>
          : <>The message then goes from the list and does not come again{left.length > 0 && ", also not for what you left out"}.{!message.signed && " It has no serial number, so an older one can still come."}</>}
      </p>
    </>
  );
}
