import { useDemoSocket } from "./live/useDemoSocket";
import { useHashRoute, type Page } from "./lib/useHashRoute";
import { Sidebar } from "./shell/Sidebar";
import { TopBar } from "./shell/TopBar";
import { PlatformPage } from "./pages/PlatformPage";
import { ClientsPage } from "./pages/ClientsPage";
import { PartnerConsole } from "./pages/PartnerConsole";
import { Docs } from "./pages/Docs";

const TITLES: Record<Page, { title: string; subtitle: string }> = {
  platform: { title: "Platform", subtitle: "The engine's own health: infrastructure, throughput, dispatch cluster" },
  clients: { title: "Clients", subtitle: "Platforms using the engine: their keys, riders and jobs" },
  partner: { title: "Partner Console", subtitle: "A platform signs up, gets its API keys and manages its drivers" },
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
        {route.page === "platform" && <PlatformPage stats={live.stats} cluster={live.cluster} />}
        {route.page === "clients" && <ClientsPage selected={route.sub} />}
        {route.page === "partner" && <PartnerConsole tab={route.sub} />}
        {route.page === "docs" && <Docs section={route.sub} />}
      </div>
    </div>
  );
}
