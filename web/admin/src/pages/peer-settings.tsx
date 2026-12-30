// The forms for what is agreed with a peer, and for a new one. internal/adminapi/peer_settings.go
// has the calls. What may be done with a stored password is decided by the daemon.

import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { ApiError } from "../logic/api";
import type { App } from "../logic/app";
import type { Edit } from "../logic/edit";
import { handbookOf, type PageProps } from "../logic/pages";
import { passwordProblem } from "../logic/password";
import {
  addressProblem, connectionsProblem, legacyCosts, namesIn, needsPassword, pathOf, peerNameProblem, settingNames, typedFeed, type PeerState, type TypedFeed,
} from "../logic/peers";
import { addressOf } from "../logic/place";
import { nameProblem as loginProblem } from "../logic/readers";
import { Confirm, focusHeading } from "../views/confirm";
import { EditNotes, useEdit } from "../views/edit";
import { Choice, Field } from "../views/field";
import { Part } from "../views/part";
import { PasswordChoice, sendPassword, ShownPassword, type ChosenPassword } from "../views/password";
import { BothPatterns, PatternField, usePatternCheck } from "../views/patterns";

const unchanged = "gonn has this already.";
const saved = "Saved.";
const seeAbove = "Nothing was saved: see above.";

/** With a login and TLS, or legacy. A peer has feeds of one kind only. */
type Kind = "login" | "legacy";
type Direction = "outbound" | "inbound";

const kinds = [["login", "With TLS and a login"], ["legacy", "Legacy: without both, for a site that can do neither"]] as const;
const feedPath = (kind: Kind, direction: Direction) => `${kind === "legacy" ? "/legacy" : ""}/${direction}`;

// One peer

export function PeerSettingsPage({ app, params }: PageProps) {
  return <PeerSettings key={params.peer} app={app} name={params.peer!} />;
}

function PeerSettings({ app, name }: { app: App; name: string }) {
  const edit = useEdit<PeerState>(app, pathOf(name));
  const [busy, setBusy] = useState(false);
  /** For a peer without a feed. */
  const [chosen, setChosen] = useState<Kind>("login");
  /** The user has read here what a legacy peer costs. */
  const [agreed, setAgreed] = useState(false);
  const { data: state, stale, loadError } = edit.state;
  const back = <p class="account-state"><a class="link" href={addressOf("/peers/:peer", { peer: name })}>State and charts of <bdi>{name}</bdi></a></p>;
  if (!state && loadError instanceof ApiError && loadError.code === "not_found") {
    return <><p>gonn has no peer with this name.</p><p><a class="link" href={addressOf("/peers")}>All peers</a></p></>;
  }
  if (!state || stale?.now === null) {
    return <><EditNotes edit={edit} names={settingNames} />{!state && !loadError && <p class="quiet">Loading…</p>}{back}</>;
  }
  const fed = state.inbound !== null || state.outbound !== null;
  const kind = fed ? state.legacy ? "legacy" : "login" : chosen;
  const part = { app, name, state, edit, busy, onBusy: setBusy };
  return (
    <>
      <EditNotes edit={edit} names={settingNames} />
      {back}
      {!fed && (
        <section class="account-part" aria-label="Kind of peer">
          <Choice legend="This peer has no feed. A new one is" value={chosen} options={kinds} onChange={setChosen} />
        </section>
      )}
      {kind === "legacy" && <Costs />}
      {kind === "login" ? <><OutboundPart {...part} /><InboundPart {...part} /></> : <><LegacyOutboundPart {...part} agreed={agreed} /><LegacyInboundPart {...part} agreed={agreed} /></>}
      <GroupsPart {...part} />
      <PathPart {...part} />
      <StaffPart {...part} />
      {fed && <OtherKindPart {...part} onDone={(kind) => {
        setChosen(kind);
        setAgreed(kind === "legacy");
      }} />}
    </>
  );
}

interface PartProps {
  readonly app: App;
  readonly name: string;
  readonly state: PeerState | undefined;
  readonly edit: Edit<PeerState>;
  /** Whether another part of the page changes something. */
  readonly busy: boolean;
  onBusy(busy: boolean): void;
}

