import type { Site } from "../logic/api";
import type { PageProps } from "../logic/pages";
import { duration } from "../logic/time";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";

export function Overview({ app }: PageProps) {
  const { data: site, error, reload } = useLoaded<Site>(app, "/site", { every: 10_000 });
  return (
    <>
      <Problem error={error} onRetry={() => void reload()} />
      {site ? (
        <dl class="facts">
          <Fact name="Site" value={site.name} />
          <Fact name="Version" value={site.version} />
          <Fact name="Uptime" value={duration(site.uptime_seconds)} />
          <Fact name="NNTP with implicit TLS" value={site.listeners.nntp_implicit_tls || "off"} />
          <Fact name="NNTP with STARTTLS" value={site.listeners.nntp_starttls || "off"} />
          <Fact name="Web" value={site.listeners.management_https || "off"} />
          <Fact name="Metrics over HTTP" value={site.listeners.metrics_http || "off"} />
        </dl>
      ) : error === undefined && <p class="quiet">Loading…</p>}
    </>
  );
}

function Fact({ name, value }: { name: string; value: string }) {
  return (
    <div class="fact">
      <dt class="fact-name">{name}</dt>
      <dd class="fact-value"><bdi>{value}</bdi></dd>
    </div>
  );
}
