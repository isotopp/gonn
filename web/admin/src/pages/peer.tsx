// A peer with its settings, for accounts with full access.

import type { ComponentChildren } from "preact";
import { useLayoutEffect, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { presentOf } from "../logic/edit";
import type { App } from "../logic/app";
import { ApiError } from "../logic/api";
import { isAway } from "../logic/overview";
import { handbookOf } from "../logic/pages";
import { failureText, purgeWords, queueText, removalWords, settingNames, type OnePeer, type PeerState } from "../logic/peers";
import { visible } from "../logic/control";
import { addressOf } from "../logic/place";
import type { OutboundStats, Stats } from "../logic/stats";
import { duration } from "../logic/time";
import { numberText } from "../logic/words";
import { Periods, refresh } from "../views/charts";
import { Confirm } from "../views/confirm";
import { Stale } from "../views/edit";
import { Fact } from "../views/fact";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { PeerSpam, peerSpamSaid } from "./spam-checks";

/** How often the pages ask how the peers do, in milliseconds. */
export const lookEvery = 10_000;

export interface ManagedPeerProps {
  readonly app: App;
  readonly name: string;
  readonly charts: ComponentChildren;
  /** Takes the place of the charts if gonn does not feed the peer. */
  readonly notFed: ComponentChildren;
}

/**
 * The state of the peer, its settings and what can be done with it. It is asked for again
 * and again, since it is mainly there to be looked at. A button sends the mark of what is
 * shown when it is pressed, and a dialog that of when it was opened.
 */
export function ManagedPeer({ app, name, charts, notFed }: ManagedPeerProps) {
  const path = `/peers/${encodeURIComponent(name)}`;
  const { data: peer, error, reload } = useLoaded<OnePeer>(app, path, { every: lookEvery });
  const stats = useLoaded<Stats>(app, "/stats", { every: refresh });
  const [asking, setAsking] = useState<{ readonly what: "purge" | "remove"; readonly shown: OnePeer }>();
  const [busy, setBusy] = useState(false);
  /** What was done, in words. */
  const [said, setSaid] = useState("");
  const [removed, setRemoved] = useState<string>();
  const [failed, setFailed] = useState<unknown>();
  const [stale, setStale] = useState<{ readonly before: PeerState; readonly now: PeerState }>();

  /** Changes the peer as it was shown. The result is what gonn says, or undefined if the peer had changed. Any other error is thrown. */
  const change = async (method: "POST" | "DELETE", what: string, shown: OnePeer, body?: unknown): Promise<string | undefined> => {
    setSaid("");
    setFailed(undefined);
    setStale(undefined);
    try {
      const { text } = await app.change<{ readonly text: string }>(method, path + what, body, { mark: shown.mark });
      if (method === "DELETE" && what === "") {
        setRemoved(text);
      }
      return text;
    } catch (reason) {
      const present = presentOf<PeerState>(reason);
      if (!present) {
        setFailed(reason);
        throw reason;
      }
      if (present.state) { // If it is gone, the page says so.
        setStale({ before: shown.state, now: present.state });
      }
      return undefined;
    } finally {
      await reload();
    }
  };
  const pause = async (direction: "inbound" | "outbound", on: boolean, shown: OnePeer) => {
    if (busy) {
      return;
    }
    setBusy(true);
    try {
      if (await change("POST", on ? "/pause" : "/resume", shown, { direction }) !== undefined) {
        setSaid(pauseText(direction, on, shown.state));
      }
    } catch {
      // The page shows it.
    } finally {
      setBusy(false);
    }
  };

  const setSpam = async (reportOnly: boolean, shown: OnePeer) => {
    if (busy) {
      return;
    }
    setBusy(true);
    try {
      if (await change("POST", "/spam", shown, { report_only: reportOnly }) !== undefined) {
        setSaid(peerSpamSaid(name, reportOnly));
      }
    } catch {
      // The page shows it.
    } finally {
      setBusy(false);
    }
  };

  if (removed !== undefined || (error instanceof ApiError && error.code === "not_found")) {
    return (
      <>
        <Problem error={failed} />
        {removed !== undefined || peer ? <Gone name={name} text={removed} /> : <NoPeer />}
        <Periods app={app} />
        {charts}
      </>
    );
  }
  if (!peer) {
    return error === undefined ? <p class="quiet">Loading…</p> : <Problem error={error} onRetry={() => void reload()} />;
  }
  const { state, now } = peer;
  const ask = (what: "purge" | "remove") => {
    setAsking({ what, shown: peer });
    void reload(); // The number of articles in the question is a new one.
  };
  const flow = (direction: "inbound" | "outbound", feed: string, text: string) => {
    const paused = state[direction]?.paused;
    return paused === undefined ? "no agreement" : (
      <span class="peer-control">
        <span class={classes(text === away && "peer-away")}>{text}</span>
        <button class="button is-framed" aria-label={`${paused ? "Resume" : "Pause"} the feed ${feed}`} aria-busy={busy} onClick={() => void pause(direction, !paused, peer)}>{paused ? "Resume" : "Pause"}</button>
      </span>
    );
  };
  const answers = stats.data?.outbound.find((one) => one.name === name);
  return (
    <>
      <div role="status">{said && <p class="notice notice-text peer-said"><bdi>{said}</bdi></p>}</div>
      <Problem error={error ?? stats.error} onRetry={() => void Promise.all([reload(), stats.reload()])} />
      {!asking && <Problem error={failed} />}
      {stale && <Stale stale={stale} names={settingNames} onDiscard={undefined} />}
      <section class="peer-part" aria-labelledby="peer-now">
        <h2 id="peer-now" class="peer-title">State</h2>
        <dl class="facts">
          <Fact name="Feed to it" value={flow("outbound", "to it", sendingText(peer))} />
          <Fact name="Feed from it" value={flow("inbound", "from it", state.inbound?.paused ? "paused" : "active")} />
          {state.inbound && <Fact name="Spam filter" value={<PeerSpam state={state} busy={busy} onChange={(on) => void setSpam(on, peer)} />} />}
          {(state.outbound || !now || now.waiting > 0) && (
            <Fact name="Queue" value={
              <span class="peer-control">
                <span>{queueText(now)}</span>
                {now && now.waiting > 0 && <button class="button is-framed is-danger" aria-label="Empty the queue…" onClick={() => ask("purge")}>Empty…</button>}
              </span>
            } />
          )}
          {now?.last_failure && <Fact name="Latest failure" value={failureText(now.last_failure, Date.now())} note={<bdi>{visible(now.last_failure.error)}</bdi>} />}
          {stats.data && answers && <Answers stats={stats.data} now={answers} />}
        </dl>
      </section>
      <Settings state={state} />
      <p class="peer-part"><button class="button is-framed is-danger" onClick={() => ask("remove")}>Remove the peer…</button></p>
      {state.outbound ? <><Periods app={app} />{charts}</> : notFed}
      {asking && (
        <Confirm name={name}
          title={asking.what === "purge" ? "Empty the queue?" : "Remove the peer?"}
          action={asking.what === "purge" ? "Discard the articles" : "Remove the peer"}
          onConfirm={async () => {
            const text = await change("DELETE", asking.what === "purge" ? "/queue" : "", asking.shown);
            setSaid(text?.trim() ?? "");
            return text !== undefined;
          }}
          onClose={() => {
            setAsking(undefined);
            setFailed(undefined);
          }}>
          {asking.what === "purge" ? <Purging peer={peer} /> : <Removing peer={peer} />}
        </Confirm>
      )}
    </>
  );
}

/** For an address with a name that no peer has. */
export function NoPeer() {
  return <p class="notice notice-text">gonn has no peer with this name. If it had one, the charts show what is left of its past.</p>;
}

/** The peer was removed while it was shown, here or by somebody else. */
function Gone({ name, text }: { name: string; text: string | undefined }) {
  const notice = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    // What had the focus is gone. This comes after a dialog, which gives it back when it closes.
    const timer = setTimeout(() => notice.current?.focus());
    return () => clearTimeout(timer);
  }, []);
  return (
    <section ref={notice} class="notice peer-gone" tabIndex={-1} aria-labelledby="peer-gone">
      <h2 id="peer-gone" class="notice-title">This peer was removed</h2>
      <p class="notice-text peer-lost">{text === undefined ? "Somebody removed it after this page showed it. The charts show what is left of its past." : <bdi>{text.trim()}</bdi>}</p>
      <p class="peer-links">
        <a class="link" href={addressOf("/peers")}>All peers</a>
        <a class="link" href={addressOf("/journal", {}, { about: name })}>Its changes in the journal</a>
      </p>
    </section>
  );
}

