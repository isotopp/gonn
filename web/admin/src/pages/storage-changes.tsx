// What changes the storage. Rules, metabufs and new buffers are staged first, and applied
// or dropped together. What is done with a buffer that is there happens at once.

import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { Dialog } from "../../../shared/views/dialog";
import type { App } from "../logic/app";
import { presentOf, type Edit } from "../logic/edit";
import { isRunning, type JobRun } from "../logic/jobs";
import {
  buffersPath, choicesFor, junk, lostText, metabufPath, namePattern, rulePath, ruleRows, sizeText, trash, units,
  type BufferState, type Configuration, type MetabufState, type OneBuffer, type RuleState, type StoragePlan,
} from "../logic/storage";
import { Confirm } from "../views/confirm";
import { EditNotes, SaveButton, Stale, useEdit } from "../views/edit";
import { Fact } from "../views/fact";
import { Field } from "../views/field";
import { JobPanel, useJob } from "../views/jobs";
import { useLoaded } from "../views/load";
import { OutcomeNotice } from "../views/outcome";
import { PatternField } from "../views/patterns";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";

type Run = JobRun<never, { text: string }>;

export interface StorageJobs {
  readonly sync: Run;
  readonly drain: Run;
  readonly remove: Run;
  readonly removeWhenEmpty: Run;
}

/** The jobs that change the storage. One that is under way is there again after a reload of the page. */
export function useStorageJobs(app: App, onEnd: () => void): StorageJobs {
  const use = (kind: string) => {
    const run = useJob<never, { text: string }>(app, kind);
    const { job } = run.state;
    const ended = job && !isRunning(job) ? job.id : undefined;
    const seen = useRef(ended);
    useEffect(() => {
      if (ended !== undefined && ended !== seen.current) {
        onEnd();
      }
      seen.current = ended;
    }, [ended]);
    return run;
  };
  return { sync: use("storage.sync"), drain: use("storage.buffer.drain"), remove: use("storage.buffer.remove"), removeWhenEmpty: use("storage.buffer.autoremove") };
}

export function JobPanels({ app, jobs }: { app: App; jobs: StorageJobs }) {
  return (
    <>
      {Object.entries(jobs).map(([name, run]: [string, Run]) => (
        <JobPanel key={name} app={app} run={run}>{({ answer }) => answer && <p class="job-text"><bdi>{answer.text.trim()}</bdi></p>}</JobPanel>
      ))}
    </>
  );
}

// What is staged

/** Applies all that is staged, or drops it. The questions say what gonn would do at that moment. */
export function StagedActions({ app, run, readable, onAsk, onDropped }: { app: App; run: Run; readable: boolean; onAsk: () => void; onDropped: () => void }) {
  const [asking, setAsking] = useState<"apply" | "drop">();
  const { job, starting } = run.state;
  const busy = starting || (job !== undefined && isRunning(job));
  const ask = (what: "apply" | "drop") => {
    if (!busy) {
      onAsk();
      setAsking(what);
    }
  };
  return (
    <>
      <p class="staged-actions">
        {readable && <button class="button is-main" aria-disabled={busy} onClick={() => ask("apply")}>{busy ? "Applying…" : "Apply…"}</button>}
        <button class="button is-framed" aria-disabled={busy} onClick={() => ask("drop")}>Drop…</button>
      </p>
      {asking && <Asking app={app} what={asking} run={run} onDropped={onDropped} onClose={() => setAsking(undefined)} />}
    </>
  );
}