/** A form for a feed. That of a new peer also asks for what the peer needs besides. */
interface FeedProps extends PartProps {
  readonly first?: {
    readonly fields: ComponentChildren;
    /** Says what is wrong with the fields, and whether nothing is. */
    check(): boolean;
    /** What they add to the request. */
    body(): object;
    /** The peer was made, perhaps with a password that is to be shown once. */
    onDone(made?: string): void;
  };
}

/** The values of a form by the name of the field, and what is wrong with them. */
function useWrong() {
  const [wrong, setWrong] = useState<Readonly<Record<string, string>>>({});
  return {
    wrong,
    right: (field: string) => setWrong(({ [field]: _, ...others }) => others),
    /** Shows the problems, and says whether there is none. */
    check: (problems: Readonly<Record<string, string>>) => {
      setWrong(problems);
      return Object.values(problems).every((problem) => problem === "");
    },
  };
}

const plain = { autocomplete: "off", autocapitalize: "none", spellcheck: false } as const;

function OutboundPart({ name, state, edit, busy, onBusy, first }: FeedProps) {
  const outbound = state?.outbound ?? null;
  // It is not in the edit, which would keep it over the end of the session.
  const [password, setPassword] = useState("");
  const { wrong, right, check } = useWrong();
  const present = typedFeed(outbound);
  const value = (field: keyof TypedFeed) => edit.value(`outbound.${field}`, present[field]);
  const typed: TypedFeed = { address: value("address").trim(), username: value("username").trim(), tls_mode: value("tls_mode"), tls_name: value("tls_name").trim() };
  const connections = edit.value("outbound.connections", String(outbound?.connections ?? 4));
  const paused = edit.value("outbound.paused", false);
  const needed = needsPassword(outbound, typed);
  const type = (field: string, text: string) => {
    edit.type(`outbound.${field}`, text);
    right(field);
  };
  const save = async () => {
    const fine = check({
      address: addressProblem(typed.address), username: loginProblem(typed.username), connections: connectionsProblem(connections),
      password: password !== "" ? passwordProblem(password) : !needed ? "" : outbound ? "Type the password again. gonn does not send the stored one to another place." : "The feed needs the password that the peer gave you.",
    });
    if (first && !first.check() || !fine) {
      return seeAbove;
    }
    if (!needed && password === "" && Number(connections) === outbound!.connections) {
      return unchanged;
    }
    const body = { ...typed, password, connections: Number(connections), paused: !outbound && paused, ...first?.body() };
    if (!await edit.change("POST", `${pathOf(name)}/outbound`, body, first ? undefined : feedFields)) {
      return false;
    }
    setPassword("");
    first?.onDone();
    return outbound ? saved : added(paused);
  };
  return (
    <>
      <Part title="Feed to it" action={outbound ? "Save the feed" : "Set up the feed"} main={!outbound} busy={busy} onBusy={onBusy} onSave={save}>
        {first?.fields}
        <Field label="Host and port" hint="Such as news.example.net:563." error={wrong.address}>
          {(input) => <input {...input} {...plain} value={value("address")} onInput={(event) => type("address", event.currentTarget.value)} />}
        </Field>
        <Field label="Login name" hint="The name that the peer gave you." error={wrong.username}>
          {(input) => <input {...input} {...plain} value={value("username")} onInput={(event) => type("username", event.currentTarget.value)} />}
        </Field>
        <Field label="TLS" hint="The ports are the usual ones.">
          {(input) => (
            <select {...input} value={value("tls_mode")} onChange={(event) => type("tls_mode", event.currentTarget.value)}>
              <option value="implicit">From the first byte (port 563)</option>
              <option value="starttls">With STARTTLS (port 119)</option>
            </select>
          )}
        </Field>
        <Field label="Name in the certificate" hint="Empty for the host above. It is needed if that is an address." error={wrong.tls_name}>
          {(input) => <input {...input} {...plain} value={value("tls_name")} onInput={(event) => type("tls_name", event.currentTarget.value)} />}
        </Field>
        <Field label="Password" error={wrong.password}
          hint={!outbound ? "The one that the peer gave you. It is not shown again."
            : needed ? "Needed, since you changed where gonn logs in or as whom." : "Empty to keep the stored one. Another host, port, TLS setting or login name needs it again."}>
          {/* A browser must not fill in the password of the admin. */}
          {(input) => <input {...input} type="password" autocomplete="new-password" value={password} onInput={(event) => {
            setPassword(event.currentTarget.value);
            right("password");
          }} />}
        </Field>
        <Connections value={connections} error={wrong.connections} onInput={(text) => type("connections", text)} />
        {!outbound && <BeginPaused edit={edit} />}
        <p class="account-text">
          CA file: <bdi>{outbound?.tls_ca || "none, so gonn trusts the certificate authorities of the system"}</bdi>. Only a command on the server can set it, since gonn reads the file:{" "}
          <span class="code">gonn peer outbound set <bdi>{state ? name : "<peer>"}</bdi> --tls-ca &lt;file&gt;</span>
        </p>
      </Part>
      {outbound && <EndFeed name={name} edit={edit} busy={busy} kind="login" direction="outbound">
        Delivery stops. The address, the login and the password are deleted{outbound.tls_ca && ", and so is the name of the CA file, which only the command can set again"}.
      </EndFeed>}
    </>
  );
}

