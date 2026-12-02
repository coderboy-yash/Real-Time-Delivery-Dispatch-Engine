import { CityMap } from "../map/CityMap";
import { SimulatorPanel } from "../panels/SimulatorPanel";
import type { RidersSnapshot, Stats } from "../live/messages";
import { num } from "../lib/format";
import { Kpi, Panel } from "../ui/Panel";

export function LiveOps(props: { riders: RidersSnapshot | null; stats: Stats | null }) {
  const s = props.stats;
  const lagHigh = s?.consumerLag != null && s.consumerLag > 5_000;

  return (
    <div className="flex min-h-0 flex-1">
      <div className="relative min-w-0 flex-1">
        <CityMap riders={props.riders} />
      </div>

      <aside className="flex w-80 shrink-0 flex-col gap-3 overflow-y-auto border-l border-white/[0.08] bg-[#0a0a0a] p-3">
        <div className="grid grid-cols-2 gap-2">
          <Kpi label="Riders online" value={num(s?.ridersOnline)} />
          <Kpi label="Location events" value={num(s?.updatesPerSec)} unit="/ s" />
          <Kpi
            label="Pipeline lag"
            value={num(s?.consumerLag)}
            unit="events"
            tone={lagHigh ? "warn" : "normal"}
            hint="Events accepted by the Rider Stream API but not yet in the live index. Near zero means real time."
          />
          <Kpi
            label="Active zones"
            value={num(s?.regions)}
            hint="Hexagonal zones (~36 km² each) that currently have riders. Zones are the unit of dispatch ownership."
          />
        </div>

        <SimulatorPanel sim={s?.simulator ?? null} />

        <Panel title="Legend">
          <ul className="space-y-1.5 text-[12px] text-neutral-300">
            <li className="flex items-center gap-2">
              <span className="h-2 w-2 rounded-full bg-red-500" /> Available rider
            </li>
            <li className="flex items-center gap-2 text-neutral-500">
              <span className="h-2 w-2 rounded-full bg-amber-300/60" /> Offered a job
              <span className="ml-auto text-[10px]">next release</span>
            </li>
            <li className="flex items-center gap-2 text-neutral-500">
              <span className="h-2 w-2 rounded-full bg-white/70" /> On a job
              <span className="ml-auto text-[10px]">next release</span>
            </li>
          </ul>
        </Panel>
      </aside>
    </div>
  );
}
