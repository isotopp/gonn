import { useEffect, useId, useLayoutEffect, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { unreachable } from "../logic/api";
import type { App } from "../logic/app";
import { matches } from "../logic/filter";
import type { PageProps } from "../logic/pages";
import {
  bySection, costsOf, partsOf, referenceOf, sectionOf, textOf, unitsOf, valueOf, waitingForReload,
  type Connected, type Cut, type Present, type Setting, type Settings,
} from "../logic/settings";
import { Confirm } from "../views/confirm";
import { EditNotes, refusalOf, useEdit, type FieldNames } from "../views/edit";
import { Field, type FieldInput } from "../views/field";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";

/** The search and the setting whose form is open are in the address. */
export function SettingsPage({ app, query }: PageProps) {
  const { data, error, reload } = useLoaded<Settings>(app, "/settings");
  const [search, setSearch] = useQuery(app, "q");
  // What was done to the connection of this page, once it was.
  const [cut, setCut] = useState<Cut>();
  // The setting that was just saved.
  const [saved, setSaved] = useState("");
  const id = useId();
  if (cut) {
    return <Moved cut={cut} />;
  }
  const all = data?.settings.flatMap(({ state }) => state ?? []) ?? [];
  const found = all.filter((setting) => setting.key === query.open || matches(search, [
    setting.key, setting.description, sectionOf(setting.key).title, setting.value, textOf(setting, setting.value),
  ]));
  const open = (key: string) => {
    setSaved("");
    app.setQuery({ open: key });
  };
  return (
    <>
      <Problem error={error} onRetry={() => void reload()} />
      {data ? (
        <>
          <div class="settings-bar" role="search">
            <label class="table-filter-label" for={id}>Search</label>
            <input id={id} class="field settings-search" type="search" autocomplete="off" autocapitalize="none" spellcheck={false}
              value={search} onInput={(event) => setSearch(event.currentTarget.value)} />
            <span class="table-count quiet" role="status">{search ? `${found.length} of ${all.length}` : `${all.length} settings`}</span>
            <Reload app={app} settings={all} fileError={data.site_yaml_error} onDone={reload} onCut={setCut} />
          </div>
          {bySection(found).map(({ section, settings }) => (
            <section key={section.title} aria-label={section.title}>
              <header class="settings-header">
                <h2 class="settings-title">{section.title}</h2>
                <a class="link quiet" href={referenceOf(section)} target="_blank" rel="noopener">Reference<span class="spoken"> of {section.title} (opens a new tab)</span></a>
              </header>
              <ul class="settings-list">
                {settings.map((setting) => (
                  <Line key={setting.key} app={app} setting={setting} all={all} isOpen={query.open === setting.key} isSaved={saved === setting.key}
                    onOpen={() => open(setting.key)} onCut={setCut} onClose={(done) => {
                      open("");
                      if (done) {
                        setSaved(setting.key);
                        void reload();
                      }
                    }} />
                ))}
              </ul>
            </section>
          ))}
          {found.length === 0 && <p class="table-empty quiet">No setting has these words.</p>}
        </>
      ) : error === undefined && <p class="quiet">Loading…</p>}
    </>
  );
}

const isDefault = (setting: Setting) => setting.default !== "" && textOf(setting, setting.default) === textOf(setting, setting.value);

function sourceOf(setting: Setting): string {
  const from = setting.source === "flag" ? "from a flag" : setting.source === "env" ? "from a variable" : setting.source === "site.yaml" ? "from site.yaml" : "";
  if (setting.source === "default") {
    return "the default";
  }
  return `${from}${isDefault(setting) ? ", same as the default" : setting.default ? `; the default is ${textOf(setting, setting.default)}` : ""}`;
}

function waitingText(setting: Setting): string {
  const { waiting = "", secret } = setting;
  return secret && waiting !== "" ? "another value" : waiting === "default" && setting.default === "" ? "the default" : textOf(setting, waiting);
}

interface LineProps {
  readonly app: App;
  readonly setting: Setting;
  readonly all: readonly Setting[];
  readonly isOpen: boolean;
  readonly isSaved: boolean;
  onOpen(): void;
  onClose(done: boolean): void;
  onCut(cut: Cut): void;
}

function Line({ app, setting, all, isOpen, isSaved, onOpen, onClose, onCut }: LineProps) {
  const button = useRef<HTMLButtonElement>(null);
  const wasOpen = useRef(isOpen);
  useLayoutEffect(() => {
    if (wasOpen.current && !isOpen) {
      button.current?.focus(); // The form had it.
    }
    wasOpen.current = isOpen;
  }, [isOpen]);
  return (
    <li class="setting" data-key={setting.key}>
      <div class="setting-about">
        <h3 class="setting-key"><bdi>{setting.key}</bdi></h3>
        <p class="setting-text quiet">{setting.description}</p>
      </div>
      <div class="setting-present">
        <p class="setting-value"><bdi>{textOf(setting, setting.value)}</bdi></p>
        <p class="setting-text quiet">{sourceOf(setting)}</p>
      </div>
      {setting.web && !isOpen && <button ref={button} class="button is-framed setting-change" onClick={onOpen}>Change<span class="spoken"> {setting.key}</span></button>}
      {setting.set_by && (
        <p class="setting-note quiet">
          <span class="code">{setting.set_by}</span> gives this value when gonn starts. While it does, a change in site.yaml does nothing.
        </p>
      )}
      {setting.waiting !== undefined && (
        <p class="setting-note is-waiting">
          site.yaml has <bdi>{waitingText(setting)}</bdi>. {
            setting.set_by ? `It counts once gonn starts without ${setting.set_by}.`
              : setting.change === "restart" ? "It takes effect when gonn starts again."
              : "It takes effect with the next reload."}
        </p>
      )}
      {!setting.web && <Elsewhere setting={setting} />}
      <p class="setting-note" role="status" hidden={!isSaved}>{isSaved && "Saved."}</p>
      {setting.web && isOpen && <Form app={app} setting={setting} all={all} onClose={onClose} onCut={onCut} />}
    </li>
  );
}

/** How a setting is changed that the web may not change. */
function Elsewhere({ setting }: { setting: Setting }) {
  const file = <span class="code">site.yaml</span>;
  return (
    <p class="setting-note quiet">
      {setting.change === "restart" ? <>Change it in {file} and start gonn again.</>
        : setting.change === "reload" ? <>Change it in {file} and reload. It cannot be changed here: {setting.web_refusal}.</>
        : <>Change it with <span class="code">gonn config set {setting.key} …</span> It cannot be changed here: {setting.web_refusal}.</>}
    </p>
  );
}

const names: FieldNames = {
  value: "Value in use", source: "Comes from", set_by: "Set by", waiting: "In site.yaml", default: "Default", description: "Description", change: "Takes effect", web: "Can be changed here",
};

function presentOf(all: readonly Setting[], connected: Connected | undefined): Present {
  return { value: (key) => all.find((setting) => setting.key === key)?.value ?? "", connected, protocol: location.protocol, host: location.host };
}

function Form({ app, setting, all, onClose, onCut }: Pick<LineProps, "app" | "setting" | "all" | "onClose" | "onCut">) {
  const path = `/settings/${setting.key}`;
  const edit = useEdit<Setting>(app, path);
  const { data, saving, error } = edit.state;
  const form = useRef<HTMLFormElement>(null);
  // Before a change that costs somebody something: it is asked when it is needed.
  const [asking, setAsking] = useState<{ readonly value: string; readonly connected: Connected | undefined }>();
  const [looking, setLooking] = useState(false);
  const ready = data !== undefined;
  useEffect(() => {
    if (ready) {
      form.current?.querySelector<HTMLElement>("input")?.focus();
    }
  }, [ready]);
  if (!data) {
    return <div class="setting-form"><EditNotes edit={edit} names={names} />{edit.state.loading && <p class="quiet">Loading…</p>}</div>;
  }
  // A change goes into site.yaml, so the form begins with what is there.
  const inFile = data.waiting ?? data.value;
  const parts = partsOf(data.kind, inFile);
  const [number, unit] = [edit.value("value", parts.number), edit.value("unit", parts.unit)];
  const isOn = edit.value("on", inFile === "true");
  const value = data.kind === "boolean" ? String(isOn) : valueOf(data.kind, number, unit);

  const save = async (cut?: Cut): Promise<boolean> => {
    const done = await edit.save("PUT", path, { value });
    // The listener that the answer would have come over may be closed by then.
    if (cut && (done || unreachable(edit.state.error))) {
      onCut(cut);
    } else if (done) {
      onClose(true);
    }
    return done;
  };
  const submit = async () => {
    if (saving || looking) {
      return;
    }
    if (costsOf(data.key, value, presentOf(all, undefined)).warnings.length === 0 || data.set_by) {
      await save();
      return;
    }
    setLooking(true);
    setAsking({ value, connected: await app.get<Connected>("/connected").catch(() => undefined) });
    setLooking(false);
  };
  const costs = asking && costsOf(data.key, asking.value, presentOf(all, asking.connected));
  const refused = refusalOf(error);
  return (
    <>
      <form ref={form} class="setting-form" onSubmit={(event) => {
        event.preventDefault();
        void submit();
      }}>
        <EditNotes edit={edit} names={names} refusedAtField />
        {data.kind === "boolean" ? (
          <>
            <label class="setting-switch">
              <input type="checkbox" role="switch" class="switch" checked={isOn} onChange={(event) => edit.type("on", event.currentTarget.checked)} />
              <span><bdi>{data.key}</bdi> is {isOn ? "on" : "off"}</span>
            </label>
            {refused && <p class="form-error error" role="alert"><bdi>{refused}</bdi></p>}
          </>
        ) : (
          <Field label={<>New value of <bdi>{data.key}</bdi></>} error={refused} hint={hintOf(data)}>
            {(input) => <Input input={input} setting={data} number={number} unit={unit} onNumber={(text) => edit.type("value", text)} onUnit={(name) => edit.type("unit", name)} />}
          </Field>
        )}
        <p class="dialog-actions">
          <button class="button is-main" aria-disabled={saving || looking}>{saving || looking ? "Working…" : data.set_by ? "Save in site.yaml" : "Save"}</button>
          <button type="button" class="button is-framed" onClick={() => onClose(false)}>Cancel</button>
        </p>
      </form>
      {/* Not in the form, which its buttons would send. */}
      {asking && costs && (
        <Confirm title={`Change ${data.key}?`} action={costs.cut ? "Change it and lose this page" : "Change it"} onConfirm={() => save(costs.cut)} onClose={() => setAsking(undefined)}>
          <Warnings warnings={costs.warnings} cut={costs.cut} />
        </Confirm>
      )}
    </>
  );
}

function hintOf(setting: Setting): string {
  const usual = setting.default === "" ? "" : `The default is ${textOf(setting, setting.default)}.`;
  const how = setting.kind === "address" ? "Host and port, such as 0.0.0.0:8443. Empty for none."
    : setting.kind === "integer" && setting.key.endsWith("-bytes") ? "A number of bytes." : "";
  return [how, usual].filter(Boolean).join(" ");
}

function Input({ input, setting, number, unit, onNumber, onUnit }: { input: FieldInput; setting: Setting; number: string; unit: string; onNumber: (text: string) => void; onUnit: (name: string) => void }) {
  const units = unitsOf(setting.kind);
  const isNumber = units.length > 0 || setting.kind.startsWith("integer");
  const field = (
    <input {...input} class={classes(input.class, units.length > 0 && "setting-number")} inputMode={isNumber ? "decimal" : undefined} autocomplete="off" autocapitalize="none" spellcheck={false}
      value={number} onInput={(event) => onNumber(event.currentTarget.value)} />
  );
  return units.length === 0 ? field : (
    <div class="setting-amount">
      {field}
      <select class="field" aria-label="Unit" value={unit} onChange={(event) => onUnit(event.currentTarget.value)}>
        {units.map(({ name }) => <option key={name} value={name}>{name}</option>)}
      </select>
    </div>
  );
}

function Warnings({ warnings, cut }: { warnings: readonly string[]; cut: Cut | undefined }) {
  return (
    <>
      {warnings.map((warning) => <p key={warning}>{warning}</p>)}
      {cut && (
        <>
          <p><strong>You lose this page.</strong> {cut.address ? <>It should then be at <bdi class="code">{cut.address}</bdi></> : cut.unknown}</p>
          <p>This undoes it, on the computer that gonn runs on:<br /><bdi class="code">{cut.undo}</bdi></p>
        </>
      )}
    </>
  );
}

/** What is left of the page after it has cut off itself. */
function Moved({ cut }: { cut: Cut }) {
  const notice = useRef<HTMLElement>(null);
  useEffect(() => {
    const timer = setTimeout(() => notice.current?.focus()); // After the dialog, which gives the focus back.
    return () => clearTimeout(timer);
  }, []);
  return (
    <section ref={notice} class="notice setting-moved" tabIndex={-1} aria-labelledby="moved-title">
      <h2 id="moved-title" class="notice-title">This page is cut off now</h2>
      {cut.address ? <p>It should now be at <a class="link" href={cut.address}><bdi>{cut.address}</bdi></a>. You have to log in there again if that is another host.</p> : <p>{cut.unknown}</p>}
      <p>This undoes the change, on the computer that gonn runs on:<br /><bdi class="code">{cut.undo}</bdi></p>
    </section>
  );
}

/** Reads the files again, with what that brings as far as the settings say it. */
function Reload({ app, settings, fileError, onDone, onCut }: { app: App; settings: readonly Setting[]; fileError: string | undefined; onDone: () => Promise<void>; onCut: (cut: Cut) => void }) {
  const [asking, setAsking] = useState<{ readonly connected: Connected | undefined }>();
  const [said, setSaid] = useState("");
  const waiting = waitingForReload(settings);
  const costs = asking ? waiting.map((setting) => costsOf(setting.key, setting.waiting!, presentOf(settings, asking.connected))) : [];
  const cut = costs.find(({ cut }) => cut)?.cut;
  const reload = async () => {
    try {
      const { text } = await app.change<{ text: string }>("POST", "/reload", {});
      setSaid(text);
    } catch (error) {
      if (!cut || !unreachable(error)) {
        throw error;
      }
    }
    if (cut) {
      onCut(cut);
    } else {
      await onDone();
    }
  };
  return (
    <>
      <button class="button is-framed settings-reload" onClick={() => {
        setSaid("");
        void app.get<Connected>("/connected").catch(() => undefined).then((connected) => setAsking({ connected }));
      }}>Reload the files…</button>
      {fileError && <p class="notice notice-text settings-said error" role="alert">gonn cannot read site.yaml as it is now, so a reload fails and the settings here stay in use: <bdi>{fileError}</bdi></p>}
      {said && <p class="notice notice-text settings-said" role="status"><bdi>{said.trim()}</bdi></p>}
      {asking && (
        <Confirm title="Reload the files?" action={cut ? "Reload and lose this page" : "Reload"} onConfirm={reload} onClose={() => setAsking(undefined)}>
          <p>gonn reads site.yaml and its other files again, such as those of groups, peers and readers, and takes all that was changed there, or nothing if a file has a mistake.</p>
          {waiting.length > 0 ? (
            <>
              <p>These settings change:</p>
              <ul>{waiting.map((setting) => <li key={setting.key}><bdi class="code">{setting.key}</bdi> from <bdi>{textOf(setting, setting.value)}</bdi> to <bdi>{waitingText(setting)}</bdi></li>)}</ul>
            </>
          ) : !fileError && <p>No setting changes.</p>}
          <Warnings warnings={[...new Set(costs.flatMap(({ warnings }) => warnings))]} cut={cut} />
        </Confirm>
      )}
    </>
  );
}
