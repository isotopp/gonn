// The accounts of readers: the list, one account, and a new one. They need full access.
// The metrics of the readers have a page of their own (metrics.tsx), for all accounts.

import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { ApiError, unreachable } from "../logic/api";
import type { Edit } from "../logic/edit";
import type { PageProps } from "../logic/pages";
import { makePassword, passwordProblem } from "../logic/password";
import { addressOf } from "../logic/place";
import {
  limitProblem, limitToSend, nameProblem, ownLimitsText, pathOf, removed, sessionsEnd, siteLimitsText,
  type Reader, type ReadersFound, type ReaderState,
} from "../logic/readers";
import { Confirm, focusHeading } from "../views/confirm";
import { EditNotes, useEdit, type FieldNames } from "../views/edit";
import { Fact } from "../views/fact";
import { Field } from "../views/field";
import { useLoaded } from "../views/load";
import { PasswordChoice, ShownPassword, type ChosenPassword } from "../views/password";
import { PatternField } from "../views/patterns";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { Table } from "../views/table";

const accountOf = (reader: string) => addressOf("/reader-accounts/:reader", { reader });

// All accounts

export function ReaderAccountsPage({ app, query }: PageProps) {
  const [filter] = useQuery(app, "filter");
  const [state] = useQuery(app, "state");
  const { data, error, loading, reload } = useLoaded<ReadersFound>(app, "/reader-accounts", {
    query: { filter, state, offset: /^\d{1,9}$/.test(query.from ?? "") ? query.from : undefined },
  });
  const list = useRef<HTMLDivElement>(null);
  const turnTo = (offset: number) => {
    app.setQuery({ from: offset > 0 ? String(offset) : "" });
    list.current?.focus({ preventScroll: true });
    list.current?.scrollIntoView();
  };
  return (
    <>
      <div class="accounts-bar">
        <Field label="Filter">
          {(input) => (
            <input {...input} type="search" placeholder="Name or groups" autocomplete="off" autocapitalize="none" spellcheck={false} value={filter}
              onInput={(event) => app.setQuery({ filter: event.currentTarget.value, from: "" })} />
          )}
        </Field>
        <Field label="Which">
          {(input) => (
            <select {...input} value={state} onChange={(event) => app.setQuery({ state: event.currentTarget.value, from: "" })}>
              <option value="">All</option>
              <option value="enabled">Enabled</option>
              <option value="disabled">Disabled</option>
            </select>
          )}
        </Field>
        <a class="button is-main accounts-add" href={addressOf("/new-reader")}>Add a reader</a>
      </div>
      <Problem error={error} onRetry={() => void reload()} />
      {!data && !error && <p class="quiet">Loading…</p>}
      {data && (
        <div ref={list} class="accounts-list" tabIndex={-1} role="group" aria-label="Accounts" aria-busy={loading}>
          <p class="quiet accounts-count" role="status">{countText(data)}</p>
          <Table<Reader> label="Reader accounts" rows={data.readers} rowId={({ username }) => username}
            empty={data.all === 0 ? "There are no reader accounts yet." : "Nothing matches the filter."} columns={[
              { title: "Reader", text: ({ username }) => username, show: ({ username }) => <a class="link" href={accountOf(username)}><bdi>{username}</bdi></a> },
              { title: "State", text: stateText, show: (reader) => (reader.enabled ? "Enabled" : <strong>Disabled</strong>) },
              { title: "Groups", text: ({ groups }) => groups, show: ({ groups }) => <Patterns text={groups} /> },
              { title: "Moderates", text: ({ moderates }) => moderates, show: ({ moderates }) => <Patterns text={moderates} /> },
              { title: "Own limits an hour", text: (reader) => ownLimitsText(reader) || "–" },
            ]} />
          {data.found > data.at_once && (
            <nav class="accounts-turn" aria-label="Parts of the list">
              <button class="button is-framed" disabled={data.offset === 0} onClick={() => turnTo(data.offset - data.at_once)}>Previous</button>
              <button class="button is-framed" disabled={data.offset + data.at_once >= data.found} onClick={() => turnTo(data.offset + data.at_once)}>Next</button>
              <span class="quiet">{countText(data)}</span>
            </nav>
          )}
          <p class="quiet">An account without limits of its own has those of the site: {siteLimitsText(data.site_limits)}.</p>
        </div>
      )}
    </>
  );
}

