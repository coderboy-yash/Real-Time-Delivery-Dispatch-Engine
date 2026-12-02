import type { Stats } from "../live/messages";
import { num } from "../lib/format";
import { Kpi, Panel, StatusDot } from "../ui/Panel";

const GUARANTEES = [
  ["Ordered per rider", "Kafka key = rider ID, so one rider's updates stay in order even across zones."],
  ["Newest wins", "A late or duplicate update never overwrites a newer position (device time compared atomically)."],
  ["No data loss on crash", "Offsets are committed only after the live index has the data (at-least-once)."],
  ["Atomic zone moves", "A rider is never listed in two zones: the move is one Valkey script."],
  ["Bounded memory", "Full producer buffer slows the rider stream (backpressure); slow browsers get only the latest snapshot."],
  ["Offline detection", "Riders silent for 30 s are removed, judged by server time, not phone clocks."],
] as const;

export function SystemPage(props: { stats: Stats | null }) {
  const s = props.stats;
  const components = s?.components ?? [];
  const healthy = components.filter((c) => c.ok).length;

  return (
    <div className="flex-1 overflow-y-auto">
      <div className="mx-auto max-w-5xl space-y-4 px-6 py-6">
        <div className="grid grid-cols-4 gap-2">
          <Kpi label="Components healthy" value={components.length ? `${healthy}/${components.length}` : "—"} />
          <Kpi label="Location events" value={num(s?.updatesPerSec)} unit="/ s" />
          <Kpi label="Pipeline lag" value={num(s?.consumerLag)} unit="events" />
          <Kpi label="Riders online" value={num(s?.ridersOnline)} />
        </div>

        <Panel title="Components" action={<span className="text-[11px] text-neutral-500">checked every second</span>}>
          <table className="w-full text-left text-[13px]">
            <thead className="text-[11px] text-neutral-500">
              <tr className="border-b border-white/[0.06]">
                <th className="py-1.5 font-normal">Component</th>
                <th className="py-1.5 font-normal">Role</th>
                <th className="py-1.5 font-normal">Status</th>
                <th className="py-1.5 text-right font-normal">Check</th>
              </tr>
            </thead>
            <tbody>
              {components.map((c) => (
                <tr key={c.name} className="border-b border-white/[0.04]">
                  <td className="py-2 text-neutral-100">{c.name}</td>
                  <td className="py-2 text-neutral-400">{c.role}</td>
                  <td className="py-2">
                    <span className="flex items-center gap-2">
                      <StatusDot ok={c.ok} />
                      <span className={c.ok ? "text-green-400" : "text-red-400"} title={c.error}>
                        {c.ok ? "Healthy" : "Unreachable"}
                      </span>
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

        <div className="grid grid-cols-2 gap-4">
          <Panel title="Location pipeline">
            <pre className="font-mono text-[12px] leading-relaxed text-neutral-300">
              {`rider app ─gRPC stream─► gateway
                          │  validate · rate limit
                          ▼
            Kafka  rider-locations
            12 partitions · key = rider_id · 1 h retention
                          │
                          ▼
            location service  (consumer group "location")
            coalesce · parallel shards · commit after write
                          │
                          ▼
            Valkey  live index per zone (GEO)`}
            </pre>
          </Panel>

          <Panel title="Guarantees">
            <dl className="space-y-2 text-[12px]">
              {GUARANTEES.map(([title, body]) => (
                <div key={title}>
                  <dt className="text-neutral-200">{title}</dt>
                  <dd className="text-neutral-400">{body}</dd>
                </div>
              ))}
            </dl>
          </Panel>
        </div>
      </div>
    </div>
  );
}