const feedFields = ["outbound.address", "outbound.username", "outbound.tls_mode", "outbound.tls_name", "outbound.connections", "outbound.paused"];
const added = (paused: boolean) => `Set up${paused ? ", and paused: resume it on the page of the peer" : ""}. gonn sends it only the groups below.`;

function Connections({ value, error, onInput }: { value: string; error: string | undefined; onInput: (text: string) => void }) {
  return (
    <Field label="Connections at most" hint="1 to 16. Agree on the number with the peer." error={error}>
      {(input) => <input {...input} inputMode="numeric" autocomplete="off" value={value} onInput={(event) => onInput(event.currentTarget.value)} />}
    </Field>
  );
}

function BeginPaused({ edit }: Pick<PartProps, "edit">) {
  return (
    <label class="secret-option">
      <input type="checkbox" checked={edit.value("outbound.paused", false)} onChange={(event) => edit.type("outbound.paused", event.currentTarget.checked)} />
      Begin paused: articles wait until you resume the feed
    </label>
  );
}

function InboundPart({ name, state, edit, busy, onBusy, first }: FeedProps) {
  const inbound = state?.inbound ?? null;
  const [chosen, setChosen] = useState<ChosenPassword>();
  const [made, setMade] = useState<string>();
  /** A login that is there changes only on purpose: the peer could not feed until it has the new one. */
  const [open, setOpen] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  useLayoutEffect(() => {
    if (open) {
      field.current?.focus(); // The button that was pressed is gone.
    }
  }, [open]);
  const { wrong, right, check } = useWrong();
  const username = edit.value("inbound.username", inbound?.username ?? "");
  const save = async () => {
    const fine = check({ username: loginProblem(username.trim()), password: chosen === undefined ? "" : passwordProblem(chosen) });
    if (first && !first.check() || !fine) {
      return seeAbove;
    }
    const { done, made } = await sendPassword(chosen, (password) =>
      edit.change("POST", `${pathOf(name)}/inbound`, { username: username.trim(), password, ...first?.body() }, first ? undefined : ["inbound.username"]));
    if (!done) {
      return false;
    }
    setChosen(undefined);
    setMade(made);
    setOpen(false);
    first?.onDone(made);
    if (made === undefined) {
      focusHeading(); // The form is gone.
    }
    return saved;
  };
  return (
    <>
      {made !== undefined && !first && <ShownPassword name={username} password={made} onHide={() => {
        setMade(undefined);
        focusHeading();
      }} />}
      {inbound && !open ? (
        <section class="account-part" aria-labelledby="inbound-title">
          <h2 id="inbound-title" class="account-title">Feed from it</h2>
          <p class="account-text">The peer logs in as <bdi><strong>{inbound.username}</strong></bdi>.</p>
          <p class="account-actions"><button class="button is-framed" disabled={busy} onClick={() => setOpen(true)}>Change the login…</button></p>
        </section>
      ) : <Part title="Feed from it" action={inbound ? "Set the new login" : "Set up the feed"} main={!inbound} busy={busy} onBusy={onBusy} onSave={save}
        {...(inbound ? { onCancel: () => {
          setOpen(false);
          setChosen(undefined);
          focusHeading();
        } } : {})}>
        {first?.fields}
        <p class="account-text">
          {inbound ? "Another name or password takes the place of the one before at once. Open sessions go on. Agree on a time with the peer."
            : "The peer logs in with this name and password when it sends you articles. Pass both on, the password by another way than the rest."}
        </p>
        <Field label="Login name" hint="No other peer may have the same one." error={wrong.username}>
          {(input) => <input {...input} {...plain} ref={field} value={username} onInput={(event) => {
            edit.type("inbound.username", event.currentTarget.value);
            right("username");
          }} />}
        </Field>
        <PasswordChoice value={chosen} error={wrong.password} onChange={(value) => {
          setChosen(value);
          right("password");
        }} />
      </Part>}
      {inbound && <EndFeed name={name} edit={edit} busy={busy} kind="login" direction="inbound">
        Its sessions close when their transfers are done, and its login is deleted and refused.
      </EndFeed>}
    </>
  );
}

