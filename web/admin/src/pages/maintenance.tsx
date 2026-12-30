import type { ComponentChildren } from "preact";
import { useEffect, useId, useRef } from "preact/hooks";
import { valueText } from "../../../shared/charts/chart";
import { classes } from "../../../shared/views/classes";
import type { App } from "../logic/app";
import { isRunning } from "../logic/jobs";
import { endOf, type Entry } from "../logic/journal";
import { refreshOf, stateText, type HeaderFile, type Maintenance } from "../logic/maintenance";
import { handbookOf, type PageProps } from "../logic/pages";
import { addressOf } from "../logic/place";
import { clock } from "../logic/time";
import { Fact } from "../views/fact";
import { JobPanel, useJob } from "../views/jobs";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";

const count = (number: number) => number.toLocaleString("en-GB");
const when = (time: string) => clock(Date.parse(time), Date.now());

/** The jobs that somebody runs now and then, with what to know before and how the last one ended. */
export function MaintenancePage({ app }: PageProps) {
  const { data, error, reload } = useLoaded<Maintenance>(app, "/maintenance", { every: refreshOf });
  const shared = { app, data, onEnd: () => void reload() };
  return (
    <>
      <Problem error={error} onRetry={() => void reload()} />
      <p class="quiet">These jobs run in the background, also after you close this page. gonn takes articles and serves readers meanwhile.</p>
      {data?.last_error && <p class="maintenance-unknown error">The journal cannot be read, so the last runs are not known: <bdi>{data.last_error.text}</bdi></p>}
      <Part {...shared} title="Expiry" action="operator.expire" path="/maintenance/expiry" button="Run expiry" lastName="Last run by hand"
        does="It removes what is past its time: references to articles that are gone from the buffers, whole weeks of history, deliveries that waited too long, and the notes of who wrote a post. It also deletes retired buffers that are marked for it and empty. gonn does the same by itself once a day, so you need this only after a run that failed, or to apply a shorter time now."
        takes="It reads the reference to every stored article, so it takes longer the more there are. You can stop it: the next run goes on from there."
        wrong="It goes on with the rest, and says what it has removed. The next daily run tries again."
        note="The daily runs are not in the journal. The log has them." />
      <Part {...shared} title="Check of the stores" action="storage.check" path="/maintenance/check" button="Check the stores"
        does="It reads all of the metadata database and all tables of the article store, and looks for damage that nobody has met yet. It changes nothing."
        takes="As long as it takes to read both from the disk, and longer for the article store, since it rests half of the time to leave the disk to others. You can stop it at any time."
        wrong={<>
          <strong>If it finds damage, gonn takes no articles and no posts any more</strong> until it is started again. It then refuses to start with the damaged store, unless metadata.check-at-start is off. So restore the store from a backup first:
          {" "}<Handbook to="13-backup-and-recovery#a-damaged-article-store">the article store</Handbook>, <Handbook to="13-backup-and-recovery#a-damaged-metadata-database">the metadata database</Handbook>.
        </>} />
      <Part {...shared} title="Header file for searches" action="search.rebuild" path="/maintenance/header-file" button="Make it again" lastName="Last begun"
        blocked={data?.search.rebuild ? "A new file is being made." : undefined} hidden={data?.search.enabled === false}
        does="It makes a new file with the subject and author of each stored article, which searches read. They use the old file until the new one is complete. You need this if parts of the file cannot be read, and they stay."
        takes="One to two minutes for 5 million articles if the disk is fast, and longer if not. The job ends when the work has begun, and this page shows how far it is."
        wrong="It does not begin if the disk has no room for both files. If the room runs out later, gonn gives the new file up and the log says why. In both cases the old one stays. If gonn is stopped meanwhile, begin again.">
        {data && <File file={data.search} />}
      </Part>
    </>
  );
}

function Handbook({ to, children }: { to: string; children: string }) {
  return <a class="link" href={handbookOf(to)} target="_blank" rel="noopener">{children}<span class="spoken"> (opens a new tab)</span></a>;
}

interface PartProps {
  readonly app: App;
  readonly data: Maintenance | undefined;
  readonly title: string;
  readonly action: string;
  readonly path: string;
  readonly button: string;
  readonly does: string;
  readonly takes: string;
  readonly wrong: ComponentChildren;
  readonly lastName?: string;
  readonly note?: string;
  /** Why it cannot be started now. */
  readonly blocked?: string | undefined;
  readonly hidden?: boolean;
  readonly children?: ComponentChildren;
  onEnd(): void;
}