function Asking({ app, what, run, onDropped, onClose }: { app: App; what: "apply" | "drop"; run: Run; onDropped: () => void; onClose: () => void }) {
  const { data: plan, error, reload } = useLoaded<StoragePlan>(app, "/storage/plan");
  if (!plan) {
    return <Problem error={error} onRetry={() => void reload()} />;
  }
  if (what === "drop") {
    return (
      <Confirm title="Drop all that is staged?" action="Drop it" onClose={onClose} onConfirm={async () => {
        await app.change("POST", "/storage/discard", { shown: plan.shown });
        onDropped();
      }}>
        The storage stays as it is now. No article is lost. What was staged has to be entered again if you want it later.
      </Confirm>
    );
  }
  if (plan.refusal !== undefined) {
    return (
      <Dialog id="plan" title="gonn cannot apply this" onClose={onClose}>
        <div class="dialog-text">
          <p class="plan-line error"><bdi>{plan.refusal}</bdi></p>
          <p class="plan-line">Nothing was changed. This is what it would do:</p>
          <Plan plan={plan} />
        </div>
      </Dialog>
    );
  }
  return (
    <Confirm title="Apply what is staged?" action="Apply" onClose={onClose} onConfirm={() => run.start("/storage/apply", { shown: plan.shown })}>
      <Plan plan={plan} />
      <p class="plan-line">No article is lost. gonn goes on taking articles meanwhile. Nobody can stop it once it runs, and a buffer cannot be made smaller later.</p>
    </Confirm>
  );
}

function Plan({ plan }: { plan: StoragePlan }) {
  const rules = plan.rules && ruleRows(plan.rules).filter(({ staged }) => staged).length;
  const { makes, bytes, makes_metabufs: made, deletes_metabufs: deleted, free_bytes: free, keep_free_bytes: keep } = plan;
  return (
    <>
      <ul class="staged-list">
        {made.map((name) => <li key={`metabuf ${name}`}>Makes metabuf <bdi>{name}</bdi></li>)}
        {makes.map((buffer) => <li key={`buffer ${buffer.name}`}>Makes buffer <bdi>{buffer.name}</bdi> of {sizeText(buffer.bytes)} in metabuf <bdi>{buffer.metabuf}</bdi></li>)}
        {deleted.map((name) => <li key={`old ${name}`}>Deletes metabuf <bdi>{name}</bdi>, which has no buffers</li>)}
        {rules ? <li>Puts {rules === 1 ? "the change of a rule" : `the changes of ${rules} rules`} in effect, for articles that come from then on</li> : null}
      </ul>
      <dl class="facts plan-facts">
        <Fact name="Space it takes" value={sizeText(bytes)} />
        <Fact name="Free now" value={free === null ? "Not known" : sizeText(free)} />
        <Fact name="Has to stay free" value={sizeText(keep)} />
      </dl>
    </>
  );
}

// The forms. The address says which one is open, so that it is there again after a login.

/** What the page is to change: "metabuf", "buffer", "buffer main", "rule" or "rule local". */
export function useOpenForm(app: App): readonly [what: string, name: string, open: (form: string) => void] {
  const [form, open] = useQuery(app, "change");
  const at = form.indexOf(" ");
  return at < 0 ? [form, "", open] : [form.slice(0, at), form.slice(at + 1), open];
}

interface FormProps {
  readonly app: App;
  /** The storage as it is staged, or as it is if nothing is. */
  readonly next: Configuration;
  /** It was staged, or not. The words say what. */
  onClose(staged?: string): void;
}

const plain = { autocomplete: "off", autocapitalize: "none", spellcheck: false } as const;
const nameHint = "Letters, digits, dots, dashes and underscores. It cannot be changed later.";
/** What the browser checks of a name. It would take "." for a part of the path. */
const nameRules = { required: true, pattern: namePattern, maxLength: 128, title: nameHint } as const;

/** The focus goes to it when it opens. */
function Form<S>({ title, edit, names, action, onSave, onClose, children, extra }: {
  title: ComponentChildren; edit: Edit<S>; names: Readonly<Record<string, string>>; action: string;
  onSave: () => Promise<void>; onClose: () => void; children: ComponentChildren; extra?: ComponentChildren;
}) {
  const heading = useRef<HTMLHeadingElement>(null);
  useLayoutEffect(() => {
    const timer = setTimeout(() => heading.current?.focus());
    return () => clearTimeout(timer);
  }, []);
  const gone = edit.state.stale?.now === null;
  return (
    <form class="storage-form" aria-labelledby="storage-form" onSubmit={(event) => {
      event.preventDefault();
      if (!gone) {
        void onSave();
      }
    }}>
      <h3 id="storage-form" class="storage-form-title" tabIndex={-1} ref={heading}>{title}</h3>
      <EditNotes edit={edit} names={names} />
      {children}
      <p class="group-actions">
        {!gone && <SaveButton edit={edit}>{action}</SaveButton>}
        {!gone && extra}
        <button type="button" class="button is-framed" onClick={onClose}>Cancel</button>
      </p>
    </form>
  );
}