// Legacy feeds

function Costs() {
  return (
    <section class="notice stale" aria-labelledby="costs-title">
      <h2 id="costs-title" class="notice-title">What a legacy peer costs</h2>
      <CostList />
      <p class="stale-text"><a class="link" href={`${handbookOf("08-peers")}#legacy-peers`} target="_blank" rel="noopener">Legacy peers in the handbook<span class="spoken"> (opens a new tab)</span></a></p>
    </section>
  );
}

function CostList() {
  return <ul class="outcome-list">{legacyCosts.map(([cost, more]) => <li key={cost}><strong>{cost}</strong> {more}</li>)}</ul>;
}

interface LegacyProps extends FeedProps {
  /** The costs were confirmed a moment ago. */
  readonly agreed: boolean;
}

/** Asks before a peer gets its first legacy feed. */
function useCosts({ name, state, agreed }: LegacyProps) {
  const [asked, setAsked] = useState<() => Promise<boolean>>();
  return {
    /** Sends the feed, or asks first. The result says whether it was sent and done. */
    send: async (work: () => Promise<boolean>): Promise<boolean> => {
      if (state?.legacy || agreed) {
        return work();
      }
      setAsked(() => work);
      return false;
    },
    question: asked && (
      <Confirm title={`Feed ${name} without TLS and a login?`} action="Set up the legacy feed" onConfirm={asked} onClose={() => setAsked(undefined)}>
        <CostList />
      </Confirm>
    ),
  };
}

