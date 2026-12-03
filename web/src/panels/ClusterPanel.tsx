import { useState } from "react";
import type { ClusterView, DispatchInstance } from "../live/messages";
import { instanceColor } from "../lib/instanceColors";
import { Panel } from "../ui/Panel";

const STATUS: Record<DispatchInstance["status"], string> = {
  running: "text-green-400 border-green-500/30",
  paused: "text-amber-300 border-amber-300/40",
  down: "text-red-400 border-red-500/40",
};

/** The dispatch cluster: who owns which zones, and the failure demos. */
export function ClusterPanel(props: { cluster: ClusterView | null }) {
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const act = async (id: string, action: "kill" | "pause" | "resume") => {
    setBusy(id + action);
    setError(null);
    try {
      const resp = await fetch(`/api/dispatch/${id}/${action}`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      });
      if (!resp.ok) setError((await resp.text()).trim());
    } finally {
      setBusy(null);
    }
  };

  const instances = props.cluster?.instances ?? [];
  return (
    <Panel title="Dispatch cluster" action={<span className="text-[11px] text-neutral-500">zones split by owner</span>}>
      <p className="mb-2 text-[12px] leading-relaxed text-neutral-400">
        Each instance owns some zones of the city. Kill one: within ~10 s the others take its zones. Pause one past
        10 s, then resume it: its stale writes are refused (fencing).
      </p>
      <div className="space-y-1.5">
        {instances.map((i) => (
          <div key={i.id} className="rounded border border-white/8 bg-black/30 p-2">
            <div className="flex items-center gap-2">
              <span className="h-2.5 w-2.5 rounded-sm" style={{ background: instanceColor(i.id) }} />
              <span className="font-mono text-[12px] text-neutral-100">{i.id}</span>
              <span className={`rounded border px-1.5 py-px text-[10px] font-medium ${STATUS[i.status]}`}>{i.status}</span>
              <span className="ml-auto font-mono text-[11px] text-neutral-500">pid {i.pid}</span>
            </div>
            <div className="mt-1 flex items-center justify-between font-mono text-[11px] text-neutral-400">
              <span title="job-events partitions owned (each = several zones)">
                {i.status === "down" ? "—" : `partitions ${(i.partitions ?? []).join(" ")}`}
              </span>
              <span title="Highest fencing epoch held">
                {i.epochs && Object.keys(i.epochs).length ? `epoch ≤ ${Math.max(...Object.values(i.epochs))}` : ""}
              </span>
            </div>
            <div className="mt-1.5 grid grid-cols-2 gap-1.5">
              <button
                disabled={i.status === "down" || busy !== null}
                onClick={() => act(i.id, "kill")}
                className="rounded border border-red-500/40 py-1 text-[11px] text-red-300 enabled:hover:bg-red-500/10 disabled:opacity-30"
              >
                Kill
              </button>
              {i.status === "paused" ? (
                <button
                  disabled={busy !== null}
                  onClick={() => act(i.id, "resume")}
                  className="rounded border border-green-500/40 py-1 text-[11px] text-green-300 hover:bg-green-500/10"
                >
                  Resume
                </button>
              ) : (
                <button
                  disabled={i.status === "down" || busy !== null}
                  onClick={() => act(i.id, "pause")}
                  className="rounded border border-amber-300/40 py-1 text-[11px] text-amber-200 enabled:hover:bg-amber-300/10 disabled:opacity-30"
                >
                  Pause
                </button>
              )}
            </div>
          </div>
        ))}
        {instances.length === 0 && <p className="text-[12px] text-neutral-500">No dispatch instances registered.</p>}
      </div>
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
    </Panel>
  );
}

/** The cluster's event feed: takeovers, lost partitions, refused writes. */
export function ClusterEvents(props: { cluster: ClusterView | null }) {
  const events = (props.cluster?.events ?? []).filter((e) => e.kind !== "assigned_job").slice(0, 14);
  return (
    <Panel title="Cluster events">
      <ol className="space-y-1.5">
        {events.map((e, i) => (
          <li key={i} className="text-[11.5px] leading-snug">
            <div className="flex items-center gap-1.5">
              <span className="font-mono text-[10px] text-neutral-500">
                {new Date(e.at).toLocaleTimeString("en-IN", { hour12: false })}
              </span>
              <span className="h-2 w-2 rounded-sm" style={{ background: instanceColor(e.instance) }} />
              <span className="font-mono text-[10px] text-neutral-400">{e.instance}</span>
              <span className={`ml-auto text-[10px] uppercase tracking-wide ${e.kind === "fenced" ? "font-semibold text-red-400" : e.kind === "lost" ? "text-amber-300" : "text-neutral-500"}`}>
                {e.kind}
              </span>
            </div>
            <div className={e.kind === "fenced" ? "font-medium text-red-300" : "text-neutral-300"}>{e.msg}</div>
          </li>
        ))}
        {events.length === 0 && <li className="text-[12px] text-neutral-500">No events yet.</li>}
      </ol>
    </Panel>
  );
}