export function NewMetabuf({ app, onClose }: FormProps) {
  const edit = useEdit<MetabufState>(app, "/storage/metabufs", { isNew: true });
  const name = edit.value("name", "").trim();
  return (
    <Form title="A new metabuf" edit={edit} names={{ members: "Buffers" }} action="Stage it" onClose={() => onClose()} onSave={async () => {
      if (await edit.save("POST", metabufPath(name), {})) {
        onClose(`Metabuf ${name} is staged. It needs a buffer before a rule can send articles to it.`);
      }
    }}>
      <Field label="Name" hint={nameHint}>{(input) => <input {...input} {...plain} {...nameRules} value={edit.value("name", "")} onInput={(event) => edit.type("name", event.currentTarget.value)} />}</Field>
    </Form>
  );
}

export function NewBuffer({ app, next, metabuf: given, onClose }: FormProps & { metabuf: string }) {
  const edit = useEdit<BufferState>(app, "/storage/buffers", { isNew: true });
  const name = edit.value("name", "").trim();
  const metabuf = edit.value("metabuf", given);
  return (
    <Form title="A new buffer" edit={edit} names={{ capacity_bytes: "Size in bytes", auto_remove: "Deleted when empty" }} action="Stage it" onClose={() => onClose()} onSave={async () => {
      if (await edit.save("POST", buffersPath(name), { size: edit.value("size", "").trim() + edit.value("unit", "GiB"), metabuf })) {
        onClose(`Buffer ${name} is staged.`);
      }
    }}>
      <Field label="Name" hint={nameHint}>{(input) => <input {...input} {...plain} {...nameRules} value={edit.value("name", "")} onInput={(event) => edit.type("name", event.currentTarget.value)} />}</Field>
      <Field label="Size" hint="It takes all of this from the disk when it is applied, and its size cannot be changed later.">
        {(input) => (
          <span class="size-field">
            <input {...input} {...plain} required inputMode="numeric" pattern="[0-9]+" title="A whole number" value={edit.value("size", "")} onInput={(event) => edit.type("size", event.currentTarget.value)} />
            <select class="field" aria-label="Unit" value={edit.value("unit", "GiB")} onChange={(event) => edit.type("unit", event.currentTarget.value)}>
              {units.map((unit) => <option key={unit}>{unit}</option>)}
            </select>
          </span>
        )}
      </Field>
      <Field label="Metabuf" hint="Several buffers in one metabuf are written in turn.">
        {(input) => (
          <select {...input} value={metabuf} onChange={(event) => edit.type("metabuf", event.currentTarget.value)}>
            <option value="">The one with the name of the buffer</option>
            {next.metabufs.map(({ name }) => <option key={name} value={name}>{name}</option>)}
          </select>
        )}
      </Field>
    </Form>
  );
}

export const ruleFields = { groups: "Takes", to: "Goes to", before: "Before the rule" };

