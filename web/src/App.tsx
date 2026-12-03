import { useDemoSocket } from "./live/useDemoSocket";
import { useHashRoute, type Page } from "./lib/useHashRoute";
import { Sidebar } from "./shell/Sidebar";
import { TopBar } from "./shell/TopBar";
import { LiveOps } from "./pages/LiveOps";
import { Developers } from "./pages/Developers";
import { SystemPage } from "./pages/SystemPage";

const TITLES: Record<Page, { title: string; subtitle: string }> = {
  live: { title: "Live operations", subtitle: "Riders, jobs and assignments across the city, live" },
  developers: { title: "Developers", subtitle: "Connect a rider app and a platform backend" },
  system: { title: "System", subtitle: "Health of every component and the guarantees the pipeline gives" },
};

export function App() {
  const live = useDemoSocket();
  const page = useHashRoute();
  const t = TITLES[page];

  return (
    <div className="flex h-full bg-[#0a0a0a] text-neutral-200 antialiased">
      <Sidebar page={page} />
      <div className="flex min-w-0 flex-1 flex-col">
        <TopBar title={t.title} subtitle={t.subtitle} status={live.status} lastHeartbeat={live.lastHeartbeat} />
        {page === "live" && <LiveOps riders={live.riders} stats={live.stats} jobs={live.jobs} cluster={live.cluster} />}
        {page === "developers" && <Developers />}
        {page === "system" && <SystemPage stats={live.stats} />}
      </div>
    </div>
  );
}
