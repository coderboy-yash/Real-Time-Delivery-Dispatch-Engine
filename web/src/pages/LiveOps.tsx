import { useState } from "react";
import { CityMap, type Draft } from "../map/CityMap";
import { SimulatorPanel } from "../panels/SimulatorPanel";
import { JobsPanel, useJobDetail } from "../panels/JobsPanel";
import { JobDetail } from "../panels/JobDetail";
import type { ClusterView, Job, Point, RidersSnapshot, Stats } from "../live/messages";
import { ClusterEvents, ClusterPanel } from "../panels/ClusterPanel";
import { num } from "../lib/format";
import { Kpi, Panel } from "../ui/Panel";

export function LiveOps(props: {
  riders: RidersSnapshot | null;
  stats: Stats | null;
  jobs: Job[];
  cluster: ClusterView | null;
}) {
  const s = props.stats;
  const js = s?.jobs;
  const [draft, setDraft] = useState<Draft | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [showZones, setShowZones] = useState(true);
  const detail = useJobDetail(selected);

  const onMapClick = (p: Point) => {
    if (!draft) return;
    if (!draft.pickup) setDraft({ pickup: p, drop: null });
    else setDraft({ ...draft, drop: p });
  };

  const counts = { a: 0, o: 0, j: 0 };
  for (const st of props.riders?.states ?? []) counts[st] += 1;

  return (
    <div className="flex min-h-0 flex-1">
      <div className="relative min-w-0 flex-1">
        <CityMap
          riders={props.riders}
          jobs={props.jobs}
          selectedJobId={selected}
          draft={draft}
          onMapClick={onMapClick}
          onSelectJob={setSelected}
          zones={props.cluster?.zones ?? null}
          showZones={showZones}
        />
        <button
          onClick={() => setShowZones((v) => !v)}
          className={`absolute left-3 top-3 rounded border px-2.5 py-1 text-[12px] backdrop-blur ${
            showZones ? "border-red-500/50 bg-black/80 text-neutral-100" : "border-white/15 bg-black/60 text-neutral-400"
          }`}
          title="Show which dispatch instance owns each zone of the city"
        >
          {showZones ? "Zones: on" : "Zones: off"}
        </button>
        {draft && (
          <div className="pointer-events-none absolute left-1/2 top-3 -translate-x-1/2 rounded border border-red-500/50 bg-black/85 px-3 py-1.5 text-[12px] text-neutral-100">
            {!draft.pickup
              ? "Click the map to set the PICKUP (start point)"
              : !draft.drop
                ? "Now click the map to set the DROP (end point)"
                : "Press Dispatch to find a rider"}
          </div>
        )}
      </div>

      <aside className="flex w-85 shrink-0 flex-col gap-3 overflow-y-auto border-l border-white/8 bg-[#0a0a0a] p-3">
        <div className="grid grid-cols-3 gap-2">
          <Kpi label="Available" value={num(counts.a)} hint="Online riders free to take a job." />
          <Kpi label="Offered" value={num(counts.o)} hint="Riders deciding on an offer right now (15 s to answer)." />
          <Kpi label="On a job" value={num(counts.j)} hint="Riders driving to a pickup or a drop." />
        </div>
        <div className="grid grid-cols-2 gap-2">
          <Kpi label="Jobs / min" value={num(js?.createdLastMin)} />
          <Kpi
            label="Time to assign"
            value={js?.avgAssignSeconds != null ? js.avgAssignSeconds.toFixed(1) : "—"}
            unit="s avg"
            hint="Job created → a rider accepted it. Last 10 minutes."
          />
          <Kpi
            label="Acceptance"
            value={js?.acceptanceRate != null ? `${Math.round(js.acceptanceRate * 100)}%` : "—"}
            hint="Offers accepted, out of offers answered or expired. Last 10 minutes."
          />
          <Kpi
            label="Pickup ETA"
            value={js?.avgPickupEtaS != null ? (js.avgPickupEtaS / 60).toFixed(1) : "—"}
            unit="min avg"
            hint="Assigned rider's road travel time to the pickup (Valhalla). Last 10 minutes."
          />
        </div>

        {selected && <JobDetail job={detail} onClose={() => setSelected(null)} />}

        <JobsPanel
          jobs={props.jobs}
          sim={s?.simulator ?? null}
          draft={draft}
          setDraft={setDraft}
          selectedJobId={selected}
          onSelect={setSelected}
        />

        <ClusterPanel cluster={props.cluster} />
        <ClusterEvents cluster={props.cluster} />

        <SimulatorPanel sim={s?.simulator ?? null} />

        <div className="grid grid-cols-2 gap-2">
          <Kpi label="Location events" value={num(s?.updatesPerSec)} unit="/ s" />
          <Kpi
            label="Pipeline lag"
            value={num(s?.consumerLag)}
            unit="events"
            hint="Events accepted by the Rider Stream API but not yet in the live index. Near zero means real time."
          />
        </div>

        <Panel title="Legend">
          <ul className="space-y-1.5 text-[12px] text-neutral-300">
            <li className="flex items-center gap-2">
              <span className="h-2.5 w-2.5 rounded-full bg-red-500" /> Available rider
            </li>
            <li className="flex items-center gap-2">
              <span className="h-2.5 w-2.5 rounded-full bg-amber-400" /> Offered a job (deciding)
            </li>
            <li className="flex items-center gap-2">
              <span className="h-2.5 w-2.5 rounded-full bg-neutral-50" /> On a job
            </li>
            <li className="flex items-center gap-2">
              <span className="h-3 w-3 rounded-full border-2 border-red-500 bg-neutral-50" /> Pickup (start)
            </li>
            <li className="flex items-center gap-2">
              <span className="h-3 w-3 rounded-full border-2 border-neutral-50 bg-black" /> Drop (end)
            </li>
            <li className="flex items-center gap-2">
              <span className="w-4 border-t-2 border-dashed border-amber-400" /> Rider heading to pickup / drop
            </li>
          </ul>
        </Panel>
      </aside>
    </div>
  );
}