export function RuleForm({ app, next, name: present, onClose }: FormProps & { name: string }) {
  const isNew = present === "";
  const edit = useEdit<RuleState>(app, isNew ? "/storage/rules" : rulePath(present), { isNew });
  const { data, loadError } = edit.state;
  if (!isNew && !data) {
    return loadError === undefined ? <p class="quiet">Loading…</p> : (
      <>
        <Problem error={loadError} onRetry={() => void edit.reload()} />
        <p class="group-actions"><button class="button is-framed" onClick={() => onClose()}>Cancel</button></p>
      </>
    );
  }
  const name = isNew ? edit.value("name", "").trim() : present;
  const groups = edit.value("groups", data?.groups ?? "");
  const choices = choicesFor(next);
  const to = edit.value("to", data?.to ?? choices[0] ?? trash);
  const rest = data?.groups === "*" && data.before === "";
  return (
    <Form title={isNew ? "A new rule" : <>Rule <bdi>{present}</bdi></>} edit={edit} names={ruleFields} action={isNew ? "Stage it" : "Stage the change"} onClose={() => onClose()}
      onSave={async () => {
        if (await edit.save("PUT", rulePath(name), { groups: groups.trim(), to, before: edit.value("before", "") })) {
          onClose(`Rule ${name} is staged.`);
        }
      }}
      extra={!isNew && !rest && (
        <button type="button" class="button is-framed" onClick={async () => {
          if (await edit.save("DELETE", rulePath(name))) {
            onClose(`The removal of rule ${name} is staged.`);
          }
        }}>Stage its removal</button>
      )}>
      {isNew && <Field label="Name" hint={nameHint}>{(input) => <input {...input} {...plain} {...nameRules} value={edit.value("name", "")} onInput={(event) => edit.type("name", event.currentTarget.value)} />}</Field>}
      {rest ? <p>It takes everything that no other rule takes, so it stays the last one.</p>
        : <PatternField app={app} label="Takes" hint="Such as comp.*,!comp.test. A ! excludes groups. The rule takes an article if one of its groups matches." value={groups} onInput={(value) => edit.type("groups", value)} />}
      <Field label="Goes to" hint={`A metabuf with an active or staged buffer. With ${trash}, gonn does not store the articles.`}>
        {(input) => (
          <select {...input} value={to} onChange={(event) => edit.type("to", event.currentTarget.value)}>
            {[...new Set([...choices, trash, to])].map((each) => <option key={each} value={each}>{each}</option>)}
          </select>
        )}
      </Field>
      {!rest && (
        <Field label="Place" hint="The first rule that takes one of the groups decides.">
          {(input) => (
            <select {...input} value={edit.value("before", "")} onChange={(event) => edit.type("before", event.currentTarget.value)}>
              <option value="">{isNew ? "Before the last rule" : "Where it is"}</option>
              {next.rules.filter((rule) => rule.name !== name).map((rule) => <option key={rule.name} value={rule.name}>Before {rule.name}</option>)}
            </select>
          )}
        </Field>
      )}
    </Form>
  );
}

/** Asks for the removal of a metabuf without buffers. It is only staged. */
export function MetabufRemoval({ app, name, onClose }: { app: App; name: string; onClose: (staged?: string) => void }) {
  const edit = useEdit<MetabufState>(app, metabufPath(name));
  const { data, loadError, stale } = edit.state;
  if (stale) {
    return <Stale stale={stale} names={{ members: "Buffers" }} onDiscard={undefined} />;
  }
  if (!data) {
    return <Problem error={loadError} onRetry={() => void edit.reload()} />;
  }
  return (
    <Confirm title={`Remove metabuf ${name}?`} action="Stage its removal" onConfirm={() => edit.change("DELETE", metabufPath(name))}
      onClose={(done) => {
        if (done || !edit.state.stale) {
          onClose(done ? `The removal of metabuf ${name} is staged.` : undefined);
        }
      }}>
      It has no buffers, so no article is lost. It goes when the staged changes are applied. gonn refuses this as long as a rule names it.
    </Confirm>
  );
}

// A buffer that is there

type Deed = "retire" | "drain" | "remove" | "remove-when-empty";

/**
 * What can be done with a buffer, and then the question before it. A question sends the
 * mark of what this dialog showed.
 */