function LegacyOutboundPart(props: LegacyProps) {
  const { name, state, edit, busy, onBusy, first } = props;
  const outbound = state?.outbound ?? null;
  const { send, question } = useCosts(props);
  const { wrong, right, check } = useWrong();
  const address = edit.value("outbound.address", outbound?.address ?? "");
  const connections = edit.value("outbound.connections", String(outbound?.connections ?? 4));
  const paused = edit.value("outbound.paused", false);
  const save = async () => {
    const fine = check({ address: address.trim() ? "" : "Where is the peer?", connections: connectionsProblem(connections) });
    if (first && !first.check() || !fine) {
      return seeAbove;
    }
    if (address.trim() === outbound?.address && Number(connections) === outbound.connections) {
      return unchanged;
    }
    const body = { address: address.trim(), connections: Number(connections), paused: !outbound && paused, ...first?.body() };
    const done = await send(async () => {
      const done = await edit.change("POST", `${pathOf(name)}/legacy/outbound`, body, first ? undefined : feedFields);
      if (done) {
        first?.onDone();
      }
      return done;
    });
    return done && (outbound ? saved : added(paused));
  };
  return (
    <>
      <Part title="Feed to it" action={outbound ? "Save the feed" : "Set up the feed"} main={!outbound} busy={busy} onBusy={onBusy} onSave={save}>
        {first?.fields}
        <Field label="Host" hint="A host name or an address. Another port than 119 goes after it, as in news.example.net:1119." error={wrong.address}>
          {(input) => <input {...input} {...plain} value={address} onInput={(event) => {
            edit.type("outbound.address", event.currentTarget.value);
            right("address");
          }} />}
        </Field>
        <Connections value={connections} error={wrong.connections} onInput={(text) => {
          edit.type("outbound.connections", text);
          right("connections");
        }} />
        {!outbound && <BeginPaused edit={edit} />}
      </Part>
      {outbound && <EndFeed name={name} edit={edit} busy={busy} kind="legacy" direction="outbound">Delivery stops, and the address is deleted.</EndFeed>}
      {question}
    </>
  );
}

function LegacyInboundPart(props: LegacyProps) {
  const { name, state, edit, busy, onBusy, first } = props;
  const inbound = state?.inbound ?? null;
  const { send, question } = useCosts(props);
  const { wrong, right, check } = useWrong();
  const present = inbound?.from ?? [];
  const text = edit.value("inbound.from", present.join("\n"));
  const save = async () => {
    const from = namesIn(text);
    const fine = check({ from: from.length > 0 ? "" : "Where does the peer connect from?" });
    if (first && !first.check() || !fine) {
      return seeAbove;
    }
    if (from.join("\n") === present.join("\n")) {
      return unchanged;
    }
    return await send(async () => {
      const done = await edit.change("POST", `${pathOf(name)}/legacy/inbound`, { from, ...first?.body() }, first ? undefined : ["inbound.from"]);
      if (done) {
        first?.onDone();
      }
      return done;
    }) && saved;
  };
  return (
    <>
      <Part title="Feed from it" action={inbound ? "Save the feed" : "Set up the feed"} main={!inbound} busy={busy} onBusy={onBusy} onSave={save}>
        {first?.fields}
        <Field label="Comes from" hint="Host names, addresses or networks, one on each line. A network is at most a /24 for IPv4 and a /64 for IPv6. An address is the safer choice if it does not change." error={wrong.from}>
          {(input) => <textarea {...input} {...plain} rows={3} value={text} onInput={(event) => {
            edit.type("inbound.from", event.currentTarget.value);
            right("from");
          }} />}
        </Field>
      </Part>
      {inbound && <EndFeed name={name} edit={edit} busy={busy} kind="legacy" direction="inbound">Its feed is refused, and where it comes from is deleted.</EndFeed>}
      {question}
    </>
  );
}

// The end of a feed

function EndFeed({ name, edit, busy, kind, direction, children }: Pick<PartProps, "name" | "edit" | "busy"> & { kind: Kind; direction: Direction; children: ComponentChildren }) {
  const [asked, setAsked] = useState(false);
  const which = direction === "outbound" ? "to" : "from";
  return (
    <p class="account-actions account-state">
      <button class="button is-framed is-danger" disabled={busy} onClick={() => setAsked(true)}>End the feed {which} it…</button>
      {asked && (
        <Confirm title={`End the feed ${which} ${name}?`} action="End the feed" name={name} onClose={() => setAsked(false)}
          onConfirm={async () => {
            const done = await edit.change("DELETE", pathOf(name) + feedPath(kind, direction), undefined, []);
            if (done) {
              focusHeading(); // The dialog is gone with the feed, and so cannot do it.
            }
            return done;
          }}>
          <div>{children} Nobody can bring that back.</div>
          <div class="peer-lost">{direction === "outbound" && `${queueStays} `}A pause ends with the feed.</div>
        </Confirm>
      )}
    </p>
  );
}

const queueStays = "The waiting articles and the groups stay. If you set the feed up again, articles that are not too old by then are sent.";

