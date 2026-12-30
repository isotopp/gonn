import type { ComponentChildren } from "preact";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import { Dialog } from "../../../shared/views/dialog";
import { useApp } from "../../../shared/views/use";
import type { Difference } from "../logic/edit";
import { commandKey, keepSingleKeys, singleKeys } from "../logic/keys";
import type { PageProps } from "../logic/pages";
import { clock } from "../logic/time";
import { defaultOf, keys, noteOf, offers, Review, type Decision, type Like, type LikeGroup, type Listed, type Proposal, type Reviewing } from "../logic/unknown";
import { Fact } from "../views/fact";
import { PageLink } from "../views/link";
import { Problem } from "../views/problem";
import { Table, type Column } from "../views/table";

/** What has to be asked before a decision: whether it is meant for all these groups, or whether the group is moderated. */
type Question = "like" | "hierarchy" | "moderation";

export function UnknownGroups({ app }: PageProps) {
  const review = useMemo(() => new Review(app), [app]);
  const state = useApp(review);
  const { list, later, proposal, like, ready, busy, done, error, changed, notKept, arrivals } = state;
  useLayoutEffect(() => {
    void review.start();
    return () => review.stop();
  }, [review]);
  const asked = app.state.place.query["group"];
  useEffect(() => {
    // Somebody changed the address, or followed a link to another group.
    if (asked && asked !== review.state.at && review.state.list?.some(({ name }) => name === asked)) {
      void review.open(asked);
    }
  }, [review, asked]);

  const heading = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    // The first one leaves the focus on the title of the page.
    if (arrivals < 2) {
      return undefined;
    }
    // After a dialog, which gives the focus back when it closes.
    const timer = setTimeout(() => {
      if (!document.activeElement?.matches("input[type=search]")) {
        heading.current?.focus();
      }
    });
    return () => clearTimeout(timer);
  }, [arrivals]);

  const [question, setQuestion] = useState<Question>();
  const decide = async (decision: Decision) => {
    if (!ready || !proposal || question || !offers(proposal, decision)) {
      return;
    }
    if (decision === "create" && proposal.state.maybe_moderated) {
      setQuestion("moderation");
    } else if (decision === "like" || (decision === "hierarchy" && defaultOf(proposal) !== "hierarchy")) {
      if (await review.findLike()) {
        setQuestion(decision);
      }
    } else {
      await review.decide(decision); // For a hierarchy, the page has all names.
    }
  };
  const answer = (decision: Decision, moderated?: boolean) => {
    void review.decide(decision, moderated);
    setQuestion(undefined);
  };

  const [single, setSingle] = useState(singleKeys);
  const onKey = (event: KeyboardEvent) => {
    const key = single && proposal ? commandKey(event) : undefined;
    const decision = key === "Enter" ? defaultOf(proposal!) : key !== undefined && Object.hasOwn(keys, key) ? keys[key] : undefined;
    if (decision) {
      event.preventDefault();
      void decide(decision);
    }
  };
  const latest = useRef(onKey);
  latest.current = onKey;
  useEffect(() => {
    const listener = (event: KeyboardEvent) => latest.current(event);
    document.addEventListener("keydown", listener);
    return () => document.removeEventListener("keydown", listener);
  }, []);

  return (
    <>
      <p class="unknown-intro quiet">Groups that articles or newgroups name, and this site does not carry. <PageLink to="/unknown/junk-list">The junk list</PageLink> has those that you decided against.</p>
      {notKept && (
        <p class="notice unknown-off"><span class="notice-text">
          gonn does not keep articles for unknown groups: <bdi>{notKept}</bdi>. It counts them all the same, so it can propose groups. To keep them, run <code class="code">gonn group junk enable</code> on the server.
        </span></p>
      )}
      {/* It stays in the page, so that a screen reader hears each change. */}
      <p class="unknown-done" role="status"><bdi>{done}</bdi></p>
      <Problem error={error} {...(proposal || busy ? {} : { onRetry: () => void review.retry() })} />
      {changed.length > 0 && <Table label="What is different" columns={differenceColumns} rows={changed} rowId={({ field }) => field} empty="" />}
      {!list && busy && <p class="quiet">Loading…</p>}
      {proposal && (
        <section class={classes("unknown", !ready && "is-waiting")} aria-labelledby="unknown-name" aria-busy={busy}>
          <h2 id="unknown-name" ref={heading} class="unknown-name" tabIndex={-1} aria-describedby="unknown-why unknown-left"><bdi>{proposal.state.name}</bdi></h2>
          <p id="unknown-left" class="unknown-left quiet">{leftText(state)}</p>
          <p id="unknown-why" class="unknown-why">gonn proposes to <strong>{proposedText(proposal)}</strong>, since <bdi>{proposal.state.reason}</bdi>.</p>
          <Facts proposal={proposal} />
          {defaultOf(proposal) === "hierarchy" && like && <Covered proposal={proposal} like={like} />}
          <Decisions proposal={proposal} ready={ready} single={single} onDecide={(decision) => void decide(decision)} />
          <p class="unknown-keys">
            <label><input type="checkbox" checked={single} onChange={(event) => {
              setSingle(event.currentTarget.checked);
              keepSingleKeys(event.currentTarget.checked);
            }} /> Decide with single keys</label>
            <span class="quiet"> Switch this off if you speak to the browser.</span>
          </p>
        </section>
      )}
      {list && !proposal && !busy && error === undefined && (
        <section class="unknown">
          <h2 ref={heading} class="unknown-name" tabIndex={-1} aria-describedby="unknown-end">{list.length === 0 ? "No group waits for your decision" : "That was all"}</h2>
          <p id="unknown-end">{later.size > 0 ? `You left ${count(later.size, "group", "groups")} for later.` : "A group is proposed when a newgroup for it waits, or after 3 articles of 2 authors."}</p>
          <button class="button is-main" onClick={() => void review.again()}>Look again</button>
        </section>
      )}
      {list && list.length > 0 && <Proposals state={state} onOpen={(name) => void review.open(name)} />}
      {question && proposal && (
        <Ask question={question} proposal={proposal} like={like} proposals={list!.length} onAnswer={answer} onClose={() => {
          setQuestion(undefined);
          review.dropLike();
        }} />
      )}
    </>
  );
}

