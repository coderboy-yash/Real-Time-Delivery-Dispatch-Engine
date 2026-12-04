import { useDemoSocket } from "./live/useDemoSocket";
import { useHashRoute, type Page } from "./lib/useHashRoute";
import { Sidebar } from "./shell/Sidebar";
import { TopBar } from "./shell/TopBar";
import { LiveOps } from "./pages/LiveOps";
import { SystemPage } from "./pages/SystemPage";
import { PartnerConsole } from "./pages/PartnerConsole";
import { Docs } from "./pages/Docs";

const TITLES: Record<Page, { title: string; subtitle: string }> = {
  live: { title: "Live operations", subtitle: "Riders, jobs and assignments across the city, live" },
  system: { title: "System", subtitle: "Health of every component and the guarantees the pipeline gives" },
  partner: { title: "Partner Console", subtitle: "Register your app; manage keys, agents and pickup sites; see your jobs" },
  docs: { title: "Docs", subtitle: "Integrate Dispatch Engine into your delivery platform" },
};

export function App() {
  const live = useDemoSocket();
  const route = useHashRoute();
  const t = TITLES[route.page];

  return (
    <div className="flex h-full bg-[#0a0a0a] text-neutral-200 antialiased">
      <Sidebar page={route.page} />
      <div className="flex min-w-0 flex-1 flex-col">
        <TopBar title={t.title} subtitle={t.subtitle} status={live.status} lastHeartbeat={live.lastHeartbeat} />
        {route.page === "live" && <LiveOps riders={live.riders} stats={live.stats} jobs={live.jobs} cluster={live.cluster} />}
        {route.page === "system" && <SystemPage stats={live.stats} />}
        {route.page === "partner" && <PartnerConsole tab={route.sub} />}
        {route.page === "docs" && <Docs section={route.sub} />}
      </div>
    </div>
  );
}