/** What the peer answered since gonn started. */
export function Answers({ stats, now }: { stats: Stats; now: OutboundStats }) {
  return (
    <Fact name={`In the ${duration(stats.uptime_seconds)} since gonn started`}
      value={`took ${numberText(now.accepted)}, refused ${numberText(now.refused)}, deferred ${numberText(now.deferred)}`} />
  );
}

const away = "not connected";

function sendingText({ state: { name, outbound }, now }: OnePeer): string {
  if (outbound?.paused) {
    return "paused";
  }
  const open = now?.connections ?? 0;
  if (open > 0) {
    return `active, ${open} connection${open === 1 ? "" : "s"}`;
  }
  return outbound && now && isAway({ name, inbound: null, outbound: { ...now, paused: false } }) ? away : "active, nothing to send";
}

function pauseText(direction: "inbound" | "outbound", on: boolean, { outbound }: PeerState): string {
  if (!on) {
    return `The feed ${direction === "inbound" ? "from" : "to"} it goes on.`;
  }
  return direction === "inbound"
    ? "The feed from it is paused. Transfers in progress finish. The peer is asked to come back later, and most do."
    : `The feed to it is paused. Transfers in progress finish. New articles wait in the queue, each for ${duration(outbound!.queue_window_seconds)} at most.`;
}

