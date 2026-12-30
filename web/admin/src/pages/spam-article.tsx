import { useId, useState } from "preact/hooks";
import type { App } from "../logic/app";
import { visible } from "../logic/control";
import type { PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import {
  countText, firstHeaders, newRuleAddress, resultText, sizeText, sourceText, traitText, type Finding, type SpamArticle,
} from "../logic/spam-hits";
import { clock } from "../logic/time";
import { plural } from "../logic/words";
import { Fact } from "../views/fact";
import { PageLink } from "../views/link";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { Table } from "../views/table";

export function SpamArticlePage({ app, params: { message } }: PageProps) {
  return (
    <>
      <nav class="ways" aria-label="Hits"><a class="link" href={addressOf("/spam/hits")}>All hits</a></nav>
      <FoundArticle app={app} id={message!} />
    </>
  );
}

/** What became of an article, also of one that gonn does not know: its hits, the article as text, and the way to a rule. */
export function FoundArticle({ app, id }: { app: App; id: string }) {
  const { data, error, reload } = useLoaded<SpamArticle>(app, "/spam/article", { query: { id } });
  // The answer to the question before stays until this one is there.
  const found = data?.message_id === id ? data : undefined;
  if (!found) {
    return error === undefined ? <p class="quiet" role="status">Loading…</p> : <Problem error={error} onRetry={() => void reload()} />;
  }
  const fate = visible(found.fate);
  // The name of the program stays small.
  const title = fate.startsWith("gonn ") ? fate : fate.charAt(0).toUpperCase() + fate.slice(1);
  return (
    <>
      <Problem error={error} onRetry={() => void reload()} />
      <div class="verdict spam-fate" role="status">
        <p class="verdict-title"><bdi>{title}.</bdi></p>
        <p class="verdict-text code"><bdi>{visible(found.message_id)}</bdi></p>
      </div>
      <Findings hits={found.hits} />
      <Content found={found} />
      {found.article && <MakeRule key={id} found={found} />}
    </>
  );
}

function Findings({ hits }: { hits: readonly Finding[] }) {
  return (
    <section aria-labelledby="findings">
      <h2 id="findings" class="message-part">What the filter found</h2>
      <Table<Finding & { id: number }> label="Hits of this article" rows={hits.map((hit, id) => ({ ...hit, id }))} rowId={({ id }) => id} empty="The spam filter has no hits for it in its list." columns={[
        { title: "Found by", text: ({ check, rule }) => `${check} ${rule}`, show: (hit) => (
          <>
            {hit.rule ? <>rule <PageLink to="/spam/rules/:rule" params={{ rule: hit.rule }}>{hit.rule}</PageLink></> : hit.check}
            {countText(hit) && <span class="fact-hint quiet">{countText(hit)}</span>}
            <span class="spam-below quiet">from <bdi>{sourceText(hit)}</bdi>, {timeOf(hit)}</span>
          </>
        ) },
        { title: "Says", text: ({ action }) => action },
        { title: "The article was", text: resultText },
        { title: "Came from", wide: true, long: true, text: sourceText },
        { title: "Time", wide: true, text: timeOf },
      ]} />
    </section>
  );
}

const timeOf = ({ time }: Finding) => clock(Date.parse(time), Date.now());

/** The article, as text alone. The daemon has decoded it and made it safe to show, and here nothing is read as markup. */
function Content({ found: { article, hits, unreadable } }: { found: SpamArticle }) {
  if (!article) {
    return unreadable ? <p class="spam-text error">The disk does not give the article. The storage page and the log have more.</p>
      : hits.length > 0 ? <p class="spam-text quiet">Without the article there is nothing to show, and nothing to make a rule from.</p> : null;
  }
  const { attachments, headers, headers_cut, text, text_cut } = article;
  return (
    <section aria-labelledby="article">
      <h2 id="article" class="message-part">The article</h2>
      <dl class="facts message-facts">{firstHeaders(article).map(({ name, value }) => <Fact key={name} name={name} value={visible(value) || "empty"} />)}</dl>
      {text ? <pre class="message-text" tabIndex={0} aria-label="Text of the article"><bdi>{visible(text)}</bdi></pre> : <p class="spam-text quiet">The article has no text.</p>}
      {text_cut && <p class="spam-text">There is more text than this. <code class="code">gonn spam show --full</code> on the server shows up to 1 MiB.</p>}
      {attachments.length > 0 && (
        <>
          <h3 class="message-part">{plural(attachments.length, "attachment")}, not opened</h3>
          <ul class="spam-attachments">
            {attachments.map(({ name, type, size }, at) => <li key={at}><bdi>{visible(name) || "without a name"}</bdi> <span class="quiet"><bdi>{visible(type) || "no type"}</bdi>, {sizeText(size)}</span></li>)}
          </ul>
        </>
      )}
      <details class="message-headers">
        <summary>Header ({plural(headers.length, "line")}{headers_cut && ", and more"})</summary>
        <pre class="message-text" tabIndex={0} aria-label="Header of the article">{headers.map(({ name, value }, at) => <bdi key={at} class="spam-header">{visible(`${name}: ${value}`)}{"\n"}</bdi>)}</pre>
        {headers_cut && <p class="spam-text">There is more than this.</p>}
      </details>
    </section>
  );
}

/** The way to the form for a rule, with a pattern that means exactly what is chosen here. */
function MakeRule({ found }: { found: SpamArticle }) {
  const { traits, rule_groups } = found;
  const [at, setAt] = useState(0);
  const name = useId();
  const chosen = traits[at];
  return (
    <section aria-labelledby="make-rule">
      <h2 id="make-rule" class="message-part">Make a rule</h2>
      {!chosen ? <p class="spam-text quiet">There is nothing in this article that a rule could look for by itself, or it is too long.</p> : (
        <>
          <fieldset class="secret-choice spam-traits">
            <legend class="form-label secret-title">For all articles that have the same</legend>
            {traits.map((trait, index) => (
              <label key={index} class="spam-trait">
                <input type="radio" name={name} checked={index === at} onChange={() => setAt(index)} />
                <span class="spam-trait-text">{traitText(trait)}: <bdi>{visible(trait.text)}</bdi></span>
              </label>
            ))}
          </fieldset>
          <p class="spam-text quiet">The pattern for it: <code class="code"><bdi>{visible(chosen.pattern)}</bdi></code></p>
          <p class="decide">
            <a class="button way is-framed" href={newRuleAddress(found, chosen, "drop")}>A rule that drops them…</a>
            <a class="button way is-framed" href={newRuleAddress(found, chosen, "accept")}>A rule that lets them through…</a>
          </p>
          <p class="spam-text quiet">
            This fills in the form for a new rule, and changes nothing yet. {rule_groups
              ? <>The rule that lets them through is for <bdi>{rule_groups.split(",").join(", ")}</bdi> only, since anybody can write any sender.</>
              : "Name the groups in a rule that lets articles through, since anybody can write any sender."}
          </p>
        </>
      )}
    </section>
  );
}
