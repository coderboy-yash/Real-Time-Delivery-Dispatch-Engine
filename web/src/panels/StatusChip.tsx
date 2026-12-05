import type { JobStatus } from "../live/messages";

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