/** The way from one kind to the other. gonn does not mix them, so the feeds end first. */
function OtherKindPart({ name, state, edit, busy, onDone }: PartProps & { onDone: (kind: Kind) => void }) {
  const [asked, setAsked] = useState(false);
  const from: Kind = state!.legacy ? "legacy" : "login";
  const to: Kind = from === "legacy" ? "login" : "legacy";
  const feeds = (["outbound", "inbound"] as const).filter((direction) => state![direction]);
  const end = async () => {
    for (const direction of feeds) {
      if (!await edit.change("DELETE", pathOf(name) + feedPath(from, direction), undefined, [])) {
        return false;
      }
    }
    onDone(to);
    focusHeading(); // The dialog is gone with the feeds, and so cannot do it.
    return true;
  };
  return (
    <section class="account-part" aria-labelledby="kind-title">
      <h2 id="kind-title" class="account-title">{to === "legacy" ? "Without TLS and a login" : "With TLS and a login"}</h2>
      <p class="account-text">
        {to === "legacy" ? "If the other side can do neither TLS nor a login, it can become a legacy peer. Its feeds are then not protected."
          : "Once the other side can do both, make it a normal peer. Have the logins ready."}
      </p>
      <p class="account-actions"><button class="button is-framed is-danger" disabled={busy} onClick={() => setAsked(true)}>{to === "legacy" ? "Make it a legacy peer…" : "Make it a normal peer…"}</button></p>
      {asked && (
        <Confirm title={to === "legacy" ? `Make ${name} a legacy peer?` : `Make ${name} a normal peer?`} action={feeds.length > 1 ? "End both feeds" : "End the feed"} name={name}
          onConfirm={end} onClose={() => setAsked(false)}>
          {to === "legacy" && <div>Its feeds then run without TLS and a login. <CostList /></div>}
          <div class="peer-lost">
            First, the feed{feeds.length > 1 && "s"} {feeds.map((direction) => (direction === "outbound" ? "to it" : "from it")).join(" and ")} end{feeds.length === 1 && "s"} now
            {to === "legacy" ? `, and the login${feeds.length > 1 ? "s and passwords with them" : " and password with it"}. Nobody can bring them back.` : "."} Then you set up the new one{feeds.length > 1 && "s"} on this page.
          </div>
          <div class="peer-lost">The waiting articles and the groups stay. Articles that arrive before the new feed is there are not queued for the peer.</div>
        </Confirm>
      )}
    </section>
  );
}

// Groups, names in Path, and logins

function GroupsPart({ app, name, state, edit, busy, onBusy }: PartProps) {
  const { allowed, requested } = state!.subscription;
  const [limit, request] = [edit.value("limit", allowed), edit.value("request", requested)];
  const form = { busy, onBusy };
  const checks = { limit: usePatternCheck(app), request: usePatternCheck(app) };
  const save = (what: "limit" | "request", groups: string, present: string) => async () =>
    groups.trim() === present ? unchanged : !await checks[what].passes(groups) ? seeAbove : await edit.change("POST", `${pathOf(name)}/${what}`, { groups: groups.trim() }, [what]) && `${saved} It holds for articles that arrive from now on.`;
  return (
    <>
      <Part {...form} title="Groups that you allow" action="Save the limit" onSave={save("limit", limit, allowed)}>
        <PatternField app={app} check={checks.limit} label="Limit" hint="Such as comp.*,!comp.binaries.*. A ! excludes groups. Empty allows none." value={limit} onInput={(value) => edit.type("limit", value)} />
      </Part>
      <Part {...form} title="Groups that it requests" action="Save the request" onSave={save("request", request, requested)}>
        <PatternField app={app} check={checks.request} label="Request" hint="The peer can change this too, with its own login. Groups outside the limit do not count." value={request} onInput={(value) => edit.type("request", value)} />
      </Part>
      <section class="account-part" aria-labelledby="both-title">
        <h2 id="both-title" class="account-title">Groups that it gets</h2>
        <p class="account-text">
          The groups that are in both fields above, as they are now. Articles in the queue are still sent.
          {!state!.outbound && " This counts once there is a feed to the peer."}
        </p>
        <BothPatterns app={app} patterns={limit} also={request} />
      </section>
    </>
  );
}

