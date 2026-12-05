import type { ReactNode } from "react";

export type Zone = { id: string; name: string; lat: number; lng: number };
export type Driver = {
  id: string;
  name: string;
  phone: string;
  vehicle: "bike" | "scooter" | "bicycle" | "car";
  zone: string;
  onShift: boolean;
  status: "offline" | "available" | "offered" | "on_job" | "blocked";
};

export const input =
  "mt-1 w-full rounded-lg border border-stone-300 bg-white px-3 py-2 text-sm outline-none focus:border-brand focus:ring-2 focus:ring-red-100";

export function Card(props: { title?: string; action?: ReactNode; children: ReactNode; className?: string }) {
  return (
    <section className={`rounded-2xl border border-amber-200 bg-white ${props.className ?? ""}`}>
      {(props.title || props.action) && (
        <header className="flex items-center justify-between border-b border-stone-100 px-5 py-3">
          <h2 className="font-bold">{props.title}</h2>
          {props.action}
        </header>
      )}
      <div className="p-5">{props.children}</div>
    </section>
  );
}

export function AdminTitle(props: { title: string; sub: string }) {
  return (
    <div className="mb-5">
      <h1 className="text-[32px] font-extrabold">{props.title}</h1>
      <p className="text-sm text-stone-500">{props.sub}</p>
    </div>
  );
}

const STATUS: Record<string, [string, string]> = {
  offline: ["Offline", "bg-stone-100 text-stone-500"],
  available: ["Available", "bg-yellow-100 text-amber-800"],
  offered: ["Offer pending", "bg-amber-50 text-amber-700"],
  on_job: ["On delivery", "bg-ink text-white"],
  blocked: ["Blocked", "bg-red-50 text-red-700"],
};

export function DriverStatus(props: { status: string; onShift: boolean }) {
  const [label, cls] = props.onShift ? (STATUS[props.status] ?? STATUS.offline!) : ["Off shift", "bg-stone-100 text-stone-400"];
  return <span className={`rounded-full px-2.5 py-0.5 text-xs font-semibold ${cls}`}>{label}</span>;
}
