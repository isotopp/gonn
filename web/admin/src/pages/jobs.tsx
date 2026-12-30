import { useApp } from "../../../shared/views/use";
import { jobKey } from "../logic/jobs";
import type { PageProps } from "../logic/pages";
import { tryOf } from "../logic/spam-try";
import { JobView } from "../views/jobs";
import { Problem } from "../views/problem";
import { TriedRule } from "./spam-try";

/** The jobs of all accounts. The frame keeps the list fresh. */
export function JobsPage({ app }: PageProps) {
  const { jobs, error } = useApp(app.jobs);
  return (
    <>
      <Problem error={error} onRetry={() => void app.jobs.reload()} />
      <p class="quiet">What takes long runs here in the background, also after you close this page. A finished job stays for an hour, or until gonn is stopped.</p>
      {jobs === undefined ? error === undefined && <p class="quiet">Loading…</p>
        : jobs.length === 0 ? <p>No job is running, and none has ended in the last hour.</p> : (
          <ul class="job-list">
            {jobs.map((job) => <li key={jobKey(job)}><JobView app={app} job={job}>{tryOf(job) && <TriedRule job={job} />}</JobView></li>)}
          </ul>
        )}
    </>
  );
}