const count = (number: number, one: string, many: string) => `${number.toLocaleString("en")} ${number === 1 ? one : many}`;

function leftText({ list = [], later }: Reviewing): string {
  return `${count(list.length - later.size, "group", "groups")} to decide on${later.size > 0 ? `, ${later.size.toLocaleString("en")} left for later` : ""}`;
}

function proposedText({ state }: Proposal): ComponentChildren {
  return state.default === "create" ? "create it" : state.default === "junk" ? "junk it" : <>junk all of <bdi>{state.hierarchy}</bdi></>;
}

function Facts({ proposal: { state: { newgroup, similar, signed_hierarchy: signed, maybe_moderated: maybe }, seen } }: { proposal: Proposal }) {
  const { articles, approved, authors, or_more_authors: more, first, last, peers, subject, message_id: id } = seen;
  const now = Date.now();
  const approvedText = approved === 0 ? "none approved" : approved === articles ? "all approved" : `${approved.toLocaleString("en")} approved`;
  return (
    <dl class="facts unknown-facts">
      {newgroup && (
        <Fact name="Newgroup" value={(
          <>
            {newgroup.moderated ? "Moderated" : "Unmoderated"}, <bdi>{[newgroup.signature.state, newgroup.signature.reason].filter(Boolean).join(": ")}</bdi>
            {newgroup.description && <span class="unknown-line"><bdi>{newgroup.description}</bdi></span>}
            <span class="unknown-line quiet">{clock(Date.parse(newgroup.received), now)}, <bdi>{newgroup.message_id}</bdi></span>
          </>
        )} />
      )}
      <Fact name="Articles" value={articles === 0 ? "None" : (
        <>
          {articles.toLocaleString("en")}, {approvedText}
          {maybe && <span class="unknown-line">So the group may be moderated. The page asks before it creates it.</span>}
        </>
      )} />
      {articles > 0 && <Fact name="Authors" value={`${authors}${more ? " or more" : ""}`} />}
      {peers.length > 0 && <Fact name="Peers" value={<ul class="unknown-peers">{peers.map((peer) => <li key={peer}><bdi>{peer}</bdi></li>)}</ul>} />}
      {first && last && (
        <Fact name="Last article" value={(
          <>
            <bdi>{subject || "No subject"}</bdi>
            <span class="unknown-line quiet">{clock(Date.parse(last), now)}, <bdi>{id}</bdi></span>
          </>
        )} />
      )}
      {first && articles > 1 && <Fact name="First article" value={clock(Date.parse(first), now)} />}
      {signed && similar && <Fact name="Similar" value={<><PageLink to="/groups/:group" params={{ group: similar }}>{similar}</PageLink>, which the site carries</>} />}
    </dl>
  );
}

function Covered({ proposal: { state: { hierarchy } }, like }: { proposal: Proposal; like: Like }) {
  return (
    <div class="unknown-covered">
      <p class="unknown-line">Junking all of <bdi>{hierarchy}</bdi> is about {like.groups.length === 1 ? "this group" : `these ${like.groups.length.toLocaleString("en")} groups`}, and every new one in it that comes later:</p>
      <Names groups={like.groups} />
    </div>
  );
}