const stateText = ({ enabled }: Reader) => (enabled ? "Enabled" : "Disabled");

function countText({ offset, readers, found, all }: ReadersFound): string {
  const [first, last, matching, total] = [offset + 1, offset + readers.length, found, all].map((number) => number.toLocaleString("en"));
  const of = found === all ? `${total}` : `${matching} that match, of ${total}`;
  return readers.length === found ? (found === all ? `${total} in all` : `${matching} of ${total} match`) : `${first} to ${last} of ${of}`;
}

/** How many patterns a row of the list shows. */
const shownPatterns = 5;

/** Patterns that can break after each comma. The rest is on the page of the account. */
function Patterns({ text }: { text: string }) {
  const all = text.split(",");
  return text === "" ? <span class="quiet">none</span> : (
    <>
      <bdi>{all.slice(0, shownPatterns).map((pattern, at) => <>{at > 0 && <>,<wbr /></>}{pattern}</>)}</bdi>
      {all.length > shownPatterns && <span class="quiet"> and {all.length - shownPatterns} more</span>}
    </>
  );
}

// One account

const names: FieldNames = {
  username: "Name", enabled: "Enabled", groups: "Groups", moderates: "Moderates", posts_per_hour: "Posts an hour", moderated_posts_per_hour: "Posts to moderators an hour",
  "site_limits.posts_per_hour": "The site's limit of posts", "site_limits.moderated_posts_per_hour": "The site's limit of posts to moderators",
};

const saved = "Saved. It holds at once, also for open sessions.";
const unchanged = "gonn has this already.";

export function ReaderAccountPage({ app, params }: PageProps) {
  const name = params.reader!;
  const path = pathOf(name);
  const edit = useEdit<ReaderState>(app, path);
  // Two changes at once would have the same mark.
  const [busy, setBusy] = useState(false);
  const { data, loadError, stale } = edit.state;
  const list = <a class="link" href={addressOf("/reader-accounts")}>All reader accounts</a>;
  if (!data && loadError instanceof ApiError && loadError.code === "not_found") {
    return <><p>There is no reader with this name.</p><p>{list}</p></>;
  }
  const part = { busy, onBusy: setBusy };
  return (
    <>
      <EditNotes edit={edit} names={names} />
      {!data && !loadError && <p class="quiet">Loading…</p>}
      {stale?.now === null ? <p>{list}</p> : data && (
        <>
          <StatePart {...part} name={name} edit={edit} reader={data} />
          <PasswordPart {...part} name={name} edit={edit} />
          <GroupsPart {...part} app={app} name={name} edit={edit} reader={data} />
          <ModeratesPart {...part} app={app} name={name} edit={edit} reader={data} />
          <LimitsPart {...part} name={name} edit={edit} reader={data} />
          <RemovePart {...part} name={name} edit={edit} onRemoved={() => app.go(addressOf("/reader-accounts"))} />
        </>
      )}
    </>
  );
}

interface PartProps {
  readonly name: string;
  readonly edit: Edit<ReaderState>;
  /** Whether another part of the page changes something. */
  readonly busy: boolean;
  onBusy(busy: boolean): void;
}

/**
 * A form of its own for a part of the account, as each has its own command. `onSave`
 * returns what to say, or false if nothing was done and the page says why.
 */
