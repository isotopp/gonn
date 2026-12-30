// The modes and limits of the checks of the spam filter, and what it leaves out.

import { useEffect, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import type { App } from "../logic/app";
import { visible } from "../logic/control";
import type { Edit } from "../logic/edit";
import type { PageProps } from "../logic/pages";
import { pathOf, type PeerList, type PeerState } from "../logic/peers";
import { addressOf } from "../logic/place";
import type { DropPlan, UncopiedDrop } from "../logic/spam";
import {
  checkForms, limitProblem, modeOf, modes, settingPath, spamSettingNames, trialText, type CheckForm, type LimitTrial, type Mode, type SpamSettings,
} from "../logic/spam-checks";
import { countText, floodText, subjectText, type HitPage } from "../logic/spam-hits";
import { clock } from "../logic/time";
import { Trial } from "../logic/trial";
import { numberText, plural, seeAbove, sourceText, unchanged } from "../logic/words";
import { Confirm } from "../views/confirm";
import { BufferQuestion, DropNotes } from "../views/drop";
import { EditNotes, useEdit } from "../views/edit";
import { Choice, Field } from "../views/field";
import { PageLink } from "../views/link";
import { useLoaded } from "../views/load";
import { OutcomeNotice } from "../views/outcome";
import { Part } from "../views/part";
import { PatternField, usePatternCheck } from "../views/patterns";
import { Problem } from "../views/problem";
import { Table } from "../views/table";
import { useTrial } from "../views/trial";

const saved = "Saved. It holds from the next article on.";

/** What each part of the page needs. */
interface PartProps {
  readonly app: App;
  readonly edit: Edit<SpamSettings>;
  readonly settings: SpamSettings;
  /** Two changes at once would have the same mark. */
  readonly busy: boolean;
  onBusy(busy: boolean): void;
}

/** A check that is about to drop, with what the page shows before. */
interface Asked {
  readonly form: CheckForm;
  readonly plan: DropPlan;
  readonly latest: HitPage;
}

export function SpamChecksPage({ app }: PageProps) {
  const edit = useEdit<SpamSettings>(app, "/spam/settings");
  const [busy, setBusy] = useState(false);
  const [asked, setAsked] = useState<Asked>();
  /** What was just done, and what gonn said of it. */
  const [done, setDone] = useState<{ readonly title: string; readonly text: string; readonly said: string }>();
  const settings = edit.state.data;
  const part = settings && { app, edit, settings, busy, onBusy: (busy: boolean) => {
    setBusy(busy);
    if (busy) {
      setDone(undefined);
    }
  } };
  return (
    <>
      <EditNotes edit={edit} names={spamSettingNames} />
      {!settings && !edit.state.loadError && <p class="quiet">Loading…</p>}
      {done && (
        <OutcomeNotice title={done.title} about={done}>
          {done.said && <p class="checks-answer"><bdi>{done.said}</bdi></p>}
          <p class="notice-text">{done.text}</p>
        </OutcomeNotice>
      )}
      {settings && <WithoutCopies app={app} edit={edit} settings={settings} onDone={(said) => setDone({ title: "gonn keeps copies now", said, text: "The group spam has a copy of each article that is dropped from now on. Of those before, there is none." })} />}
      {part && <>
        {checkForms.map((form) => <Check key={form.check} {...part} form={form} onDrop={setAsked} />)}
        <Moderated {...part} />
      </>}
      <Peers app={app} />
      {asked && <Dropping edit={edit} asked={asked} onClose={(dropped) => {
        const { form: { check }, plan } = asked;
        setAsked(undefined);
        if (dropped) {
          setDone({
            title: `${check} drops articles now`, said: plan.question ? saidOf(edit) : "",
            text: "Look at its hits again in a day. The way back is “report”, but what was dropped until then stays away.",
          });
        } else {
          edit.forget([modeOf(check)]); // The form must not look as if it drops.
        }
      }} />}
    </>
  );
}

/** What gonn said to the last change. */
const saidOf = (edit: Edit<SpamSettings>) => (edit.answer as { readonly text?: string } | undefined)?.text?.trim() ?? "";

/** Says that something drops articles and gonn has no place for the copies, as after an edit by hand, and makes the buffer. */
function WithoutCopies({ app, edit, settings, onDone }: { app: App; edit: Edit<SpamSettings>; settings: SpamSettings; onDone(said: string): void }) {
  const { data, reload } = useLoaded<{ readonly without_copies: UncopiedDrop | null }>(app, "/spam/settings");
  const [plan, setPlan] = useState<DropPlan>();
  const [asking, setAsking] = useState(false);
  const [error, setError] = useState<unknown>();
  useEffect(() => void reload(), [settings]);
  const without = data?.without_copies;
  if (!without) {
    return null;
  }
  const ask = async () => {
    if (asking) {
      return;
    }
    setAsking(true);
    setError(undefined);
    try {
      setPlan(await app.get<DropPlan>("/spam/drop"));
    } catch (reason) {
      setError(reason);
    }
    setAsking(false);
  };
  return (
    <section class="notice outcome" aria-labelledby="without-copies">
      <h2 id="without-copies" class="notice-title">gonn drops articles and keeps no copies</h2>
      <p class="notice-text">
        {without.rule ? <>The rule <bdi>{without.rule}</bdi></> : <>The check {without.check}</>} drops articles, but gonn has no place for the copies: <bdi>{without.reason}</bdi>.
        So nobody can look for mistakes among them.
      </p>
      <Problem error={error} />
      <p class="account-actions"><button type="button" class="button is-framed" aria-disabled={asking} onClick={() => void ask()}>Make the buffer…</button></p>
      {plan && (
        <Confirm title="Make the buffer for dropped articles?" action="Make the buffer" onConfirm={() => edit.change("POST", "/spam/buffer", { buffer_bytes: plan.buffer_bytes }, [])} onClose={(done) => {
          setPlan(undefined);
          if (done) {
            onDone(saidOf(edit));
          }
        }}>
          {plan.question ? <BufferQuestion question={plan.question} /> : "There is a buffer already."}
        </Confirm>
      )}
    </section>
  );
}

function Check({ form, onDrop, ...part }: PartProps & { form: CheckForm; onDrop(asked: Asked): void }) {
  const { check, finds, limits } = form;
  const title = `check-${check}`;
  return (
    <section class="account-part" aria-labelledby={title}>
      <h2 id={title} class="account-title">{check}<span class="fact-hint quiet checks-finds">finds {finds}</span></h2>
      <p class="account-text"><PageLink to="/spam/hits" query={{ check }}>The hits of {check}</PageLink></p>
      <ModePart {...part} form={form} onDrop={onDrop} />
      {limits.map((limit) => <LimitPart key={limit.setting} {...part} form={form} {...limit} />)}
      {check === "binary" && <BinaryGroups {...part} />}
    </section>
  );
}

/** Why a setting has no form: something else beats site.yaml. */
function Fixed({ label, setting, settings: { values, set_by } }: { label: string; setting: string; settings: SpamSettings }) {
  return (
    <div class="part-inside">
      <p class="account-text"><strong>{label}:</strong> <bdi>{values[setting] || "none"}</bdi></p>
      <p class="account-text quiet"><bdi class="code">{set_by[setting]}</bdi> sets this when gonn starts. It beats site.yaml, so a change here would do nothing.</p>
    </div>
  );
}

/** Puts the default into the form. Saving is another step, as for any value. */
function Default({ text, onUse }: { text: string; onUse(): void }) {
  return <button type="button" class="button is-framed checks-default" onClick={onUse}>Fill in the default: <bdi>{text}</bdi></button>;
}

function ModePart({ app, edit, settings, busy, onBusy, form, onDrop }: PartProps & { form: CheckForm; onDrop(asked: Asked): void }) {
  const { check } = form;
  const setting = modeOf(check);
  if (settings.set_by[setting]) {
    return <Fixed label="Mode" setting={setting} settings={settings} />;
  }
  const present = settings.values[setting]!;
  const mode = edit.value(setting, present) as Mode;
  const save = async () => {
    if (mode === present) {
      return unchanged;
    }
    if (mode === "drop") {
      const [plan, latest] = await Promise.all([app.get<DropPlan>("/spam/drop"), app.get<HitPage>("/spam/hits", { query: { check } })]);
      onDrop({ form, plan, latest });
      return false;
    }
    return await edit.change("POST", settingPath(setting), { value: mode }, [setting]) && saved;
  };
  return (
    <Part inside title={`Mode of ${check}`} action={mode === "drop" && present !== "drop" ? "Set the mode…" : "Set the mode"} busy={busy} onBusy={onBusy} onSave={save}
      more={<Default text={settings.defaults[setting]!} onUse={() => edit.type(setting, settings.defaults[setting]!)} />}>
      <Choice legend="Mode" value={mode} options={modes} onChange={(mode) => edit.type(setting, mode)} />
    </Part>
  );
}

function LimitPart({ app, edit, settings, busy, onBusy, form, setting, label, hint }: PartProps & { form: CheckForm } & CheckForm["limits"][number]) {
  const [wrong, setWrong] = useState("");
  if (settings.set_by[setting]) {
    return <Fixed label={label} setting={setting} settings={settings} />;
  }
  const present = settings.values[setting]!;
  const text = edit.value(setting, present);
  const value = limitProblem(text) === "" ? Number(text) : undefined;
  const type = (text: string) => {
    setWrong("");
    edit.type(setting, text);
  };
  const save = async () => {
    setWrong(limitProblem(text));
    if (value === undefined) {
      return seeAbove;
    }
    if (value === Number(present)) {
      return unchanged;
    }
    return await edit.change("POST", settingPath(setting), { value: String(value) }, [setting]) && saved;
  };
  const both = form.limits.map((limit) => settings.values[limit.setting]);
  return (
    <Part inside title={`${form.check}: ${label}`} action="Set the limit" busy={busy} onBusy={onBusy} onSave={save}
      more={<Default text={settings.defaults[setting]!} onUse={() => type(settings.defaults[setting]!)} />}>
      <Field label={`${label}, at most`} hint={hint} error={wrong} below={
        // Its place stays while there is no number, so that nothing below it moves.
        <div class="trial checks-trial">
          {value !== undefined && <WhatItMeans key={present} app={app} setting={setting} value={value}
            off={settings.values[modeOf(form.check)] === "off"} together={both.length === 2 && both[0] === both[1]} />}
        </div>
      }>
        {(input) => <input {...input} inputMode="numeric" autocomplete="off" value={text} onInput={(event) => type(event.currentTarget.value)} />}
      </Field>
    </Part>
  );
}

/** What the limit in the field would have meant. */
function WhatItMeans({ app, setting, value, off, together }: { app: App; setting: string; value: number; off: boolean; together: boolean }) {
  const { answer, current, problem } = useTrial(() => new Trial<{ readonly value: string }, LimitTrial>(app, `${settingPath(setting)}/limit`, (path, query, signal) => app.get(path, { query: { ...query }, signal })),
    [app, setting], (trial) => trial.ask({ value: String(value) }));
  return <p class={classes("trial-count", !current && "is-old")} role="status">{problem || (answer && trialText(answer, { off, together }).join(" "))}</p>;
}

function BinaryGroups({ app, edit, settings, busy, onBusy }: PartProps) {
  const setting = "spam.binary-groups";
  const check = usePatternCheck(app);
  if (settings.set_by[setting]) {
    return <Fixed label="Groups that take binaries" setting={setting} settings={settings} />;
  }
  const present = settings.values[setting]!;
  const groups = edit.value(setting, present);
  const save = async () => {
    if (groups.trim() === present) {
      return unchanged;
    }
    if (!await check.passes(groups.trim())) {
      return seeAbove;
    }
    return await edit.change("POST", settingPath(setting), { value: groups.trim() }, [setting]) && saved;
  };
  return (
    <Part inside title="Groups that take binaries" action="Set the groups" busy={busy} onBusy={onBusy} onSave={save}
      more={<Default text={settings.defaults[setting] || "no others"} onUse={() => edit.type(setting, settings.defaults[setting]!)} />}>
      <PatternField app={app} check={check} label="Groups that take binaries" value={groups} onInput={(text) => edit.type(setting, text)}
        hint="Besides those with “binaries” as a part of their name, which always do. Such as local.files.*. A ! excludes groups. Empty for no others." />
    </Part>
  );
}

function Moderated({ edit, settings, busy, onBusy }: PartProps) {
  const setting = "spam.exempt-moderated";
  if (settings.set_by[setting]) {
    return <section class="account-part" aria-label="Moderated groups"><h2 class="account-title">Moderated groups</h2><Fixed label="Exempt" setting={setting} settings={settings} /></section>;
  }
  const present = settings.values[setting]!;
  const exempt = edit.value(setting, present);
  const save = async () => (
    exempt === present ? unchanged : await edit.change("POST", settingPath(setting), { value: exempt }, [setting]) && saved
  );
  return (
    <Part title="Moderated groups" action="Save" busy={busy} onBusy={onBusy} onSave={save}
      more={<Default text={settings.defaults[setting] === "true" ? "they are left out" : "they are checked"} onUse={() => edit.type(setting, settings.defaults[setting]!)} />}>
      <label class="secret-option">
        <input type="checkbox" checked={exempt === "true"} onChange={(event) => edit.type(setting, String(event.currentTarget.checked))} />
        Leave out articles whose groups here are all moderated
      </label>
      <p class="account-text quiet">A moderator has looked at them already. Without this, the checks and your rules hold there too, which helps if forged approvals bring spam.</p>
    </Part>
  );
}

/** How many rows of the list of hits the question shows. */
const latestRows = 5;

/** Asks before a check drops articles. */
function Dropping({ edit, asked: { form: { check, posts }, plan, latest: { found, total, rows } }, onClose }: { edit: Edit<SpamSettings>; asked: Asked; onClose(done: boolean): void }) {
  const now = Date.now();
  const shown = rows.slice(0, latestRows);
  return (
    <Confirm title={`Set ${check} to drop?`} action={plan.question ? "Make the buffer and set to drop" : "Set to drop"} onClose={onClose}
      onConfirm={() => edit.change("POST", `/spam/checks/${check}/drop`, { buffer_bytes: plan.buffer_bytes }, [modeOf(check)])}>
      <DropNotes plan={plan} posts={posts}>
        {shown.length === 0 ? <p class="checks-line">gonn remembers no hits of this check, so there is nothing yet to judge it by.</p> : <>
          <p class="checks-line">{total > shown.length ? `The latest of its ${numberText(found)} hits in the list, with a flood as one. ` : `Its ${plural(found, "hit")} so far. `}With “drop”, such articles would not have got in:</p>
          {/* It scrolls by itself, and not every browser lets the keyboard into such a box. */}
          <ul class="checks-hits" tabIndex={0} aria-label="Hits of this check, the latest first">
            {shown.map((hit) => (
              <li class="checks-hit" key={hit.id}>
                <bdi>{subjectText(hit)}</bdi>
                <span class="fact-hint quiet">{[
                  hit.sender !== null && <bdi>{visible(hit.sender)}</bdi>, clock(Date.parse(hit.time), now), <>from <bdi>{sourceText(hit)}</bdi></>, countText(hit), hit.hits > 1 && floodText(hit, now),
                ].filter(Boolean).map((part, at) => <>{at > 0 && " · "}{part}</>)}</span>
              </li>
            ))}
          </ul>
        </>}
      </DropNotes>
    </Confirm>
  );
}

// Peers

type Entry = PeerList["peers"][number];

/** Which peers are only reported, whatever the checks and rules say. */
function Peers({ app }: { app: App }) {
  const { data, error, reload } = useLoaded<PeerList>(app, "/peers");
  const [filter, setFilter] = useState("");
  const change = usePeerSpam(app, reload);
  const senders = data?.peers.filter(({ state }) => state.inbound !== null);
  return (
    <section class="account-part" aria-labelledby="spam-peers">
      <h2 id="spam-peers" class="account-title">Peers</h2>
      <p class="account-text">If you trust a peer, let gonn only report its articles. Then none is dropped, whatever the checks and your rules say. By default all peers are checked.</p>
      <Problem error={error} onRetry={() => void reload()} />
      <Problem error={change.error} />
      <p class="checks-said" role="status"><bdi>{change.said}</bdi></p>
      {senders && (
        <Table<Entry> label="What the filter does with the articles of each peer" rows={senders} rowId={({ state }) => state.name} empty="No peer sends you articles."
          {...(senders.length > 10 ? { filter: [filter, setFilter] as const } : {})} columns={[
            { title: "Peer", long: true, text: ({ state }) => state.name, show: ({ state: { name } }) => <a class="link" href={addressOf("/peers/:peer", { peer: name })}><bdi>{name}</bdi></a> },
            { title: "Its articles are", text: ({ state }) => peerSpamText(state), show: ({ state, mark }) => <PeerSpam state={state} busy={change.busy} onChange={(on) => void change.set(state.name, mark, on)} /> },
          ]} />
      )}
    </section>
  );
}

const peerSpamText = ({ spam_report_only: only }: PeerState) => (only ? "only reported" : "checked");

/** The state of a peer in words, and the button for the other one. The page of the peer has it too. */
export function PeerSpam({ state, busy, onChange }: { state: PeerState; busy: boolean; onChange(reportOnly: boolean): void }) {
  const only = state.spam_report_only;
  return (
    <span class="peer-control">
      <span>{peerSpamText(state)}</span>
      <button class="button is-framed" aria-label={only ? `Check the articles of ${state.name}` : `Only report the articles of ${state.name}`} aria-busy={busy} onClick={() => onChange(!only)}>{only ? "Check" : "Only report"}</button>
    </span>
  );
}

function usePeerSpam(app: App, reload: () => Promise<void>) {
  const [state, setState] = useState<{ readonly busy: boolean; readonly said: string; readonly error: unknown }>({ busy: false, said: "", error: undefined });
  return {
    ...state,
    set: async (name: string, mark: string, reportOnly: boolean) => {
      if (state.busy) {
        return;
      }
      setState({ busy: true, said: "", error: undefined });
      let [said, error]: [string, unknown] = [peerSpamSaid(name, reportOnly), undefined];
      try {
        await app.change("POST", `${pathOf(name)}/spam`, { report_only: reportOnly }, { mark });
      } catch (reason) {
        [said, error] = ["", reason];
      }
      await reload();
      setState({ busy: false, said, error });
    },
  };
}

export const peerSpamSaid = (name: string, reportOnly: boolean) =>
  reportOnly ? `The articles of ${name} are only reported from now on.` : `The checks and rules hold for ${name} again.`;
