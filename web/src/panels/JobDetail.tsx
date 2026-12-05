import { useState } from "react";
import type { Job } from "../live/messages";
import { Panel } from "../ui/Panel";
import { StatusChip } from "./StatusChip";

const CANCELLABLE = ["SEARCHING", "OFFERED", "ASSIGNED", "AT_PICKUP"];

/** One job: the assignment procedure step by step, with timings. */
export function JobDetail(props: { job: Job | null; onClose: () => void; readOnly?: boolean }) {
  const [cancelling, setCancelling] = useState(false);
  const job = props.job;

  const cancel = async () => {
    if (!job) return;
    setCancelling(true);
    await fetch(`/api/jobs/${job.id}/cancel`, { method: "POST", headers: { "Content-Type": "application/json" }, body: "{}" });
    setCancelling(false);
  };

  return (
    <Panel
      title="Job detail"
      action={
        <button onClick={props.onClose} className="text-[12px] text-neutral-500 hover:text-neutral-200" aria-label="Close">
          ✕
        </button>
      }
    >
      {!job ? (
        <p className="text-[12px] text-neutral-500">Loading…</p>
      ) : (
        <>
          <div className="mb-2 flex items-center justify-between">
            <span className="font-mono text-[12px] text-neutral-300">{job.id.slice(-12)}</span>
            <StatusChip status={job.status} />
          </div>

          <dl className="mb-3 grid grid-cols-2 gap-x-3 gap-y-1 text-[12px]">
            <dt className="text-neutral-500">Rider</dt>
            <dd className="text-right font-mono text-neutral-200">{job.riderId ?? "—"}</dd>
            <dt className="text-neutral-500">Pickup ETA</dt>
            <dd className="text-right font-mono text-neutral-200">{job.pickupEtaS ? `${(job.pickupEtaS / 60).toFixed(1)} min` : "—"}</dd>
            <dt className="text-neutral-500">Trip</dt>
            <dd className="text-right font-mono text-neutral-200">
              {job.route ? `${(job.route.distanceM / 1000).toFixed(1)} km · ${Math.round(job.route.durationS / 60)} min` : "—"}
            </dd>
            <dt className="text-neutral-500">Offers made</dt>
            <dd className="text-right font-mono text-neutral-200">{job.attempts}</dd>
            <dt className="text-neutral-500">Time to assign</dt>
            <dd className="text-right font-mono text-neutral-200">
              {job.assignedAt ? `${secondsBetween(job.createdAt, job.assignedAt)} s` : "—"}
            </dd>
          </dl>

          <h3 className="mb-1.5 text-[11px] font-medium uppercase tracking-[0.08em] text-neutral-500">Timeline</h3>
          <ol className="relative space-y-2 border-l border-white/10 pl-3">
            {(job.history ?? []).map((h, i) => (
              <li key={i} className="relative text-[12px]">
                <span
                  className={`absolute -left-[16.5px] top-1 h-2 w-2 rounded-full ${
                    i === (job.history?.length ?? 0) - 1 ? "bg-red-500" : "bg-neutral-600"
                  }`}
                />
                <div className="flex items-baseline justify-between gap-2">
                  <span className="text-neutral-100">{h.detail}</span>
                  <span className="shrink-0 font-mono text-[10px] text-neutral-500">
                    +{secondsBetween(job.createdAt, h.at)}s
                  </span>
                </div>
              </li>
            ))}
          </ol>

          {!props.readOnly && CANCELLABLE.includes(job.status) && (
            <button
              onClick={cancel}
              disabled={cancelling}
              className="mt-3 w-full rounded border border-white/15 py-1.5 text-[12px] text-neutral-300 hover:bg-white/5 disabled:opacity-40"
            >
              {cancelling ? "Cancelling…" : "Cancel job"}
            </button>
          )}
        </>
      )}
    </Panel>
  );
}

function secondsBetween(a: string, b: string): number {
  return Math.max(0, Math.round((new Date(b).getTime() - new Date(a).getTime()) / 1000));
}
