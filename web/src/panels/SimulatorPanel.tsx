import { useState } from "react";
import type { SimStatus } from "../live/messages";
import { num } from "../lib/format";
import { Badge, Panel } from "../ui/Panel";

// Up to 1,000 riders: everything runs on one laptop, so the fleet grows
// in small steps to keep CPU use reasonable.
const PRESETS = [0, 100, 200, 400, 600, 800, 1_000];

/** Sandbox fleet: simulated riders that connect through the real Rider
 *  Stream API, exactly like a platform's rider apps would. */
export function SimulatorPanel(props: { sim: SimStatus | null }) {
  const [seed, setSeed] = useState(1);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const setRiders = async (count: number) => {
    setBusy(true);
    setError(null);
    try {
      const resp = await fetch("/api/simulator", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ count, seed }),
      });
      if (!resp.ok) setError((await resp.text()) || `HTTP ${resp.status}`);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  };

  const sim = props.sim;
  return (
    <Panel
      title="Sandbox fleet"
      action={sim ? <Badge tone="live">Running</Badge> : <Badge tone="down">Offline</Badge>}
    >
      <p className="mb-3 text-[12px] leading-relaxed text-neutral-400">
        Simulated riders driving real Bengaluru roads, connected through the Rider Stream API like real rider apps.
        They accept ~85% of offers, decline ~10% and ignore the rest.
      </p>

      <div className="mb-1 flex items-baseline justify-between text-[11px] text-neutral-500">
        <span>Fleet size</span>
        {sim && (
          <span className="font-mono tabular-nums text-neutral-300">
            {num(sim.running)} / {num(sim.target)}
          </span>
        )}
      </div>
      <div className="mb-3 grid grid-cols-7 overflow-hidden rounded border border-white/10">
        {PRESETS.map((n) => (
          <button
            key={n}
            disabled={busy || !sim}
            onClick={() => setRiders(n)}
            className={`border-r border-white/10 py-1.5 font-mono text-[11px] tabular-nums last:border-r-0 disabled:opacity-40 ${
              sim?.target === n ? "bg-red-500/20 text-red-300" : "text-neutral-300 hover:bg-white/[0.05]"
            }`}
          >
            {n >= 1000 ? `${n / 1000}k` : n}
          </button>
        ))}
      </div>

      <label className="flex items-center justify-between text-[12px] text-neutral-400">
        <span title="Same seed = same riders and routes. Changing it restarts the fleet.">Random seed</span>
        <input
          type="number"
          min={1}
          value={seed}
          onChange={(e) => setSeed(Math.max(1, Number(e.target.value) || 1))}
          className="w-20 rounded border border-white/10 bg-transparent px-1.5 py-0.5 text-right font-mono text-neutral-200 tabular-nums outline-none focus:border-red-400/50"
        />
      </label>

      {sim && (
        <dl className="mt-3 grid grid-cols-2 gap-y-1 border-t border-white/[0.06] pt-2 text-[11px]">
          <dt className="text-neutral-500">Positions sent</dt>
          <dd className="text-right font-mono tabular-nums text-neutral-300">{num(sim.sent)}</dd>
          <dt className="text-neutral-500">Simulation speed</dt>
          <dd className="text-right font-mono tabular-nums text-neutral-300">{sim.speed}× real time</dd>
          <dt className="text-neutral-500">Reconnects</dt>
          <dd className="text-right font-mono tabular-nums text-neutral-300">{num(sim.reconnects)}</dd>
        </dl>
      )}
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
    </Panel>
  );
}
