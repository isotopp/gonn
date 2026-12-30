import type { ComponentChildren } from "preact";
import { useEffect, useId, useRef, useState } from "preact/hooks";
import { classes } from "../../../shared/views/classes";
import type { Access, Site } from "../logic/api";
import {
  attentionEvery, coverageText, inboundText, isAway, keyOf, linkOf, linkToPeer, newsOf, numbersEvery, outboundText, patience, severityNames,
  verdictOf, waitingText, type Articles, type Attention, type Item, type Numbers, type Peer,
} from "../logic/overview";
import type { Page, PageProps } from "../logic/pages";
import { sizeText } from "../logic/storage";
import { duration } from "../logic/time";
import { numberText } from "../logic/words";
import { Fact } from "../views/fact";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { Table } from "../views/table";

/** The first page: what needs attention, then the site, its articles and its peers. */
export function Overview({ app, pages }: PageProps) {
  const attention = useLoaded<Attention>(app, "/attention", { every: attentionEvery, timeout: patience });
  const site = useLoaded<Site>(app, "/site", { every: numbersEvery, timeout: patience });
  const numbers = useLoaded<Numbers>(app, "/overview", { every: numbersEvery, timeout: patience });
  const access = app.state.session!.access;
  const failed = [attention, site, numbers].filter(({ error }) => error !== undefined);
  const news = useNews(attention.data?.items);
  return (
    <>
      <p id="news" class="spoken" role="status"><bdi>{news}</bdi></p>
      <Problem error={failed[0]?.error} onRetry={() => failed.forEach(({ reload }) => void reload())} />
      {attention.data ? (
        <Verdict items={attention.data.items} peers={numbers.data?.peers} pages={pages} access={access}
          past={app.state.lost !== undefined ? "gonn stopped answering" : attention.error !== undefined ? "the list could no longer be read" : ""} />
      ) : attention.error === undefined && <p class="quiet">Loading…</p>}
      <div class="overview-pair">
        {site.data && <SiteFacts site={site.data} />}
        {numbers.data && <Day articles={numbers.data.articles} />}
      </div>
      {numbers.data && <Peers peers={numbers.data.peers} pages={pages} access={access} />}
    </>
  );
}

/** What a screen reader is told: items that the last list did not have. What is there at first is no news. */
function useNews(items: readonly Item[] | undefined): string {
  const [news, setNews] = useState("");
  const before = useRef<readonly Item[]>(undefined);
  useEffect(() => {
    if (items) {
      setNews(before.current ? newsOf(before.current, items) : "");
      before.current = items;
    }
  }, [items]);
  return news;
}

/** `past` says what happened since, if the list may no longer be true. */
function Verdict({ items, peers, pages, access, past }: { items: readonly Item[]; peers: readonly Peer[] | undefined; pages: readonly Page[]; access: Access; past: string }) {
  const { mood, title, text } = verdictOf(items, peers);
  return (
    <section class="overview-part" aria-labelledby="attention">
      <div class={`verdict is-${past ? "past" : mood}`}>
        <h2 id="attention" class="verdict-title">{past ? "Not known now" : title}</h2>
        {past ? <p class="verdict-text">{`Before ${past}: ${title.toLowerCase()}.`}</p> : text && <p class="verdict-text">{text}</p>}
      </div>
      {items.length > 0 && (
        <ul class="items">{items.map((item) => <ItemView key={keyOf(item)} item={item} pages={pages} access={access} />)}</ul>
      )}
    </section>
  );
}

function ItemView({ item, pages, access }: { item: Item; pages: readonly Page[]; access: Access }) {
  const id = useId();
  const link = linkOf(pages, access, item);
  return (
    <li class={`item is-${item.severity}`}>
      <p class="item-severity">{severityNames[item.severity]}</p>
      <p id={id} class="item-text"><bdi>{item.text}</bdi></p>
      <p class="item-links">
        {link && <a class="link" href={link.address} aria-describedby={id}><bdi>{link.title}</bdi></a>}
        <a class="link" href={item.chapter} target="_blank" rel="noopener" aria-describedby={id}>What to do<span class="spoken"> (opens a new tab)</span></a>
      </p>
    </li>
  );
}

function SiteFacts({ site: { name, version, uptime_seconds, listeners } }: { site: Site }) {
  return (
    <Part title="Site">
      <Fact name="Name" value={name} />
      <Fact name="Version" value={version} />
      <Fact name="Uptime" value={duration(uptime_seconds)} />
      <Fact name="NNTP with implicit TLS" value={listeners.nntp_implicit_tls || "off"} />
      <Fact name="NNTP with STARTTLS" value={listeners.nntp_starttls || "off"} />
      <Fact name="Web" value={listeners.management_https || "off"} />
      <Fact name="Metrics over HTTP" value={listeners.metrics_http || "off"} />
    </Part>
  );
}

function Day({ articles }: { articles: Articles | null }) {
  const title = "Articles of the last 24 hours";
  if (!articles) {
    return <Part title={title} note="The numbers cannot be read now. The log of gonn has the reason." />;
  }
  const note = coverageText(articles, duration);
  if (articles.minutes === 0) {
    return <Part title={title} note={note} />;
  }
  return (
    <Part title={title} note={note}>
      <Fact name="Accepted" value={numberText(articles.accepted)} />
      <Fact name="Their size" value={sizeText(articles.accepted_bytes)} />
      <Fact name="Refused" hint="Mostly known already" value={numberText(articles.refused)} />
      <Fact name="Rejected" hint="Sent, but not wanted here" value={numberText(articles.rejected)} />
      <Fact name="Deferred" hint="To be sent again later" value={numberText(articles.deferred)} />
    </Part>
  );
}

function Peers({ peers, pages, access }: { peers: readonly Peer[]; pages: readonly Page[]; access: Access }) {
  return (
    <section class="overview-part" aria-labelledby="peers">
      <h2 id="peers" class="overview-title">Peers</h2>
      <Table label="Peers" rows={peers} rowId={({ name }) => name} empty="This site has no peers yet." columns={[
        {
          title: "Peer", long: true, text: ({ name }) => name, show: ({ name }) => {
            const link = linkToPeer(pages, access, name);
            return link ? <a class="link" href={link.address}><bdi>{name}</bdi></a> : <bdi>{name}</bdi>;
          },
        },
        // In this order, a phone has room for all but the last.
        { title: "Feed to it", text: outboundText, show: (peer) => <span class={classes(isAway(peer) && "peer-away")}>{outboundText(peer)}</span> },
        { title: "Waiting", text: waitingText, number: true },
        { title: "Feed from it", text: inboundText },
      ]} />
    </section>
  );
}

function Part({ title, note = "", children }: { title: string; note?: string; children?: ComponentChildren }) {
  const id = useId();
  return (
    <section class="overview-part" aria-labelledby={id}>
      <h2 id={id} class="overview-title">{title}</h2>
      {children && <dl class="facts">{children}</dl>}
      {note && <p class="overview-note quiet">{note}</p>}
    </section>
  );
}
