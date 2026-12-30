import type { ComponentChildren } from "preact";
import { useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { ApiError } from "../logic/api";
import type { Marked } from "../logic/app";
import {
  canApprove, decide, effectText, goneText, groupChanges, shellQuoted, signatureWords, titleOf, visible,
  type ControlDetails, type ControlMessage, type ControlMessages, type Decision, type Waiting,
} from "../logic/control";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import { clock } from "../logic/time";
import { Confirm } from "../views/confirm";
import { useLoaded } from "../views/load";
import { OutcomeNotice } from "../views/outcome";
import { Problem } from "../views/problem";
import { Proof } from "../views/signature";

/** What became of the last try to decide. */
interface Tried {
  readonly decision: Decision;
  readonly done: boolean;
  readonly text: string;
  readonly present: Marked<ControlMessage> | undefined;
}

export function ControlMessagePage({ app, params }: PageProps) {
  const id = params.id!;
  const { data, error, reload } = useLoaded<ControlDetails>(app, `/control-messages/${encodeURIComponent(id)}`);
  const { data: list } = useLoaded<ControlMessages>(app, "/control-messages");
  const [tried, setTried] = useState<Tried>();
  const [busy, setBusy] = useState(false);
  const [asked, setAsked] = useState(false);

  // The order is that of the list when the page was opened, so it still has this message afterwards.
  const at = list?.messages.findIndex(({ state }) => state.message_id === id) ?? -1;
  const ways = <Ways list={list?.messages ?? []} at={at} />;
  if (!data) {
    const gone = error instanceof ApiError && error.code === "not_found";
    return (
      <>
        {ways}
        {gone ? <OutcomeNotice title="This message no longer waits" about={id}><p class="decide-text">Somebody decided on it, a newer message took its place, or it had no point any more.</p></OutcomeNotice>
          : error === undefined ? <p class="quiet">Loading…</p> : <Problem error={error} onRetry={() => void reload()} />}
      </>
    );
  }

  // After somebody else changed it, the page goes on with what there is now.
  const now = tried?.present;
  const message: Waiting = now?.state ? { mark: now.mark, state: now.state } : data;
  const { state } = message;
  const over = tried?.done === true || now?.state === null;
  const act = async (decision: Decision) => {
    setBusy(true);
    const { results } = await decide(app, decision, [message]);
    const { done, text, present } = results[0]!;
    // What it changed to stays if the next try fails for another reason.
    setTried({ decision, done, text, present: present ?? (done ? undefined : now) });
    setBusy(false);
  };
  const proven = signatureWords(state.signature.state).proof === "genuine";
  return (
    <>
      {ways}
      {tried && (
        <OutcomeNotice about={tried} title={tried.done ? (tried.decision === "approve" ? "Approved" : "Ignored") : now?.state === null ? "This message no longer waits" : "Nothing was done"}>
          <p class="decide-text"><bdi>{tried.done ? doneText(tried.decision, state) : visible(now?.state === null ? goneText : tried.text)}</bdi></p>
        </OutcomeNotice>
      )}
      <h2 class="message-title"><bdi>{titleOf(state)}</bdi></h2>
      <Proof message={state} />
      <Effect message={state} details={data} over={over} />
      {!over && (
        <p class="decide">
          {canApprove(state) && (
            <button class={classes("button", proven ? "is-main" : "is-framed")} disabled={busy} onClick={() => (state.effect!.kind === "remove" ? setAsked(true) : void act("approve"))}>
              {state.effect!.kind === "remove" ? "Approve…" : proven ? "Approve" : "Approve without proof"}
            </button>
          )}
          <button class="button is-framed" disabled={busy} onClick={() => void act("ignore")}>Ignore</button>
          <span class="quiet">Ignoring it takes it off the list and changes no group.</span>
        </p>
      )}
      <dl class="facts message-facts">
        <Fact name="Sender, as it says">{visible(state.sender ?? "") || "not known"}</Fact>
        <Fact name="Sent, as it says">{timeOf(state.posted)}</Fact>
        <Fact name="Came here">{timeOf(state.received)}</Fact>
        <Fact name="Message-ID">{visible(state.message_id)}</Fact>
      </dl>
      <Article details={data} />
      {asked && (
        <Confirm title={`Remove ${visible(state.scope)}?`} action="Remove the group" onClose={() => setAsked(false)} onConfirm={() => act("approve")}>
          {`${proven ? "" : "This message is not proven to be genuine.\n\n"}Readers no longer see the group or its articles, and new articles in it are not kept, unless they are also in another group that you carry. Articles that are stored stay until they are overwritten or expire.`}
        </Confirm>
      )}
    </>
  );
}

function doneText(decision: Decision, message: ControlMessage): string {
  if (decision === "ignore") {
    return "Your groups are as they were.";
  }
  const name = visible(message.scope);
  switch (message.effect?.kind) {
    case "add": return `You carry ${name} now.`;
    case "remove": return `You no longer carry ${name}.`;
    case "change": return `${name} is changed.`;
    default: return "Nothing had to be changed.";
  }
}

const timeOf = (time: string | undefined) => (time ? clock(Date.parse(time), Date.now()) : "not known");

function Ways({ list, at }: { list: readonly Waiting[]; at: number }) {
  const way = (to: Waiting | undefined, text: string) => to && <a class="link" href={addressOf("/control-messages/:id", { id: to.state.message_id })}>{text}</a>;
  return (
    <nav class="ways" aria-label="Messages that wait">
      <a class="link" href={addressOf("/control-messages")}>All messages</a>
      {at >= 0 && <span class="quiet">{at + 1} of {list.length}</span>}
      {at >= 0 && way(list[at - 1], "Previous")}
      {at >= 0 && way(list[at + 1], "Next")}
    </nav>
  );
}

function Effect({ message, details, over }: { message: ControlMessage; details: ControlDetails; over: boolean }) {
  const { effect } = message;
  const counts = details.checkgroups;
  return (
    <section aria-labelledby="effect">
      <h3 id="effect" class="message-part">What approving it would change</h3>
      {effect && <p class="decide-text"><bdi>{effectText(message)}.</bdi></p>}
      {effect?.kind === "refused" && <p class="decide-text error"><bdi>{visible(effect.refused ?? "")}</bdi></p>}
      {(effect?.kind === "add" || effect?.kind === "change") && (
        <dl class="facts message-facts">
          {groupChanges(effect.before, effect.after).map(({ field, before, after }) => (
            <Fact key={field} name={field}>{effect.kind === "change" ? <><bdi>{before || "none"}</bdi> → <bdi>{after || "none"}</bdi></> : after}</Fact>
          ))}
        </dl>
      )}
      {counts && (
        <>
          <p class="decide-text">
            A <code class="code">checkgroups</code> lists all groups of a hierarchy. This one has {counts.listed.toLocaleString("en")}{counts.skipped > 0 && `, and ${counts.skipped.toLocaleString("en")} ${counts.skipped === 1 ? "line" : "lines"} that gonn cannot use`}.
            To bring your groups in line with it, gonn would:
          </p>
          <dl class="facts message-facts">
            <Fact name="Add groups">{counts.add.toLocaleString("en")}</Fact>
            <Fact name="Remove groups">{counts.remove.toLocaleString("en")}</Fact>
            <Fact name="Change the moderation">{counts.moderate.toLocaleString("en")}</Fact>
            <Fact name="Change descriptions">{counts.describe.toLocaleString("en")}</Fact>
          </dl>
          {message.new_hierarchies && message.new_hierarchies.length > 0 && <p class="decide-text error">You carry no group in <bdi>{visible(message.new_hierarchies.join(", "))}</bdi> yet, so this would add all of it.</p>}
          {!over && (
            <>
              <p class="decide-text">You choose which of these to make. Nothing changes before you apply them.</p>
              <p class="decide">
                <a class={classes("button", "way", signatureWords(message.signature.state).proof === "genuine" ? "is-main" : "is-framed")}
                  href={addressOf("/control-messages/:id/checkgroups", { id: message.message_id })}>Choose the changes</a>
              </p>
              <details class="message-headers">
                <summary>With a script on the server</summary>
                <p class="decide-text">This writes a script that you read and edit before you run it. It changes nothing by itself:</p>
                <pre class="command" tabIndex={0}><code>gonn group control checkgroups {shellQuoted(message.message_id)} &gt; checkgroups.sh</code></pre>
              </details>
            </>
          )}
        </>
      )}
    </section>
  );
}

function Article({ details: { article, article_error } }: { details: ControlDetails }) {
  return (
    <section aria-labelledby="article">
      <h3 id="article" class="message-part">What the sender wrote</h3>
      {article ? (
        <>
          {article.text ? <pre class="message-text" tabIndex={0} aria-label="Text of the message"><bdi>{visible(article.text)}</bdi></pre> : <p class="quiet">The message has no text.</p>}
          {article.cut && <p class="quiet">It is too long, so not all is shown here.</p>}
          <details class="message-headers">
            <summary>Header ({article.headers.length} lines)</summary>
            <pre class="message-text" tabIndex={0} aria-label="Header of the message"><bdi>{article.headers.map(({ name, value }) => visible(`${name}: ${value}`)).join("\n")}</bdi></pre>
          </details>
        </>
      ) : <p class="quiet">There is no text to show: <bdi>{visible(article_error ?? "")}</bdi>.</p>}
    </section>
  );
}

function Fact({ name, children }: { name: string; children: ComponentChildren }) {
  return (
    <div class="fact">
      <dt class="fact-name">{name}</dt>
      <dd class="fact-value"><bdi>{children}</bdi></dd>
    </div>
  );
}