function Part({ app, data, title, action, path, button, does, takes, wrong, lastName = "Last run", note, blocked, hidden, children, onEnd }: PartProps) {
  const id = useId();
  const run = useJob<never, { text: string }>(app, action);
  const { job, starting } = run.state;
  const busy = starting || (job !== undefined && isRunning(job));
  // Its end is in the journal by now.
  const ended = job && !isRunning(job) ? job.id : undefined;
  const seen = useRef(ended);
  useEffect(() => {
    if (ended !== undefined && ended !== seen.current) {
      onEnd();
    }
    seen.current = ended;
  }, [ended]);
  const off = busy || blocked !== undefined;
  return (
    <section class="maintenance-job" aria-labelledby={id}>
      <h2 id={id} class="settings-title">{title}</h2>
      <dl class="facts maintenance-about">
        <Fact name="What it does" value={does} />
        <Fact name="How long" value={takes} />
        <Fact name="If something is wrong" value={wrong} />
      </dl>
      {children}
      {!hidden && (
        // Not disabled, since that would take the focus away.
        <p class="maintenance-start">
          <button class="button is-main" aria-disabled={off} onClick={() => !off && run.begin(path, {})}>{busy ? "Running…" : button}</button>
          {blocked && <span class="quiet">{blocked}</span>}
        </p>
      )}
      <JobPanel app={app} run={run}>{({ answer }) => answer && <p class="job-text"><bdi>{answer.text.trim()}</bdi></p>}</JobPanel>
      {data && !data.last_error && <Last name={lastName} action={action} entry={data.last[action]} note={note} />}
    </section>
  );
}

function Last({ name, action, entry, note }: { name: string; action: string; entry: Entry | undefined; note: string | undefined }) {
  const end = entry && endOf(entry);
  return (
    <div class="maintenance-last">
      {entry ? (
        <p class="job-text">
          {name}: <strong class={classes(end === "Failed" && "error")}>{end}</strong>, {when(entry.time)}, by <bdi>{entry.by}</bdi>
          {" · "}<a class="link" href={addressOf("/journal", {}, { action })}>All in the journal</a>
        </p>
      ) : <p class="job-text quiet">Nobody has started this yet, as far as the journal goes back.</p>}
      {entry && (entry.error ?? entry.details) !== "" && <p class={classes("job-text", end === "Failed" && "error")}><bdi>{entry.error ?? entry.details}</bdi></p>}
      {note && <p class="job-text quiet">{note}</p>}
    </div>
  );
}

function File({ file }: { file: HeaderFile }) {
  const { enabled, rows, rebuild, behind_articles: behind, oldest_arrived: oldest, newest_arrived: newest } = file;
  const toSetting = (text: string) => <a class="link" href={addressOf("/settings", {}, { open: "search.enabled" })}>{text}</a>;
  if (!enabled) {
    return <p>Search is off, so there is no header file. When it is switched on, gonn makes the file from the stored articles, beside its other work. {toSetting("Switch search on…")}</p>;
  }
  return (
    <>
      <h3 class="maintenance-title">The file now</h3>
      <dl class="facts">
        <Fact name="State" value={stateText(file)} />
        <Fact name="Articles in it" value={count(rows)} />
        <Fact name="Size" value={valueText(file.size_bytes, "bytes")} />
        {oldest && newest && <Fact name="They arrived" value={`From ${when(oldest)} to ${when(newest)}`} />}
        <Fact name="Not in it yet" value={behind === null ? "unknown" : behind === 1 ? "1 article" : `${count(behind)} articles`} />
        <Fact name="Parts that cannot be read" value={count(file.damaged_blocks + file.missing_segments)} />
        {file.unreadable_articles > 0 && <Fact name="Left out" value={`${count(file.unreadable_articles)} articles that the disk failed to read`} />}
        {rebuild && <Fact name="New file" value={`${count(rebuild.rows)} articles are in it, and ${count(rebuild.behind_articles)} are left to look at. Begun ${when(rebuild.started)}`} />}
      </dl>
      <p>Switching search off deletes the header file with its {count(rows)} rows. The articles stay, and gonn makes the file again when search is switched on. {toSetting("Switch search off…")}</p>
    </>
  );
}
