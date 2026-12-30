// The pages that have nothing but charts.

import type { PageProps } from "../logic/pages";
import { feedPlans, readerPlans, searchPlans } from "../logic/plans";
import type { Stats } from "../logic/stats";
import { PlannedPage, refresh } from "../views/charts";
import { useLoaded } from "../views/load";

export function FeedPage({ app }: PageProps) {
  const { data: stats } = useLoaded<Stats>(app, "/stats", { every: refresh });
  const { state, reason } = stats?.admission ?? { state: "running", reason: "" };
  return (
    <PlannedPage app={app} plans={feedPlans}>
      {state !== "running" && (
        <p class="notice notice-text">gonn takes no articles at the moment: <bdi>{reason || state}</bdi></p>
      )}
    </PlannedPage>
  );
}

export function ReadersPage({ app }: PageProps) {
  return <PlannedPage app={app} plans={readerPlans} />;
}

export function SearchesPage({ app }: PageProps) {
  return <PlannedPage app={app} plans={searchPlans} />;
}
