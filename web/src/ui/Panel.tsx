import type { ReactNode } from "react";

/** A bordered surface with an optional header row. */
export function Panel(props: { title?: string; action?: ReactNode; className?: string; children: ReactNode }) {
  return (
    <section className={`rounded-md border border-white/[0.08] bg-[#141414] ${props.className ?? ""}`}>
      {(props.title || props.action) && (
        <header className="flex items-center justify-between border-b border-white/[0.06] px-3 py-2">
          <h2 className="text-[11px] font-medium uppercase tracking-[0.08em] text-neutral-400">{props.title}</h2>
          {props.action}
        </header>
      )}
      <div className="p-3">{props.children}</div>
    </section>
  );
}

/** A single metric: label, big number, optional hint shown on hover. */
export function Kpi(props: { label: string; value: string; unit?: string; hint?: string; tone?: "normal" | "warn" }) {
  return (
    <div title={props.hint} className="rounded-md border border-white/[0.08] bg-[#141414] px-3 py-2.5">
      <div className="text-[11px] text-neutral-400">{props.label}</div>
      <div className="mt-0.5 flex items-baseline gap-1">
        <span
          className={`font-mono text-xl font-semibold tabular-nums ${
            props.tone === "warn" ? "text-amber-300" : "text-neutral-50"
          }`}
        >
          {props.value}
        </span>
        {props.unit && <span className="text-[11px] text-neutral-500">{props.unit}</span>}
      </div>
    </div>
  );
}

/** Small status label: Live / Next / Down. */
export function Badge(props: { tone: "live" | "next" | "down" | "neutral"; children: ReactNode }) {
  const tones = {
    live: "border-red-500/40 bg-red-500/10 text-red-400",
    next: "border-white/15 bg-white/[0.04] text-neutral-300",
    down: "border-amber-400/30 bg-amber-400/10 text-amber-300",
    neutral: "border-white/10 bg-white/[0.04] text-neutral-300",
  };
  return (
    <span className={`inline-flex items-center rounded border px-1.5 py-px text-[10px] font-medium ${tones[props.tone]}`}>
      {props.children}
    </span>
  );
}

export function StatusDot(props: { ok: boolean | null }) {
  const color = props.ok == null ? "bg-neutral-500" : props.ok ? "bg-green-500" : "bg-red-500";
  return <span className={`inline-block h-1.5 w-1.5 rounded-full ${color}`} />;
}