function Part({ title, action, main, busy, onBusy, onSave, onCancel, children }: {
  title: string; action: string; main?: boolean; busy: boolean; onBusy(busy: boolean): void; onSave: () => Promise<string | false>; onCancel?: () => void; children: ComponentChildren;
}) {
  const [note, setNote] = useState("");
  const [error, setError] = useState<unknown>();
  const save = async () => {
    if (busy) {
      return;
    }
    onBusy(true);
    setNote("");
    setError(undefined);
    try {
      setNote((await onSave()) || "");
    } catch (reason) {
      setError(reason);
    } finally {
      onBusy(false);
    }
  };
  return (
    <form class="account-part" aria-label={title} noValidate onInput={() => setNote("")} onSubmit={(event) => {
      event.preventDefault();
      void save();
    }}>
      <h2 class="account-title">{title}</h2>
      {children}
      <Problem error={error} />
      <p class="account-actions">
        <button class={classes("button", main ? "is-main" : "is-framed")} aria-disabled={busy}>{action}</button>
        {onCancel && <button type="button" class="button" disabled={busy} onClick={onCancel}>Cancel</button>}
        <span class="quiet" role="status">{note}</span>
      </p>
    </form>
  );
}

function StatePart({ name, edit, reader, busy, onBusy }: PartProps & { reader: ReaderState }) {
  const [asked, setAsked] = useState(false);
  const path = pathOf(name);
  return (
    <>
      <dl class="facts account-facts">
        <Fact name="State" value={reader.enabled ? "Enabled" : <strong>Disabled: cannot log in</strong>} />
        <Fact name="Changes" value={<a class="link" href={addressOf("/journal", {}, { about: name })}>In the journal</a>} />
      </dl>
      {reader.enabled ? (
        <p class="account-actions account-state">
          <button class="button is-framed" disabled={busy} onClick={() => setAsked(true)}>Disable…</button>
          <span class="quiet">Blocks logins and keeps all data.</span>
        </p>
      ) : (
        <Part title="Enable" action="Enable" busy={busy} onBusy={onBusy} onSave={async () => {
          if (await edit.change("POST", `${path}/enable`, {}, [])) {
            focusHeading();
          }
          return false;
        }}>
          <p class="account-text">The password is still the one from before. If somebody else may know it, set another one first. Sessions from before do not come back.</p>
        </Part>
      )}
      {asked && (
        <Confirm title={`Disable ${name}?`} action="Disable the reader" onClose={() => setAsked(false)}
          onConfirm={() => edit.change("POST", `${path}/disable`, {}, [])}>
          The reader cannot log in any more. {sessionsEnd}, and those on the web for good, also if you enable the account again. All data is kept: the ownership of posts, and what the reader has stored in the web newsreader.
        </Confirm>
      )}
    </>
  );
}

/** Sends a password, typed or made up now. A made-up one goes to gonn once, and is returned to be shown only when gonn has taken it. */
async function sendPassword(chosen: ChosenPassword, send: (password: string) => Promise<boolean>): Promise<{ done: boolean; made?: string }> {
  const password = chosen ?? makePassword();
  try {
    const done = await send(password);
    return done && chosen === undefined ? { done, made: password } : { done };
  } catch (error) {
    if (chosen === undefined && unreachable(error)) {
      const { status, code, message } = error as ApiError;
      throw new ApiError(status, code, `${message} The password that was made up is lost. If gonn has it already, set another one.`);
    }
    throw error;
  }
}

