import { useMemo } from "preact/hooks";
import { valueText } from "../../../shared/charts/chart";
import { highestOf, namesOf, valuesOf } from "../logic/history";
import type { PageProps } from "../logic/pages";
import { buffersPlan, storagePlans, syncsOf } from "../logic/plans";
import type { Stats } from "../logic/stats";
import { sizeText } from "../logic/storage";
import { Charts, PastView, Periods, refresh, useHistory, type Past } from "../views/charts";
import { Fact } from "../views/fact";
import { useLoaded } from "../views/load";
import { Problem } from "../views/problem";
import { Table } from "../views/table";
import { StorageLayout } from "./storage-layout";

export function StoragePage({ app }: PageProps) {
  const { data: stats, error, reload } = useLoaded<Stats>(app, "/stats", { every: refresh });
  const full = app.state.session?.access === "full";
  return (
    <>
      {full && <StorageLayout app={app} />}
      {full && <h2 class="storage-title">Over time</h2>}
      <Periods app={app} />
      <Problem error={error} onRetry={() => void reload()} />
      {stats && <Storage app={app} stats={stats} />}
    </>
  );
}

function Storage({ app, stats }: { app: PageProps["app"]; stats: Stats }) {
  const names = stats.spools.map(({ name }) => name);
  const past = useHistory(app, [...namesOf(storagePlans), ...names.map(syncsOf)]);
  const { data } = past;
  const plans = useMemo(() => [...storagePlans, buffersPlan(names, data)], [names.join("\n"), data]);
  const size = stats.article_store.size_bytes;
  return (
    <PastView past={past}>
      <Charts plans={plans} past={past} />
      <dl class="facts metrics-facts">
        <Fact name="Article store" value={size === null ? "unknown" : sizeText(size)} />
        <Fact name="Buffers" value={String(names.length)} />
      </dl>
      {names.length > 5 && <Buffers names={names} past={past} />}
    </PastView>
  );
}

/** All buffers, since the chart has only some of them. */
function Buffers({ names, past: { data } }: { names: readonly string[]; past: Past }) {
  const rows = names.map((name) => {
    const values = valuesOf(data, [syncsOf(name)]);
    return { name, slowest: values.length > 0 ? highestOf(values) : null };
  });
  return (
    <Table label="Syncs of all buffers" rows={rows} rowId={({ name }) => name} empty="There are no buffers." columns={[
      { title: "Buffer", text: ({ name }) => name },
      { title: "Slowest syncs in this time", number: true, text: ({ slowest }) => (slowest === null ? "–" : valueText(slowest, "seconds")) },
    ]} />
  );
}