/** It scrolls, also by keyboard, so that hundreds of names leave the buttons where they are. */
function Names({ groups, notes = false }: { groups: readonly LikeGroup[]; notes?: boolean }) {
  return (
    <ul class="unknown-names" tabIndex={0} aria-label="Groups that this is about">
      {groups.map((group) => {
        const note = notes ? noteOf(group).join(". ") : "";
        return <li key={group.name}><bdi>{group.name}</bdi>{note && <span class="unknown-line quiet"><bdi>{note}</bdi></span>}</li>;
      })}
    </ul>
  );
}

function Decisions({ proposal, ready, single, onDecide }: { proposal: Proposal; ready: boolean; single: boolean; onDecide: (decision: Decision) => void }) {
  const standard = defaultOf(proposal);
  const names: Record<Decision, ComponentChildren> = {
    create: "Create", like: "Create all like it", junk: "Junk", hierarchy: <>Junk all of <bdi>{proposal.state.hierarchy}</bdi></>, later: "Later",
  };
  return (
    <div class="unknown-decisions" role="group" aria-label="Decision">
      {Object.entries(keys).filter(([, decision]) => offers(proposal, decision)).map(([key, decision]) => {
        const main = decision === standard;
        return (
          // Not `disabled`, since a browser takes the focus from such a button.
          <button key={key} class={classes("button", main ? "is-main" : "is-framed")} aria-disabled={!ready}
            aria-keyshortcuts={single ? `${key}${main ? " Enter" : ""}` : undefined} onClick={() => onDecide(decision)}>
            {names[decision]}
            {single && <span class="unknown-key" aria-hidden="true"><kbd>{key}</kbd>{main && <kbd>Enter</kbd>}</span>}
          </button>
        );
      })}
    </div>
  );
}

function Ask({ question, proposal: { state: { name, hierarchy } }, like, proposals, onAnswer, onClose }: {
  question: Question; proposal: Proposal; like: Like | undefined; proposals: number; onAnswer: (decision: Decision, moderated?: boolean) => void; onClose: () => void;
}) {
  const cancel = <button class="button is-main" autofocus onClick={onClose}>Cancel</button>;
  if (question === "moderation") {
    return (
      <Dialog id="ask" title={`Is ${name} moderated?`} onClose={onClose}>
        <p class="dialog-text">All its articles are approved, and no newgroup says what the group is. In a moderated group, posts of readers go to the moderator by mail.</p>
        <p class="dialog-actions">
          {cancel}
          <button class="button is-framed" onClick={() => onAnswer("create", true)}>Create it moderated</button>
          <button class="button is-framed" onClick={() => onAnswer("create", false)}>Create it unmoderated</button>
        </p>
      </Dialog>
    );
  }
  const { groups } = like!;
  const all = groups.length.toLocaleString("en");
  return question === "like" ? (
    <Dialog id="ask" title={groups.length === 1 ? "Create this group?" : `Create these ${all} groups?`} onClose={onClose}>
      <Names groups={groups} notes />
      <p class="dialog-actions">{cancel}<button class="button is-framed" onClick={() => onAnswer("like")}>{groups.length === 1 ? "Create it" : `Create ${all} groups`}</button></p>
    </Dialog>
  ) : (
    <Dialog id="ask" title={`Junk all of ${hierarchy}?`} onClose={onClose}>
      <p class="dialog-text">That is {all} of the {count(proposals, "proposal", "proposals")}, and every new group in <bdi>{hierarchy}</bdi> that comes later:</p>
      <Names groups={groups} />
      <p class="dialog-actions">{cancel}<button class="button is-framed is-danger" onClick={() => onAnswer("hierarchy")}>Junk all of <bdi>{hierarchy}</bdi></button></p>
    </Dialog>
  );
}

const differenceColumns: Column<Difference>[] = [
  { title: "Different", text: ({ field }) => field },
  { title: "Before", text: ({ before }) => before || "–" },
  { title: "Now", text: ({ now }) => now || "–" },
];

const words: Readonly<Record<Listed["default"], string>> = { create: "Create", junk: "Junk", junk_hierarchy: "Junk its hierarchy" };

function Proposals({ state: { list = [], later, at }, onOpen }: { state: Reviewing; onOpen: (name: string) => void }) {
  const [filter, setFilter] = useState("");
  const columns: Column<Listed>[] = [
    { title: "Group", text: ({ name }) => name, show: ({ name }) => (
      <button class="link unknown-open" aria-current={name === at ? "true" : undefined} onClick={() => onOpen(name)}><bdi>{name}</bdi></button>
    ) },
    { title: "gonn proposes", text: (each) => words[each.default], wide: true },
    { title: "Articles", text: ({ articles }) => articles.toLocaleString("en"), number: true },
    { title: "", text: ({ name }) => (later.has(name) ? "later" : "") },
  ];
  return (
    <section class="unknown-all" aria-labelledby="unknown-all">
      <h2 id="unknown-all" class="group-heading">All proposals</h2>
      <Table label="All proposals" columns={columns} rows={list} rowId={({ name }) => name} empty="" filter={[filter, setFilter]} />
    </section>
  );
}