function PasswordPart({ name, edit, busy, onBusy }: PartProps) {
  const [open, setOpen] = useState(false);
  const [chosen, setChosen] = useState<ChosenPassword>();
  const [wrong, setWrong] = useState("");
  const [made, setMade] = useState<string>();
  const [note, setNote] = useState("");
  const choice = useRef<HTMLDivElement>(null);
  // The button that opened the form is gone.
  useLayoutEffect(() => choice.current?.querySelector("input")?.focus(), [open]);
  const close = () => {
    setChosen(undefined);
    setWrong("");
    setOpen(false);
  };
  const save = async (): Promise<false> => {
    const problem = chosen === undefined ? "" : passwordProblem(chosen);
    setWrong(problem);
    if (problem) {
      return false;
    }
    const { done, made } = await sendPassword(chosen, (password) => edit.change("POST", `${pathOf(name)}/password`, { password }, []));
    if (done) {
      setMade(made);
      close();
      if (made === undefined) {
        setNote("The new password is set.");
        focusHeading();
      }
    }
    return false;
  };
  return (
    <>
      {made !== undefined && <ShownPassword name={name} password={made} onHide={() => {
        setMade(undefined);
        focusHeading();
      }} />}
      {open ? (
        <Part title="Set another password" action="Set the password" main busy={busy} onBusy={onBusy} onSave={save} onCancel={() => {
          close();
          focusHeading();
        }}>
          <p class="account-text">{sessionsEnd}, and those on the web for good. The ownership of posts and the web reader data are kept.</p>
          <div ref={choice}>
            <PasswordChoice value={chosen} error={wrong} onChange={(value) => {
              setChosen(value);
              setWrong("");
            }} />
          </div>
        </Part>
      ) : (
        <p class="account-actions account-state">
          <button class="button is-framed" disabled={busy} onClick={() => {
            setMade(undefined);
            setNote("");
            setOpen(true);
          }}>Set another password…</button>
          <span class="quiet" role="status">{note}</span>
        </p>
      )}
    </>
  );
}

function GroupsPart({ app, name, edit, reader, busy, onBusy }: PartProps & Pick<PageProps, "app"> & { reader: ReaderState }) {
  const groups = edit.value("groups", reader.groups);
  return (
    <Part title="Groups" action="Save the groups" busy={busy} onBusy={onBusy} onSave={async () => (
      groups.trim() === reader.groups ? unchanged : (await edit.change("POST", `${pathOf(name)}/groups`, { groups }, ["groups"])) && saved
    )}>
      <PatternField app={app} label="May read and post to" hint={groupsHint} value={groups} onInput={(value) => edit.type("groups", value)} />
    </Part>
  );
}

const groupsHint = "Such as comp.*,!comp.test. A ! excludes groups, and * is all. Without patterns, the account sees no groups.";
const moderatesHint = "The moderated groups that the reader may approve posts for, or nothing. The account needs access to them too. Other groups that match do not count.";

function ModeratesPart({ app, name, edit, reader, busy, onBusy }: PartProps & Pick<PageProps, "app"> & { reader: ReaderState }) {
  const moderates = edit.value("moderates", reader.moderates);
  return (
    <Part title="Moderated groups" action="Save the moderated groups" busy={busy} onBusy={onBusy} onSave={async () => (
      moderates.trim() === reader.moderates ? unchanged : (await edit.change("POST", `${pathOf(name)}/moderates`, { moderates }, ["moderates"])) && saved
    )}>
      <PatternField app={app} label="Moderates" hint={moderatesHint} value={moderates} onInput={(value) => edit.type("moderates", value)} />
    </Part>
  );
}

function LimitsPart({ name, edit, reader, busy, onBusy }: PartProps & { reader: ReaderState }) {
  const site = reader.site_limits;
  const [posts, moderated] = [
    edit.value("posts", String(reader.posts_per_hour ?? "")), edit.value("moderated_posts", String(reader.moderated_posts_per_hour ?? "")),
  ];
  const problems = [limitProblem(posts), limitProblem(moderated)];
  const hint = (limit: number) => `Empty for the limit of the site, which is ${limit === 0 ? "none" : limit.toLocaleString("en")}. 0 is no limit.`;
  return (
    <Part title="Limits for posts" action="Save the limits" busy={busy} onBusy={onBusy} onSave={async () => {
      if (problems.some(Boolean)) {
        return "Nothing was saved: see above.";
      }
      const limits = { posts: limitToSend(posts, reader.posts_per_hour), moderated_posts: limitToSend(moderated, reader.moderated_posts_per_hour) };
      return !limits.posts && !limits.moderated_posts ? unchanged
        : (await edit.change("POST", `${pathOf(name)}/limits`, limits, ["posts", "moderated_posts"])) && saved;
    }}>
      <Field label="Posts an hour" hint={hint(site.posts_per_hour)} error={problems[0]}>
        {(input) => <input {...input} inputMode="numeric" autocomplete="off" value={posts} onInput={(event) => edit.type("posts", event.currentTarget.value)} />}
      </Field>
      <Field label="Of these, to moderators" hint={hint(site.moderated_posts_per_hour)} error={problems[1]}>
        {(input) => <input {...input} inputMode="numeric" autocomplete="off" value={moderated} onInput={(event) => edit.type("moderated_posts", event.currentTarget.value)} />}
      </Field>
    </Part>
  );
}