const pathHint = "What the peer puts in Path, one name on each line, if that is not its name here. gonn does not send it articles that have been there. Empty for the name of the peer.";

function PathNames({ edit, value, error }: Pick<PartProps, "edit"> & { value: string; error?: string }) {
  return (
    <Field label="Names in Path" hint={pathHint} error={error}>
      {(input) => <textarea {...input} {...plain} rows={2} value={value} onInput={(event) => edit.type("path", event.currentTarget.value)} />}
    </Field>
  );
}

function PathPart({ name, state, edit, busy, onBusy }: PartProps) {
  if (!state!.inbound && !state!.outbound) {
    return null; // gonn sets them with a feed.
  }
  const present = state!.path_identities.join("\n");
  const text = edit.value("path", present);
  return (
    <Part title="Names in Path" action="Save the names" busy={busy} onBusy={onBusy} onSave={async () => {
      const names = namesIn(text);
      return names.join("\n") === present ? unchanged : await edit.change("POST", `${pathOf(name)}/path-identities`, { path_identities: names }, ["path"]) && saved;
    }}>
      <PathNames edit={edit} value={text} />
    </Part>
  );
}

/** The logins of the staff can only see and change the request of the peer. */
function StaffPart({ name, state, edit, busy, onBusy }: PartProps) {
  /** The login that gets another password, or "" for a new one. */
  const [open, setOpen] = useState("");
  const [chosen, setChosen] = useState<ChosenPassword>();
  const [shown, setShown] = useState<{ readonly login: string; readonly password: string }>();
  const [removing, setRemoving] = useState<string>();
  /** With each, the form begins anew: what it said last may be about the login that has gone. */
  const [removed, setRemoved] = useState(0);
  const { wrong, right, check } = useWrong();
  const typed = edit.value("login", "");
  const login = open || typed.trim();
  const path = (login: string) => `${pathOf(name)}/logins/${encodeURIComponent(login)}`;
  const turnTo = (login: string) => {
    setOpen(login);
    setChosen(undefined);
    check({});
  };
  const save = async () => {
    if (!check({ login: open ? "" : loginProblem(login), password: chosen === undefined ? "" : passwordProblem(chosen) })) {
      return seeAbove;
    }
    setShown(undefined);
    const { done, made } = await sendPassword(chosen, (password) => edit.change("POST", `${path(login)}${open && "/password"}`, { password }, ["login"]));
    if (!done) {
      return false;
    }
    turnTo("");
    if (made !== undefined) {
      setShown({ login, password: made });
    }
    return open ? `The new password of ${login} is set.` : `${login} can log in now.`;
  };
  return (
    <>
      {shown && <ShownPassword name={shown.login} password={shown.password} onHide={() => {
        setShown(undefined);
        focusHeading();
      }} />}
      <Part key={removed} title="Logins of its staff" action={open ? "Set the password" : "Add the login"} busy={busy} onBusy={onBusy} onSave={save} {...(open ? { onCancel: () => turnTo("") } : {})}>
        <p class="account-text">With such a login, somebody at the peer can see how the feed does and change its request in the browser, but not feed you.</p>
        {state!.management_users.length > 0 && (
          <ul class="peer-list">
            {state!.management_users.map((login) => (
              <li key={login} class="peer-control peer-login">
                <bdi>{login}</bdi>
                <span class="account-actions">
                  <button type="button" class="button is-framed" aria-label={`Another password for ${login}`} disabled={busy} onClick={() => turnTo(login)}>Another password</button>
                  <button type="button" class="button is-framed is-danger" aria-label={`Remove ${login}…`} disabled={busy} onClick={() => setRemoving(login)}>Remove…</button>
                </span>
              </li>
            ))}
          </ul>
        )}
        {open ? <p class="account-text">Another password for <bdi><strong>{open}</strong></bdi>. The one before stops working at once.</p> : (
          <Field label="New login" hint="No other login of a peer may have the same name." error={wrong.login}>
            {(input) => <input {...input} {...plain} value={typed} onInput={(event) => {
              edit.type("login", event.currentTarget.value);
              right("login");
            }} />}
          </Field>
        )}
        <PasswordChoice value={chosen} error={wrong.password} onChange={(value) => {
          setChosen(value);
          right("password");
        }} />
      </Part>
      {removing !== undefined && (
        <Confirm title={`Remove the login ${removing} of ${name}?`} action="Remove the login" name={name} onClose={() => setRemoving(undefined)}
          onConfirm={async () => {
            const done = await edit.change("DELETE", path(removing), undefined, []);
            if (done) {
              turnTo("");
              setShown(undefined);
              setRemoved(removed + 1);
            }
            return done;
          }}>
          The login stops working at once, and nobody can bring back its password. The request of {name} stays as it is.
        </Confirm>
      )}
    </>
  );
}