export function BufferActions({ app, name, jobs, onClose, onDone }: { app: App; name: string; jobs: StorageJobs; onClose: () => void; onDone: (said?: string) => void }) {
  const { data, error, reload } = useLoaded<OneBuffer>(app, buffersPath(name));
  const [deed, setDeed] = useState<Deed>();
  const [stale, setStale] = useState<{ readonly before: BufferState; readonly now: BufferState | null }>();
  if (stale) {
    return <Stale stale={stale} names={{ capacity_bytes: "Size in bytes", auto_remove: "Deleted when empty" }} onDiscard={undefined} />;
  }
  if (!data) {
    return <Problem error={error} onRetry={() => void reload()} />;
  }
  const { state, now, mark } = data;
  const articles = now?.articles ?? null;
  const retired = state.state === "retired";
  if (deed === undefined) {
    const choice = (what: Deed, button: string, text: string) => (
      <li class="deed">
        <button class={`button is-framed${what === "retire" ? "" : " is-danger"}`} onClick={() => setDeed(what)}>{button}</button>
        <span class="quiet">{text}</span>
      </li>
    );
    return (
      <Dialog id="buffer" title={`Buffer ${name}`} onClose={onClose}>
        <div class="dialog-text">
          <dl class="facts">
            <Fact name="Metabuf" value={state.metabuf || "none"} />
            <Fact name="Size" value={state.capacity_bytes === null ? "unknown" : sizeText(state.capacity_bytes)} />
            <Fact name="State" value={`${state.state}${now?.current ? ", written to now" : ""}${state.auto_remove ? ", deleted when empty" : ""}`} />
            <Fact name="Articles" value={articles === null ? "not counted yet" : articles.toLocaleString("en-GB")} />
          </dl>
          <ul class="deeds">
            {!retired && choice("retire", "Retire…", "It takes no new articles any more. Those in it stay until they expire.")}
            {choice("drain", "Drain…", "All its articles are gone at once.")}
            {retired && now?.ready_for_removal !== false && choice("remove", "Delete…", "It is empty, so it can go, with its file.")}
            {retired && now?.ready_for_removal !== true && !state.auto_remove && choice("remove-when-empty", "Delete when empty…", "gonn deletes it once its last article has expired.")}
          </ul>
          {!retired && <p class="plan-line quiet">Only a retired buffer can be deleted.</p>}
        </div>
      </Dialog>
    );
  }
  const change = async (work: () => Promise<unknown>) => {
    try {
      await work();
      return true;
    } catch (reason) {
      const present = presentOf<BufferState>(reason);
      if (!present) {
        throw reason;
      }
      setStale({ before: state, now: present.state });
      return false;
    }
  };
  const path = `${buffersPath(name)}/${deed}`;
  const start = (run: Run) => change(() => run.start(path, {}, { mark }));
  const close = (done: boolean) => {
    if (done) {
      onDone(deed === "retire" ? `Buffer ${name} is retired. It takes no new articles.` : undefined);
    } else {
      setDeed(undefined); // To the choice, or to what is different.
    }
  };
  const size = state.capacity_bytes === null ? "its space" : sizeText(state.capacity_bytes);
  switch (deed) {
    case "retire": return (
      <Confirm key={deed} title={`Retire ${name}?`} action="Retire it" onClose={close} onConfirm={() => change(() => app.change("POST", path, {}, { mark }))}>
        <p class="plan-line">This happens at once, and nobody can undo it. No article is lost now: those in it stay readable until they expire. But its metabuf has {size} less for new ones, so it keeps them for a shorter time.</p>
        {state.metabuf === junk && <p class="plan-line">If it is the last active buffer of {junk}, gonn no longer keeps articles for unknown groups.</p>}
      </Confirm>
    );
    case "drain": return (
      <Confirm key={deed} name={name} title={`Drain ${name}?`} action="Throw its articles away" onClose={close} onConfirm={() => start(jobs.drain)}>
        <p class="plan-line">{lostText(articles)} Nobody can bring them back.</p>
        {!retired && <p class="plan-line"><strong>This buffer is active{now?.current && " and is written to now"}.</strong> It goes on taking new articles afterwards. If you want to be rid of it, retire it first.</p>}
        <p class="plan-line">It runs in the background, and nobody can stop it.</p>
      </Confirm>
    );
    case "remove": return (
      <Confirm key={deed} name={name} title={`Delete ${name}?`} action="Delete the buffer" onClose={close} onConfirm={() => start(jobs.remove)}>
        <p class="plan-line">gonn deletes the buffer and its file, which frees {size}. It does so only if no article is in it any more, so none is lost. Nobody can bring the buffer back.</p>
      </Confirm>
    );
    case "remove-when-empty": return (
      <Confirm key={deed} name={name} title={`Delete ${name} when it is empty?`} action="Delete it when empty" onClose={close} onConfirm={() => start(jobs.removeWhenEmpty)}>
        <p class="plan-line">{articles === null ? "Its articles" : articles === 1 ? "Its article" : `Its ${articles.toLocaleString("en-GB")} articles`} can be read until they expire as always. Then gonn deletes the buffer and its file by itself, which frees {size}. Nobody can take this back.</p>
      </Confirm>
    );
  }
}

/** Says what was staged or done. It gets the focus. */
export function Said({ text }: { text: string }) {
  return <OutcomeNotice title={text} about={text} />;
}