function RemovePart({ name, edit, busy, onRemoved }: PartProps & { onRemoved: () => void }) {
  const [asked, setAsked] = useState(false);
  return (
    <section class="account-part" aria-labelledby="remove-title">
      <h2 id="remove-title" class="account-title">Remove</h2>
      <p class="account-text">Deletes the account, its post ownership and its web reader data. Disable it instead if the person may come back.</p>
      <p class="account-actions"><button class="button is-framed is-danger" disabled={busy} onClick={() => setAsked(true)}>Remove…</button></p>
      {asked && (
        <Confirm title={`Remove ${name}?`} action="Remove the reader" name={name} onConfirm={() => edit.change("DELETE", pathOf(name))}
          onClose={(done) => {
            setAsked(false);
            if (done) {
              onRemoved();
            }
          }}>
          This removes the reader and {removed}. {sessionsEnd}. It cannot be undone.
        </Confirm>
      )}
    </section>
  );
}

// A new account

export function NewReaderPage({ app }: PageProps) {
  const edit = useEdit<ReaderState>(app, "/reader-accounts", { isNew: true });
  const [chosen, setChosen] = useState<ChosenPassword>();
  const [wrong, setWrong] = useState({ name: "", password: "" });
  const [busy, setBusy] = useState(false);
  const [added, setAdded] = useState<{ readonly name: string; readonly made: string | undefined }>();
  const [username, groups, moderates] = [edit.value("username", ""), edit.value("groups", ""), edit.value("moderates", "")];
  const name = username.trim();
  if (added) {
    return (
      <>
        <p role="status">The account <bdi><strong>{added.name}</strong></bdi> is there, and can log in now.</p>
        {added.made !== undefined && <ShownPassword name={added.name} password={added.made} onHide={() => {
          setAdded({ name: added.name, made: undefined });
          focusHeading();
        }} />}
        <p class="account-actions">
          <button class="button is-framed" onClick={() => {
            setAdded(undefined);
            focusHeading();
          }}>Add another reader</button>
          <a class="link" href={accountOf(added.name)}>The account of <bdi>{added.name}</bdi></a>
        </p>
      </>
    );
  }
  const add = async () => {
    const problems = { name: nameProblem(name), password: chosen === undefined ? "" : passwordProblem(chosen) };
    setWrong(problems);
    if (problems.name || problems.password) {
      return "Nothing was saved: see above.";
    }
    const { done, made } = await sendPassword(chosen, (password) => edit.change("POST", pathOf(name), { groups, moderates, password }));
    if (done) {
      setChosen(undefined);
      setAdded({ name, made });
      if (made === undefined) {
        focusHeading();
      }
    }
    return false;
  };
  return (
    <>
      <EditNotes edit={edit} names={names} />
      <Part title="The account" action="Add the reader" main busy={busy} onBusy={setBusy} onSave={add}>
        <Field label="Name" hint="What the reader logs in with. It cannot be changed later." error={wrong.name}>
          {(input) => (
            <input {...input} autocomplete="off" autocapitalize="none" spellcheck={false} value={username} onInput={(event) => {
              edit.type("username", event.currentTarget.value);
              setWrong({ ...wrong, name: "" });
            }} />
          )}
        </Field>
        <PatternField app={app} label="May read and post to" hint={groupsHint} value={groups} onInput={(value) => edit.type("groups", value)} />
        <PatternField app={app} label="Moderates" hint={moderatesHint} value={moderates} onInput={(value) => edit.type("moderates", value)} />
        <PasswordChoice value={chosen} error={wrong.password} onChange={(value) => {
          setChosen(value);
          setWrong({ ...wrong, password: "" });
        }} />
      </Part>
    </>
  );
}