// What the dialogs say. The first sentence is that of the command.

function Purging({ peer: { state: { name }, now } }: { peer: OnePeer }) {
  if (!now) {
    return <>gonn cannot read the queue of <bdi>{name}</bdi> now.</>;
  }
  const [before, after] = purgeWords(now);
  return (
    <>
      <div>{before}<bdi>{name}</bdi>{after}.</div>
      <div class="peer-lost">Nobody can bring them back. Articles that come until you confirm go too. Later ones are sent as before.</div>
    </>
  );
}

function Removing({ peer: { state: { name, inbound, management_users: users }, now } }: { peer: OnePeer }) {
  const logins = [...(inbound?.username ? ["of its feed"] : []), ...(users.length > 0 ? [`of its staff (${users.length})`] : [])];
  return (
    <>
      <div>Remove peer <bdi>{name}</bdi>, {removalWords(now)}, and move peers/<bdi>{name}</bdi>/ to peers/.removed/.</div>
      <div class="peer-lost">
        Its sessions and transfers end at once{logins.length > 0 && `, and the login${logins.length > 1 || users.length > 1 ? "s" : ""} ${logins.join(" and ")} no longer work${logins.length > 1 || users.length > 1 ? "" : "s"}`}.
        {" "}Nobody can bring the articles back.
      </div>
      <div class="peer-lost">
        The agreements, the subscription and the logins stay in the directory that is moved. To restore them, somebody moves it
        back on the server and runs <span class="code">gonn reload</span>.
      </div>
    </>
  );
}

// The settings

function Settings({ state }: { state: PeerState }) {
  const { legacy, inbound, outbound, path_identities: identities, subscription, management_users: users } = state;
  const { allowed, requested, effective } = subscription;
  return (
    <section class="peer-part" aria-labelledby="peer-settings">
      <h2 id="peer-settings" class="peer-title">Settings</h2>
      <dl class="facts">
        {legacy && (
          <Fact name="Kind" value={
            <>
              Legacy: its feeds run without TLS and a login, so anybody on the way can read and change them.{" "}
              <a class="link" href={`${handbookOf("08-peers")}#what-a-legacy-peer-costs`} target="_blank" rel="noopener">What that costs<span class="spoken"> (opens a new tab)</span></a>
            </>
          } />
        )}
        {outbound && (
          <>
            <Fact name="Feed to it: address" value={outbound.address} />
            {!legacy && <Fact name="Feed to it: TLS" value={<Tls outbound={outbound} />} />}
            {!legacy && <Fact name="Feed to it: login" value={<Login username={outbound.username} password={outbound.has_password} />} />}
            <Fact name="Feed to it: limits" value={`${outbound.connections} connection${outbound.connections === 1 ? "" : "s"} at most. An article waits ${duration(outbound.queue_window_seconds)} at most.`} />
          </>
        )}
        {inbound && (inbound.from
          ? <Fact name="Feed from it: comes from" value={<Names names={inbound.from} />} />
          : <Fact name="Feed from it: login" value={<Login username={inbound.username} password={inbound.has_password} />} />)}
        <Fact name="Groups that you allow" value={allowed || "none"} />
        <Fact name="Groups that it requests" value={
          <>
            <bdi>{requested || "none"}</bdi>
            {outbound && <span class="quiet peer-hint">gonn sends it the groups that are in both.</span>}
          </>
        } />
        {(effective.allowed !== allowed || effective.requested !== requested) && (
          <Fact name="In use until the next reload" value={<>allowed <bdi>{effective.allowed || "none"}</bdi>, requested <bdi>{effective.requested || "none"}</bdi></>} />
        )}
        <Fact name="Logins of its staff" value={users.length > 0 ? <Names names={users} /> : "none"} />
        <Fact name="Names in Path" value={
          <>
            <Names names={identities} />
            <span class="quiet peer-hint">gonn does not send it articles that have been there.</span>
          </>
        } />
      </dl>
      <p class="peer-links"><a class="link" href={addressOf("/peers/:peer/settings", { peer: state.name })}>Change the settings</a></p>
    </section>
  );
}

function Names({ names }: { names: readonly string[] }) {
  return <ul class="peer-list">{names.map((name) => <li key={name}><bdi>{name}</bdi></li>)}</ul>;
}

function Login({ username, password }: { username: string | undefined; password: boolean }) {
  return <><bdi>{username}</bdi><span class="quiet peer-hint">{password ? "Its password is set." : "It has no password."}</span></>;
}

function Tls({ outbound: { tls_mode: mode, tls_name: name, tls_ca: ca } }: { outbound: NonNullable<PeerState["outbound"]> }) {
  return (
    <>
      {mode === "starttls" ? "STARTTLS" : "implicit, from the first byte"}
      {name && <span class="quiet peer-hint">Name in the certificate: <bdi>{name}</bdi></span>}
      {ca && <span class="quiet peer-hint">CA file: <bdi>{ca}</bdi></span>}
    </>
  );
}
