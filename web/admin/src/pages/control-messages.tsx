import { useState } from "preact/hooks";
import { canApprove, decide, effectText, signatureWords, titleOf, visible, type ControlMessages, type Decision, type Outcome, type Waiting } from "../logic/control";
import { matches } from "../logic/filter";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import { clock } from "../logic/time";
import { Confirm } from "../views/confirm";
import { useLoaded } from "../views/load";
import { OutcomeNotice } from "../views/outcome";
import { Problem } from "../views/problem";
import { useQuery } from "../views/query";
import { SignatureBadge } from "../views/signature";
import { Table, type Column } from "../views/table";

const plural = (count: number, one: string, many = `${one}s`) => `${count.toLocaleString("en")} ${count === 1 ? one : many}`;
const idOf = ({ state }: Waiting) => state.message_id;

/** The list of what waits. It is loaded again only after a decision, so that nothing moves under the hand of who selects. */
export function ControlMessagesPage({ app }: PageProps) {
  const { data, error, reload } = useLoaded<ControlMessages>(app, "/control-messages");
  const filter = useQuery(app, "filter");
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set());
  const [asked, setAsked] = useState<Decision>();
  const [outcome, setOutcome] = useState<Outcome>();

  const columns: Column<Waiting>[] = [
    { title: "Message", text: ({ state }) => titleOf(state), show: (row) => (
      <span class="pick">
        <input class="pick-box" type="checkbox" aria-label={`Select ${titleOf(row.state)}`} checked={picked.has(idOf(row))} onChange={({ currentTarget: { checked } }) => setPicked((before) => {
          const next = new Set(before);
          checked ? next.add(idOf(row)) : next.delete(idOf(row));
          return next;
        })} />
        <a class="link pick-name" href={addressOf("/control-messages/:id", { id: idOf(row) })}><bdi>{titleOf(row.state)}</bdi></a>
      </span>
    ) },
    { title: "Signature", text: ({ state }) => signatureWords(state.signature.state).label, show: ({ state }) => <SignatureBadge state={state.signature.state} /> },
    { title: "Approving it", text: ({ state }) => effectText(state) },
    { title: "Sender, as it says", text: ({ state }) => visible(state.sender ?? "–") },
    { title: "Sent", text: ({ state }) => (state.posted ? clock(Date.parse(state.posted), Date.now()) : "–") },
  ];

  if (!data) {
    return error === undefined ? <p class="quiet">Loading…</p> : <Problem error={error} onRetry={() => void reload()} />;
  }
  const rows = data.messages;
  // What the filter hides is not decided on.
  const found = filter[0] ? rows.filter((row) => matches(filter[0], columns.map(({ text }) => String(text(row))))) : rows;
  const chosen = found.filter((row) => picked.has(idOf(row)));
  const approvable = chosen.filter(({ state }) => canApprove(state));
  const about = asked === "approve" ? approvable : chosen;

  return (
    <>
      <Problem error={error} onRetry={() => void reload()} />
      {outcome && <ListOutcome outcome={outcome} />}
      {rows.length > 0 && (
        <>
          <p>These messages could change your groups and did not take effect by themselves. Open one to read it.</p>
          {data.count > rows.length && <p class="quiet">The first {rows.length.toLocaleString("en")} of {data.count.toLocaleString("en")} are here. Those that are not are <code class="code">newgroup</code> messages for groups that you do not carry.</p>}
          <div class="decide" role="group" aria-label="Decide on several">
            <button class="button is-framed" onClick={() => setPicked(new Set(chosen.length === found.length ? [] : found.map(idOf)))}>
              {chosen.length === found.length && found.length > 0 ? "Select none" : `Select all ${found.length}`}
            </button>
            <button class="button is-framed" disabled={approvable.length === 0} onClick={() => setAsked("approve")}>Approve…</button>
            <button class="button is-framed" disabled={chosen.length === 0} onClick={() => setAsked("ignore")}>Ignore…</button>
            <span class="quiet" role="status">{chosen.length === 0 ? "None selected" : `${chosen.length} selected`}</span>
          </div>
        </>
      )}
      <Table label="Control messages that wait" columns={columns} rows={rows} rowId={idOf} filter={rows.length > 0 ? filter : undefined} empty="No control message waits for a decision." />
      {asked && (
        <Confirm title={`${asked === "approve" ? "Approve" : "Ignore"} ${plural(about.length, "message")}?`} action={asked === "approve" ? "Approve" : "Ignore"}
          onClose={() => setAsked(undefined)}
          onConfirm={async () => {
            const result = await decide(app, asked, about);
            await reload();
            setPicked(new Set(result.results.filter(({ done }) => !done).map(({ message }) => idOf(message))));
            setOutcome(result);
          }}>
          <Question decision={asked} messages={about} left={chosen.length - about.length} />
        </Confirm>
      )}
    </>
  );
}

function Question({ decision, messages, left }: { decision: Decision; messages: readonly Waiting[]; left: number }) {
  const proofs = messages.map(({ state }) => signatureWords(state.signature.state).proof);
  const unproven = proofs.filter((proof) => proof !== "genuine").length;
  return (
    <>
      {decision === "ignore" ? <p class="decide-text">They go from the list, and your groups stay as they are.</p>
        : unproven > 0 && <p class="decide-text error">{messages.length === 1 ? "It is not proven to be genuine." : unproven === messages.length ? "None of them is proven to be genuine." : `${unproven} of them ${unproven === 1 ? "is" : "are"} not proven to be genuine.`}</p>}
      {left > 0 && <p class="decide-text">{plural(left, "selected message is", "selected messages are")} left out: the changes of a checkgroups are chosen on its own page, and some messages cannot be approved.</p>}
      <ul class="decide-list">
        {messages.map(({ mark, state }) => <li key={mark}><bdi>{decision === "approve" ? effectText(state) : titleOf(state)}</bdi></li>)}
      </ul>
    </>
  );
}

function ListOutcome({ outcome }: { outcome: Outcome }) {
  const failed = outcome.results.filter(({ done }) => !done);
  const done = outcome.results.length - failed.length;
  const word = outcome.decision === "approve" ? "approved" : "ignored";
  return (
    <OutcomeNotice title={`${plural(done, "message")} ${word}${failed.length > 0 ? `, ${failed.length} not` : ""}`} about={outcome}>
      {failed.length > 0 && (
        <ul class="outcome-list">
          {failed.map(({ message, text }) => <li key={message.mark}><strong><bdi>{titleOf(message.state)}</bdi></strong>: <bdi>{visible(text)}</bdi></li>)}
        </ul>
      )}
    </OutcomeNotice>
  );
}
