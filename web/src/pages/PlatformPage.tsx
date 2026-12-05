import type { ClusterView, Stats } from "../live/messages";
import { num } from "../lib/format";
import { ClusterEvents, ClusterPanel } from "../panels/ClusterPanel";
import { SimulatorPanel } from "../panels/SimulatorPanel";
import { Kpi, Panel, StatusDot } from "../ui/Panel";

/** The engine's own health: infrastructure, throughput and the dispatch
 *  cluster. Nothing here is about any one client — see Clients for that. */
export function PlatformPage(props: { stats: Stats | null; cluster: ClusterView | null }) {
  const s = props.stats;
  const js = s?.jobs;
  const components = s?.components ?? [];
  const healthy = components.filter((c) => c.ok).length;
  const lag = s?.consumerLag ?? null;

  return (
    <div className="flex-1 overflow-y-auto">
      <div className="mx-auto max-w-6xl space-y-4 px-6 py-6">
        <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
          <Kpi
            label="Components healthy"
            value={components.length ? `${healthy}/${components.length}` : "—"}
            tone={components.length && healthy < components.length ? "warn" : "normal"}
          />
          <Kpi label="Riders online" value={num(s?.ridersOnline)} hint="All clients together" />
          <Kpi label="GPS updates" value={num(s?.updatesPerSec)} unit="/ s" hint="Rider positions entering Kafka" />
          <Kpi
            label="Pipeline lag"
            value={num(lag)}
            unit="events"
            tone={lag != null && lag > 5000 ? "warn" : "normal"}
            hint="Positions in Kafka not yet in the live index"
          />
          <Kpi label="Jobs created" value={num(js?.createdLastMin)} unit="/ min" />
          <Kpi label="Jobs open" value={num(js?.open)} hint="Searching for a rider or on the way" />
          <Kpi label="Time to assign" value={js?.avgAssignSeconds == null ? "—" : js.avgAssignSeconds.toFixed(1)} unit="s avg" />
          <Kpi
            label="Offers accepted"
            value={js?.acceptanceRate == null ? "—" : `${Math.round(js.acceptanceRate * 100)}%`}
            hint="Share of offers riders accepted"
          />
        </div>

        <div className="grid gap-4 lg:grid-cols-[1.4fr_1fr]">
          <Panel title="Infrastructure" action={<span className="text-[11px] text-neutral-500">checked every second</span>}>
            <table className="w-full text-left text-[13px]">
              <thead className="text-[11px] text-neutral-500">
                <tr className="border-b border-white/6">
                  <th className="py-1.5 font-normal">Component</th>
                  <th className="py-1.5 font-normal">Used for</th>
                  <th className="py-1.5 font-normal">Status</th>
                  <th className="py-1.5 text-right font-normal">Check</th>
                </tr>
              </thead>
              <tbody>
                {components.map((c) => (
                  <tr key={c.name} className="border-b border-white/4">
                    <td className="py-2 text-neutral-100">{c.name}</td>
                    <td className="py-2 text-neutral-400">{c.role}</td>
                    <td className="py-2">
                      <span className="flex items-center gap-2" title={c.error}>
                        <StatusDot ok={c.ok} />
                        <span className={c.ok ? "text-green-400" : "text-red-400"}>{c.ok ? "Healthy" : (c.error ?? "Down")}</span>
                      </span>
                    </td>
                    <td className="py-2 text-right font-mono text-[12px] tabular-nums text-neutral-500">{c.latencyMs} ms</td>
                  </tr>
                ))}
                {!components.length && (
                  <tr>
                    <td colSpan={4} className="py-3 text-neutral-500">
                      Waiting for the first health report…
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </Panel>
          <ClusterEvents cluster={props.cluster} />
        </div>

        <div className="grid gap-4 lg:grid-cols-2">
          <ClusterPanel cluster={props.cluster} />
          <SimulatorPanel sim={s?.simulator ?? null} />
        </div>
      </div>
    </div>
  );
}