// A new peer

export function NewPeerPage({ app }: PageProps) {
  const edit = useEdit<PeerState>(app, "/peers", { isNew: true });
  const [busy, setBusy] = useState(false);
  const [kind, setKind] = useState<Kind>("login");
  const [direction, setDirection] = useState<Direction>("outbound");
  const [done, setDone] = useState<{ readonly name: string; readonly direction: Direction; readonly made: string | undefined }>();
  const [wrong, setWrong] = useState("");
  const typed = edit.value("name", "");
  const path = edit.value("path", "");
  const name = typed.trim();
  if (done) {
    return (
      <>
        <p role="status">The peer <bdi><strong>{done.name}</strong></bdi> is there. {done.direction === "outbound" && "gonn sends it nothing until you have chosen its groups."}</p>
        {done.made !== undefined && <ShownPassword name={`the feed from ${done.name}`} password={done.made} onHide={() => {
          setDone({ ...done, made: undefined });
          focusHeading();
        }} />}
        <p class="peer-links">
          <a class="link" href={addressOf("/peers/:peer/settings", { peer: done.name })}>{done.direction === "outbound" ? "Choose its groups" : "Its other settings, and a feed to it"}</a>
          <a class="link" href={addressOf("/peers/:peer", { peer: done.name })}>State and charts</a>
        </p>
      </>
    );
  }
  const part = {
    app, name, edit, busy, onBusy: setBusy, state: undefined,
    first: {
      fields: (
        <>
          <Field label="Name of the peer" hint="Its name in Path, such as news.example.net, in lowercase. It cannot be changed later." error={wrong}>
            {(input) => <input {...input} {...plain} value={typed} onInput={(event) => {
              edit.type("name", event.currentTarget.value);
              setWrong("");
            }} />}
          </Field>
          <PathNames edit={edit} value={path} />
        </>
      ),
      check: () => {
        const problem = peerNameProblem(name);
        setWrong(problem);
        return problem === "";
      },
      body: () => (namesIn(path).length > 0 ? { path_identities: namesIn(path) } : {}),
      onDone: (made?: string) => {
        setDone({ name, direction, made });
        if (made === undefined) {
          focusHeading();
        }
      },
    },
  };
  const Form = kind === "login" ? direction === "outbound" ? OutboundPart : InboundPart : undefined;
  const LegacyForm = direction === "outbound" ? LegacyOutboundPart : LegacyInboundPart;
  return (
    <>
      <EditNotes edit={edit} names={settingNames} />
      <section class="account-part" aria-label="Kind of peer">
        <Choice legend="Its feeds are" value={kind} options={kinds} onChange={setKind} />
        <Choice legend="Begin with the feed" value={direction} options={[["outbound", "To it: gonn sends it articles"], ["inbound", "From it: it sends you articles"]]} onChange={setDirection} />
        <p class="account-text">The other direction can follow on the page of its settings.</p>
      </section>
      {kind === "legacy" && <Costs />}
      {Form ? <Form {...part} /> : <LegacyForm {...part} agreed={false} />}
    </>
  );
}
