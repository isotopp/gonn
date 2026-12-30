// The modes and limits of the checks of the spam filter, and what it leaves out.

import { useEffect, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import type { App } from "../logic/app";
import type { Edit } from "../logic/edit";
import type { JobRun } from "../logic/jobs";
import type { PageProps } from "../logic/pages";
import { typingPause } from "../logic/patterns";
import { pathOf, type PeerList, type PeerState } from "../logic/peers";
import { addressOf } from "../logic/place";
import {
  checkForms, hitSource, limitProblem, modeOf, modes, settingPath, spamSettingNames, trialText,
  type CheckForm, type DropPlan, type LatestHits, type LimitTrial, type Mode, type SpamSettings,
} from "../logic/spam-checks";
import { clock } from "../logic/time";
import { numberText, seeAbove, unchanged } from "../logic/words";
import { Confirm } from "../views/confirm";
import { EditNotes, useEdit } from "../views/edit";
import { Choice, Field } from "../views/field";
import { JobPanel, useJob } from "../views/jobs";
import { PageLink } from "../views/link";
import { useLoaded } from "../views/load";
import { OutcomeNotice } from "../views/outcome";
import { Part } from "../views/part";
import { PatternField, usePatternCheck } from "../views/patterns";
import { Problem } from "../views/problem";
import { Table } from "../views/table";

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
  readonly latest: LatestHits;
}

type MakingBuffer = JobRun<unknown, { readonly text: string }>;

export function SpamChecksPage({ app }: PageProps) {
  const edit = useEdit<SpamSettings>(app, "/spam/settings");
  const [busy, setBusy] = useState(false);
  const [asked, setAsked] = useState<Asked>();
  /** The check that was just set to drop. */
  const [dropping, setDropping] = useState<Asked>();
  const making = useJob<unknown, { readonly text: string }>(app, "spam.drop");
  const { job } = making.state;
  useEffect(() => {
    if (job?.state === "done") {
      void edit.ended(job.about);
    }
  }, [job?.state, job?.started, edit]);
  const settings = edit.state.data;
  // A rule that is set to drop is a job of the same kind.
  const ours = settings && job?.about.every((name) => name in settings.values);
  const part = settings && { app, edit, settings, busy, onBusy: (busy: boolean) => {
    setBusy(busy);
    if (busy) {
      setDropping(undefined);
    }
  } };
  return (
    <>
      <EditNotes edit={edit} names={spamSettingNames} />
      {!settings && !edit.state.loadError && <p class="quiet">Loading…</p>}
      {ours && <JobPanel app={app} run={making}>{({ answer }) => answer && <p class="checks-answer"><bdi>{answer.text}</bdi></p>}</JobPanel>}
      {dropping && (
        <OutcomeNotice title={`${dropping.form.check} drops articles now`} about={dropping}>
          <p class="notice-text">Look at its hits again in a day. The way back is “report”, but what was dropped until then stays away.</p>
        </OutcomeNotice>
      )}
      {part && <>
        {checkForms.map((form) => <Check key={form.check} {...part} form={form} onDrop={setAsked} />)}
        <Moderated {...part} />
      </>}
      <Peers app={app} />
      {asked && <Dropping edit={edit} asked={asked} making={making} onClose={(done) => {
        setAsked(undefined);
        if (!done) {
          edit.forget([modeOf(asked.form.check)]); // The form must not look as if it drops.
        }
        // A job says itself what becomes of it.
        if (done && asked.plan.question === "") {
          setDropping(asked);
        }
      }} />}
    </>
  );
}

function Check({ form, onDrop, ...part }: PartProps & { form: CheckForm; onDrop(asked: Asked): void }) {
  const { check, finds, limits } = form;
  const title = `check-${check}`;
  return (
    <section class="account-part" aria-labelledby={title}>
      <h2 id={title} class="account-title">{check}<span class="fact-hint quiet checks-finds">finds {finds}</span></h2>
      <p class="account-text"><PageLink to="/spam/hits" query={{ check }}>The hits of this check</PageLink></p>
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
      const [plan, latest] = await Promise.all([app.get<DropPlan>("/spam/drop"), app.get<LatestHits>(`/spam/checks/${check}/latest`)]);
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
          {value !== undefined && <Trial key={present} app={app} setting={setting} value={value}
            off={settings.values[modeOf(form.check)] === "off"} together={both.length === 2 && both[0] === both[1]} />}
        </div>
      }>
        {(input) => <input {...input} inputMode="numeric" autocomplete="off" value={text} onInput={(event) => type(event.currentTarget.value)} />}
      </Field>
    </Part>
  );
}

/** What the limit in the field would have meant. It is asked for after a pause in typing. */
function Trial({ app, setting, value, off, together }: { app: App; setting: string; value: number; off: boolean; together: boolean }) {
  const [asked, setAsked] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => setAsked(value), typingPause);
    return () => clearTimeout(timer);
  }, [value]);
  const { data, error } = useLoaded<LimitTrial>(app, `${settingPath(setting)}/limit`, { query: { value: String(asked) } });
  return (
    <>
      <Problem error={error} />
      <p class={classes("trial-count", data?.value !== value && "is-old")} role="status">{data && !error && trialText(data, { off, together }).join(" ")}</p>
    </>
  );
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

/** Asks before a check drops articles. */
function Dropping({ edit, making, asked: { form: { check, posts }, plan: { question, no_copies }, latest: { found, hits } }, onClose }: {
  edit: Edit<SpamSettings>; making: MakingBuffer; asked: Asked; onClose(done: boolean): void;
}) {
  const setting = modeOf(check);
  const now = Date.now();
  return (
    <Confirm title={`Set ${check} to drop?`} action={question ? "Make the buffer and set to drop" : "Set to drop"} onClose={onClose}
      onConfirm={() => (question
        ? edit.begin((mark) => making.start(`/spam/checks/${check}/drop`, undefined, { mark }))
        : edit.change("POST", settingPath(setting), { value: "drop" }, [setting]))}>
      <p class="checks-line">
        <strong>The peers and the authors of dropped articles are not told.</strong> Nobody but you can notice a mistake, and what was dropped does not come back.
        {posts && " A reader of yours whose post is hit gets an error and keeps the text."}
      </p>
      {hits.length === 0 ? <p class="checks-line">gonn remembers no hits of this check, so there is nothing yet to judge it by.</p> : <>
        <p class="checks-line">{found > hits.length ? `The latest ${hits.length} of its ${numberText(found)} hits in the list. ` : "Its hits so far. "}With “drop”, such articles would not have got in:</p>
        <ul class="checks-hits">
          {hits.map((hit) => (
            <li class="checks-hit" key={`${hit.time} ${hit.message_id}`}>
              <bdi>{hit.subject ?? "(The article is gone.)"}</bdi>
              <span class="fact-hint quiet">{hit.sender !== null && <><bdi>{hit.sender}</bdi> · </>}{clock(Date.parse(hit.time), now)} · from <bdi>{hitSource(hit)}</bdi>{hit.limit > 0 && ` · ${numberText(hit.count)}, over ${numberText(hit.limit)}`}</span>
            </li>
          ))}
        </ul>
      </>}
      {question ? <p class="checks-line"><strong>{question}?</strong> If you cancel, nothing changes.</p>
        : <p class="checks-line">{no_copies ? "This site carries a group called spam, so gonn keeps no copies of dropped articles." : "The group spam keeps a copy of each for a while, which only you see."}</p>}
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
