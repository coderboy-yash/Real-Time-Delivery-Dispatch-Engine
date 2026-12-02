import { useEffect, useState } from "react";
import type { Job, JobStatus, Point, SimStatus } from "../live/messages";
import type { Draft } from "../map/CityMap";
import { Badge, Panel } from "../ui/Panel";

export const STATUS_LABEL: Record<JobStatus, string> = {
  SEARCHING: "Finding rider",
  OFFERED: "Offered",
  ASSIGNED: "To pickup",
  AT_PICKUP: "At pickup",
  PICKED_UP: "To drop",
  DELIVERED: "Delivered",
  CANCELLED: "Cancelled",
  UNASSIGNED: "No rider",
};

const STATUS_TONE: Record<JobStatus, string> = {
  SEARCHING: "text-neutral-300 border-white/15",
  OFFERED: "text-amber-300 border-amber-300/30",
  ASSIGNED: "text-red-300 border-red-400/40",
  AT_PICKUP: "text-red-300 border-red-400/40",
  PICKED_UP: "text-red-300 border-red-400/40",
  DELIVERED: "text-green-400 border-green-500/30",
  CANCELLED: "text-neutral-500 border-white/10",
  UNASSIGNED: "text-neutral-500 border-white/10",
};

export function StatusChip(props: { status: JobStatus }) {
  return (
    <span className={`rounded border px-1.5 py-px text-[10px] font-medium whitespace-nowrap ${STATUS_TONE[props.status]}`}>
      {STATUS_LABEL[props.status]}
    </span>
  );
}

const RATES = [0, 5, 15, 30];

/** Create a job by clicking pickup and drop on the map; auto-create jobs;
 *  list live jobs. */
