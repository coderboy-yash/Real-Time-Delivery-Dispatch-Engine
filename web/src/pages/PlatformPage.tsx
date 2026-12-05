import { useEffect, useState } from "react";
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

        <ConditionsPanel />

        <div className="grid gap-4 lg:grid-cols-2">
          <ClusterPanel cluster={props.cluster} />
          <SimulatorPanel sim={s?.simulator ?? null} />
        </div>
      </div>
    </div>
  );
}

type Mode = "normal" | "rain" | "heavy_rain";
const MODES: { mode: Mode; label: string; factor: string; note: string }[] = [
  { mode: "normal", label: "Normal", factor: "×1.0", note: "Map road times as they are" },
  { mode: "rain", label: "Rain", factor: "×1.3", note: "Slower roads; riders free up later" },
  { mode: "heavy_rain", label: "Heavy rain / jams", factor: "×1.6", note: "Much slower; expect many busy riders" },
];

/** City delivery conditions. Our road data (OpenStreetMap) knows nothing about
 *  weather or traffic, so the operator says when it rains: every estimate —
 *  offers, quotes, customer ETAs, late alerts, time limits — is stretched. */
function ConditionsPanel() {
  const [mode, setMode] = useState<Mode | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    fetch("/api/conditions")
      .then((r) => r.json())
      .then((c) => setMode(c.mode))
      .catch(() => setError("Could not read conditions"));
  }, []);
  const set = async (m: Mode) => {
    setBusy(true);
    setError(null);
    try {
      const r = await fetch("/api/conditions", { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ mode: m }) });
      if (!r.ok) throw new Error(await r.text());
      setMode((await r.json()).mode);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Panel title="Delivery conditions" action={<span className="text-[11px] text-neutral-500">applies to every client within ~5 s</span>}>
      <div className="grid gap-2 md:grid-cols-3">
        {MODES.map((m) => (
          <button
            key={m.mode}
            disabled={busy}
            onClick={() => set(m.mode)}
            className={`rounded border px-3 py-2 text-left ${mode === m.mode ? "border-sky-400/60 bg-sky-500/10" : "border-white/10 hover:bg-white/4"}`}
          >
            <div className="flex items-center justify-between text-[13px] text-neutral-100">
              {m.label} <span className="font-mono text-[12px] text-neutral-400">{m.factor}</span>
            </div>
            <div className="mt-0.5 text-[12px] text-neutral-500">{m.note}</div>
          </button>
        ))}
      </div>
      <p className="mt-2 text-[12px] text-neutral-500">
        Stretches pickup ETAs in offers, delivery-time quotes, customers' ETAs, late alerts and how long an order may look
        for a rider. Customers see a rain notice on the tracking page.
      </p>
      {error && <p className="mt-1 text-[12px] text-amber-300">{error}</p>}
    </Panel>
  );
}
