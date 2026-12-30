import type { ComponentChildren } from "preact";
import { useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { noMark, type App } from "../logic/app";
import { presentOf } from "../logic/edit";
import { base64, effectOf, hasOldFingerprint, madeAt, maxKeyBytes, weaknessOf, type ControlChecks, type ControlKey, resultOf, type KeyOffer, type ListedKey, type NewKey, type Refresh, type Refreshed } from "../logic/control-keys";
import type { PageProps } from "../logic/pages";
import { Confirm, focusHeading } from "../views/confirm";
import { EditNotes, useEdit } from "../views/edit";
import { Fact } from "../views/fact";
import { Field } from "../views/field";
import { JobPanel, useJob } from "../views/jobs";
import { useLoaded } from "../views/load";
import { PatternField } from "../views/patterns";
import { Problem } from "../views/problem";

const pathOf = ({ fingerprint }: ControlKey) => `/control-keys/${encodeURIComponent(fingerprint)}`;

/** The keys whose control messages gonn believes. */
export function ControlKeys({ app }: PageProps) {
  const { data, error, reload } = useLoaded<{ keys: ListedKey[] }>(app, "/control-keys");
  const stats = useLoaded<ControlChecks>(app, "/stats");
  const [done, setDone] = useState<ComponentChildren>();
  const [asking, setAsking] = useState<"import" | "defaults" | "refresh">();
  const checks = stats.data?.control_checks;

  const changed = async (what: ComponentChildren) => {
    setDone(what);
    await Promise.all([reload(), stats.reload()]);
  };

  const refresh = useJob<never, Refresh>(app, "controlkey.refresh", { onEnd: () => void Promise.all([reload(), stats.reload()]) });
  const refreshing = refresh.state.starting || refresh.state.job?.state === "running";

  const ask = (what: typeof asking) => {
    setDone(undefined);
    setAsking(what);
  };

  return (
    <>
      <p class="keys-intro">A signed control message can add and remove whole hierarchies. <strong>Whoever holds a key that is on here can do that for its groups, without asking you.</strong></p>
      <Problem error={error} onRetry={() => void reload()} />
      {checks?.ready === false && (
        <div class="notice problem"><p class="notice-text problem-text error">gonn cannot check signatures now, so no message takes effect by itself: <bdi>{checks.reason}</bdi></p></div>
      )}
      <p class="keys-bar">
        <button class="button is-main" aria-expanded={asking === "import"} onClick={() => ask(asking === "import" ? undefined : "import")}>Import a key…</button>
        <button class="button is-framed" onClick={() => ask("defaults")}>Install the default keys…</button>
        <button class="button is-framed" aria-disabled={refreshing} onClick={() => !refreshing && ask("refresh")}>{refreshing ? "Fetching the keys…" : "Refresh the keys…"}</button>
      </p>
      <div class="keys-done" role="status">{done}</div>
      {asking === "import" && <Import app={app} onClose={(what) => {
        setAsking(undefined);
        focusHeading();
        if (what !== undefined) {
          void changed(what);
        }
      }} />}
      {asking === "defaults" && <Defaults app={app} onDone={changed} onClose={() => setAsking(undefined)} />}
      {asking === "refresh" && (
        <Confirm title="Fetch the published keys?" action="Refresh the keys" onConfirm={() => refresh.start("/control-keys/refresh", {})} onClose={() => setAsking(undefined)}>
          gonn asks ftp.isc.org for the keys of the Big 8 and most others, and www.dana.de for that of de.*. Both see the address of this server.{"\n\n"}
          What is new in a key that you have is added, such as a revocation. Its groups stay, and whether it is on. A key that you do not have is only shown: you decide about it.
        </Confirm>
      )}
      <JobPanel app={app} run={refresh}>
        {({ answer }) => answer && <Found app={app} found={answer} have={data?.keys} onChanged={changed} />}
      </JobPanel>
      {data ? data.keys.length === 0
        ? <p class="table-empty quiet">There are no keys. Each control message that could change your groups waits for you.</p>
        : <ul class="key-list">{data.keys.map((key) => <Key key={key.state.fingerprint} app={app} listed={key} onChanged={changed} onStale={reload} />)}</ul>
        : error === undefined && <p class="quiet">Loading…</p>}
    </>
  );
}

/** What the refresh did with each key, and the new keys that it found. */
function Found({ app, found, have, onChanged }: {
  app: App; found: Refresh; have: readonly ListedKey[] | undefined; onChanged: (what: ComponentChildren) => Promise<void>;
}) {
  const [asking, setAsking] = useState<{ readonly old: Refreshed; readonly offer: NewKey }>();
  if (found.keys.length === 0) {
    return <p class="job-text">There are no keys to refresh. Install the default keys first.</p>;
  }
  const isHere = ({ key }: NewKey) => have?.some(({ state }) => state.fingerprint === key.fingerprint) ?? false;
  return (
    <>
      <dl class="key-facts keys-found">
        {found.keys.map((one) => (
          <Fact key={one.key.fingerprint} name={<Names of={one.key} />} note={one.address !== "" && <>Looked for at <bdi>{one.address}</bdi></>} value={(
            <>
              {resultOf(one)}{one.reason !== "" && <> <bdi>{one.reason}</bdi></>}
              {one.new.map((offer) => (
                <p key={offer.key.fingerprint} class="key-note">
                  {isHere(offer) ? "The new key is imported: " : "There is a new key, which is not imported: "}
                  <bdi class="code">{offer.key.fingerprint}</bdi>{" "}
                  {!isHere(offer) && <button class="button is-framed" onClick={() => setAsking({ old: one, offer })}>Look at the new key…</button>}
                </p>
              ))}
            </>
          )} />
        ))}
      </dl>
      {asking && (
        <Confirm title="Import this new key?" action="Import this key" onClose={() => setAsking(undefined)} onConfirm={async () => {
          const { file, key, shown } = asking.offer;
          await app.change("PUT", pathOf(key), { file, pattern: key.pattern, shown }, { mark: noMark });
          await onChanged(<>Imported, and switched on: <Names of={key} /></>);
        }}>
          Old key: <Names of={asking.old.key} />, {asking.old.key.type}{"\n"}<span class="code">{asking.old.key.fingerprint}</span>{"\n\n"}
          New key: <Names of={asking.offer.key} />, {asking.offer.key.type}, made {madeAt(asking.offer.key, Date.now())}{"\n"}<span class="code">{asking.offer.key.fingerprint}</span>{"\n\n"}
          Compare the fingerprint of the new key, and the type too, with what the hierarchy publishes elsewhere. The names prove nothing.{"\n\n"}
          From then on, a message signed with it adds, changes and removes the groups <bdi>{asking.offer.key.pattern}</bdi> without asking you. The old key stays as it is until you switch it off.
        </Confirm>
      )}
    </>
  );
}

function Names({ of: { user_ids } }: { of: ControlKey }) {
  return <>{user_ids.map((name, at) => <span key={at}>{at > 0 && ", "}<bdi>{name}</bdi></span>)}</>;
}

function Key({ app, listed, onChanged, onStale }: {
  app: App; listed: ListedKey; onChanged: (what: ComponentChildren) => Promise<void>; onStale: () => Promise<void>;
}) {
  const { state: key, mark, validity } = listed;
  const [open, setOpen] = useState<"groups" | "remove">();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const groups = useRef<HTMLButtonElement>(null);
  const path = pathOf(key);

  /** The result is false if the key was no longer as shown. Then the page shows it as it is now. */
  const change = async (method: "POST" | "DELETE", to: string, what: string): Promise<boolean> => {
    setError(undefined);
    try {
      await app.change(method, to, method === "POST" ? {} : undefined, { mark }); // gonn takes no POST without a body.
    } catch (reason) {
      const present = presentOf<ControlKey>(reason);
      if (!present) {
        throw reason;
      }
      if (present.state === null) {
        await onChanged(<>Somebody else has removed <Names of={key} /></>);
      } else {
        setError(reason);
        await onStale();
      }
      return false;
    }
    await onChanged(<>{what} <Names of={key} /></>);
    return true;
  };
  const turn = async () => {
    setBusy(true);
    try {
      await (key.enabled ? change("POST", `${path}/disable`, "Switched off:") : change("POST", `${path}/enable`, "Switched on:"));
    } catch (reason) {
      setError(reason);
    } finally {
      setBusy(false);
    }
  };
  const close = () => {
    setOpen(undefined);
    groups.current?.focus();
  };

  return (
    <li class="key">
      <header class="key-header">
        <h2 class="key-title"><Names of={key} /></h2>
        <span class={key.enabled ? "key-badge is-on" : "key-badge"}>{key.enabled ? "On" : "Off"}</span>
        {validity && <span class="key-badge is-bad">{validity === "revoked" ? "Revoked" : "Expired"}</span>}
        {key.weak && <span class="key-badge is-bad">Weak</span>}
      </header>
      <dl class="key-facts">
        <Fact name="Groups" value={open === "groups"
            ? <Groups app={app} path={path} onSaved={(pattern) => {
              close();
              void onChanged(<>Changed the groups of <Names of={key} /> to <bdi>{pattern}</bdi></>);
            }} onClose={close} />
            : key.pattern} />
        <Fact name="Signed message" note={validity === "expired" && "The key is past its expiry date, and counts all the same. Look whether the hierarchy has published a new one."}
          value={effectOf(key, validity)} />
        <Type of={key} />
        <Made of={key} />
        <Fingerprint of={key} />
      </dl>
      <Problem error={error} />
      <p class="key-actions">
        <button class="button is-framed" aria-disabled={busy} onClick={() => !busy && void turn()}>{key.enabled ? "Switch off" : "Switch on"}</button>
        <button ref={groups} class="button is-framed" aria-expanded={open === "groups"} onClick={() => setOpen(open === "groups" ? undefined : "groups")}>Change the groups…</button>
        <button class="button is-framed is-danger" onClick={() => setOpen("remove")}>Remove…</button>
      </p>
      {open === "remove" && (
        <Confirm title="Remove this key?" action="Remove the key" onConfirm={() => change("DELETE", path, "Removed:")} onClose={() => setOpen(undefined)}>
          <Names of={key} />{"\n"}<span class="code">{key.fingerprint}</span>{"\n\n"}
          Messages signed with it then wait for you, as those by an unknown key. You need its file to import it again. To do without a key for a while, switch it off.
        </Confirm>
      )}
    </li>
  );
}

function Type({ of: key }: { of: ControlKey }) {
  return <Fact name="Type" value={key.type} note={weaknessOf(key)} />;
}

function Made({ of: key }: { of: ControlKey }) {
  return <Fact name="Made" value={madeAt(key, Date.now())} />;
}

function Fingerprint({ of: key }: { of: ControlKey }) {
  return (
    <Fact name="Fingerprint" value={<bdi class="code">{key.fingerprint}</bdi>}
      note={hasOldFingerprint(key) && "Compare the type too: for a key as old as this, somebody can make another one with the same fingerprint, but of another size."} />
  );
}

function Groups({ app, path, onSaved, onClose }: { app: App; path: string; onSaved: (pattern: string) => void; onClose: () => void }) {
  const edit = useEdit<ControlKey>(app, path);
  const { data, saving } = edit.state;
  const pattern = data && edit.value("pattern", data.pattern);
  const form = useRef<HTMLFormElement>(null);
  const isThere = pattern !== undefined;
  useLayoutEffect(() => form.current?.querySelector("input")?.focus(), [isThere]);
  return (
    <>
      <EditNotes edit={edit} names={{ pattern: "Groups", enabled: "On" }} />
      {pattern !== undefined && (
        <form ref={form} onSubmit={(event) => {
          event.preventDefault();
          if (saving || pattern === data?.pattern) {
            return;
          }
          void edit.save("POST", `${path}/pattern`, { pattern }, ["pattern"]).then((saved) => saved && onSaved(pattern));
        }}>
          <PatternField app={app} label="Groups that the key is good for" hint={patternHint} value={pattern} onInput={(value) => edit.type("pattern", value)} />
          <p class="key-note quiet">With only a part of its hierarchy, a checkgroups for the whole of it waits for you.</p>
          <p class="key-actions">
            <button class="button is-main" aria-disabled={saving || pattern === data?.pattern}>{saving ? "Saving…" : "Save"}</button>
            <button type="button" class="button is-framed" onClick={onClose}>Cancel</button>
          </p>
        </form>
      )}
    </>
  );
}

const patternHint = "Such as de.*,!de.example.*. A ! excludes groups. * for all groups is refused.";

/** What was sent to be looked at. The same is imported, whatever is in the form by then. */
interface Sent {
  readonly file: string;
  readonly pattern: string;
  readonly offer: KeyOffer;
}

/** Two steps: gonn reads the file and says what is in it, and then takes this key and no other. */
function Import({ app, onClose }: { app: App; onClose: (done?: ComponentChildren) => void }) {
  const [text, setText] = useState("");
  const [file, setFile] = useState<File>();
  const [pattern, setPattern] = useState("");
  const [sent, setSent] = useState<Sent>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>();
  const [wrongFile, setWrongFile] = useState("");
  const input = useRef<HTMLInputElement | null>(null);
  const title = useRef<HTMLHeadingElement>(null);
  const looking = useMemo(() => new AbortController(), []);
  useLayoutEffect(() => title.current?.focus(), [sent]);
  useLayoutEffect(() => () => looking.abort(), [looking]);

  const choose = (chosen: File | undefined) => {
    const tooLarge = chosen !== undefined && chosen.size > maxKeyBytes;
    setWrongFile(tooLarge ? `This is no key: it is larger than ${maxKeyBytes >> 10} KiB.` : "");
    setFile(tooLarge ? undefined : chosen);
    if (chosen) {
      setText("");
    }
  };
  const type = (typed: string) => {
    setText(typed);
    setFile(undefined);
    setWrongFile("");
    input.current!.value = "";
  };
  const during = async (work: () => Promise<void>) => {
    setBusy(true);
    setError(undefined);
    try {
      await work();
    } catch (reason) {
      setError(reason);
    } finally {
      setBusy(false);
    }
  };
  const ready = !busy && (file !== undefined || text.trim() !== "") && pattern.trim() !== "";
  const look = () => during(async () => {
    const bytes = file ? new Uint8Array(await file.arrayBuffer()) : new TextEncoder().encode(text);
    const body = { file: base64(bytes), pattern };
    setSent({ ...body, offer: await app.ask<KeyOffer>("/control-keys/look", body, looking.signal) });
  });
  const take = ({ file, pattern, offer }: Sent) => during(async () => {
    await app.change("PUT", pathOf(offer.key), { file, pattern, shown: offer.shown }, { mark: noMark });
    onClose(<>Imported, and switched on: <Names of={offer.key} /></>);
  });

  return (
    <section class="key" aria-labelledby="import-title">
      <h2 id="import-title" ref={title} class="key-title" tabIndex={-1}>{sent ? "Is this the right key?" : "Import a key"}</h2>
      {sent && (
        <>
          <p class="key-note"><strong>Compare the fingerprint, and the type too, with what the hierarchy publishes.</strong> The names prove nothing: whoever makes a key writes them.</p>
          <dl class="key-facts">
            <Fingerprint of={sent.offer.key} />
            <Type of={sent.offer.key} />
            <Made of={sent.offer.key} />
            <Fact name="Names in it" value={<Names of={sent.offer.key} />} />
            <Fact name="Groups" value={sent.offer.key.pattern} />
          </dl>
          <p class="key-note">The key is on from then on: a message signed with it adds, changes and removes these groups without asking you. Whether it is expired or revoked shows in the list.</p>
          <Problem error={error} />
          <p class="key-actions">
            <button class="button is-main" aria-disabled={busy} onClick={() => !busy && void take(sent)}>{busy ? "Working…" : "Import this key"}</button>
            <button class="button is-framed" aria-disabled={busy} onClick={() => {
              if (!busy) {
                setSent(undefined);
                setError(undefined);
              }
            }}>Back</button>
          </p>
        </>
      )}
      {/* It stays, so that the way back finds all as it was. */}
      <form hidden={sent !== undefined} onSubmit={(event) => {
        event.preventDefault();
        if (ready) {
          void look();
        }
      }}>
        <p class="key-note">Take the public key from the administration of the hierarchy, and not from a message. gonn shows what is in it before it takes it.</p>
        <Field label="File with the key" error={wrongFile}>
          {(field) => <input {...field} ref={input} type="file" onChange={(event) => choose(event.currentTarget.files?.[0])} />}
        </Field>
        <Field label="Or its text" hint="From BEGIN PGP PUBLIC KEY BLOCK to END PGP PUBLIC KEY BLOCK.">
          {(field) => <textarea {...field} class={`${field.class} key-text`} rows={6} autocomplete="off" autocapitalize="none" spellcheck={false} value={text} onInput={(event) => type(event.currentTarget.value)} />}
        </Field>
        <PatternField app={app} label="Groups that the key is good for" hint={patternHint} value={pattern} onInput={setPattern} />
        {!sent && <Problem error={error} />}
        <p class="key-actions">
          <button class="button is-main" aria-disabled={!ready}>{busy ? "Working…" : "Look at the key"}</button>
          <button type="button" class="button is-framed" onClick={() => onClose()}>Cancel</button>
        </p>
      </form>
    </section>
  );
}

function Defaults({ app, onDone, onClose }: { app: App; onDone: (what: ComponentChildren) => Promise<void>; onClose: () => void }) {
  return (
    <Confirm title="Install the default keys?" action="Install the keys" onClose={onClose} onConfirm={async () => {
      const { text } = await app.change<{ text: string }>("POST", "/control-keys/defaults", {});
      await onDone(<bdi class="keys-answer">{text}</bdi>);
    }}>
      These are the keys of the Big 8 and of de.*, which will be on, and those of at.*, fr.*, nl.* and us.*, which will be off. A key that is not here comes back, also if you removed it. One that is here stays as it is, also if it is off.{"\n\n"}
      The next signed list of a hierarchy whose key is on then adds all of its groups, and removes those that it does not have.
    </Confirm>
  );
}