export function JobsPanel(props: {
  jobs: Job[];
  sim: SimStatus | null;
  draft: Draft | null;
  setDraft: (d: Draft | null) => void;
  selectedJobId: string | null;
  onSelect: (id: string) => void;
}) {
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const { draft, setDraft } = props;

  const dispatch = async () => {
    if (!draft?.pickup || !draft.drop) return;
    setBusy(true);
    setError(null);
    try {
      const resp = await fetch("/api/jobs", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ pickup: draft.pickup, drop: draft.drop }),
      });
      const body = await resp.json();
      if (!resp.ok) {
        setError(body.error ?? `HTTP ${resp.status}`);
        return;
      }
      setDraft(null);
      props.onSelect(body.id);
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  };

  const setRate = async (perMinute: number) => {
    await fetch("/api/simulator/jobs-rate", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ perMinute }),
    });
  };

  const open = props.jobs.filter((j) => !["DELIVERED", "CANCELLED", "UNASSIGNED"].includes(j.status));
  const finished = props.jobs.filter((j) => ["DELIVERED", "CANCELLED", "UNASSIGNED"].includes(j.status));
  const rate = props.sim?.jobsPerMinute ?? 0;

  return (
    <Panel title="Jobs" action={<span className="font-mono text-[11px] text-neutral-500">{open.length} open</span>}>
      {/* New job */}
      {!draft ? (
        <button
          onClick={() => setDraft({ pickup: null, drop: null })}
          className="mb-3 w-full rounded bg-red-600 py-2 text-[13px] font-medium text-white hover:bg-red-500"
        >
          + New job
        </button>
      ) : (
        <div className="mb-3 rounded border border-red-500/40 bg-red-500/[0.06] p-2.5">
          <Step n={1} done={!!draft.pickup} active={!draft.pickup} label="Click the map to set the pickup (start)" point={draft.pickup} />
          <Step n={2} done={!!draft.drop} active={!!draft.pickup && !draft.drop} label="Click the map to set the drop (end)" point={draft.drop} />
          <div className="mt-2 flex gap-2">
            <button
              disabled={!draft.pickup || !draft.drop || busy}
              onClick={dispatch}
              className="flex-1 rounded bg-red-600 py-1.5 text-[12px] font-medium text-white enabled:hover:bg-red-500 disabled:opacity-40"
            >
              {busy ? "Dispatching…" : "Dispatch"}
            </button>
            <button
              onClick={() => {
                setDraft(null);
                setError(null);
              }}
              className="rounded border border-white/15 px-3 py-1.5 text-[12px] text-neutral-300 hover:bg-white/[0.05]"
            >
              Cancel
            </button>
          </div>
          {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
        </div>
      )}

      {/* Automatic jobs */}
      <div className="mb-3">
        <div className="mb-1 flex justify-between text-[11px] text-neutral-500">
          <span>Auto-create jobs</span>
          <span className="font-mono text-neutral-400">{rate ? `${rate} / min` : "off"}</span>
        </div>
        <div className="grid grid-cols-4 overflow-hidden rounded border border-white/10">
          {RATES.map((r) => (
            <button
              key={r}
              disabled={!props.sim}
              onClick={() => setRate(r)}
              className={`border-r border-white/10 py-1 font-mono text-[11px] last:border-r-0 disabled:opacity-40 ${
                rate === r ? "bg-red-500/20 text-red-300" : "text-neutral-300 hover:bg-white/[0.05]"
              }`}
            >
              {r === 0 ? "Off" : `${r}/m`}
            </button>
          ))}
        </div>
      </div>

      {/* Live list */}
      <div className="max-h-64 space-y-0.5 overflow-y-auto">
        {[...open, ...finished].slice(0, 40).map((j) => (
          <button
            key={j.id}
            onClick={() => props.onSelect(j.id)}
            className={`flex w-full items-center gap-2 rounded px-1.5 py-1 text-left text-[12px] ${
              j.id === props.selectedJobId ? "bg-white/[0.08]" : "hover:bg-white/[0.04]"
            }`}
          >
            <StatusChip status={j.status} />
            <span className="font-mono text-[11px] text-neutral-400">{j.id.slice(-6)}</span>
            {j.source === "console" && <Badge tone="live">you</Badge>}
            <span className="ml-auto truncate font-mono text-[11px] text-neutral-500">{j.riderId ?? ""}</span>
          </button>
        ))}
        {props.jobs.length === 0 && (
          <p className="py-2 text-[12px] text-neutral-500">No jobs yet. Create one, or turn on auto-create.</p>
        )}
      </div>
    </Panel>
  );
}

function Step(props: { n: number; done: boolean; active: boolean; label: string; point: Point | null }) {
  return (
    <div className={`flex items-start gap-2 py-0.5 text-[12px] ${props.active ? "text-neutral-100" : "text-neutral-500"}`}>
      <span
        className={`mt-px flex h-4 w-4 shrink-0 items-center justify-center rounded-full text-[10px] ${
          props.done ? "bg-red-500 text-white" : props.active ? "border border-red-400 text-red-300" : "border border-white/20"
        }`}
      >
        {props.done ? "✓" : props.n}
      </span>
      <span>
        {props.label}
        {props.point && (
          <span className="block font-mono text-[11px] text-neutral-500">
            {props.point.lat.toFixed(5)}, {props.point.lng.toFixed(5)}
          </span>
        )}
      </span>
    </div>
  );
}

/** Polls one job's full detail (with timeline) while it is selected. */
export function useJobDetail(id: string | null): Job | null {
  const [job, setJob] = useState<Job | null>(null);
  useEffect(() => {
    setJob(null);
    if (!id) return;
    let stopped = false;
    const load = async () => {
      try {
        const resp = await fetch(`/api/jobs/${id}`);
        if (resp.ok && !stopped) setJob(await resp.json());
      } catch {
        /* next poll retries */
      }
    };
    void load();
    const t = window.setInterval(load, 2000);
    return () => {
      stopped = true;
      window.clearInterval(t);
    };
  }, [id]);
  return job;
}
