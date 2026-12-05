import { useEffect, useState } from "react";
import type { Job } from "../live/messages";
import { num } from "../lib/format";
import { JobDetail } from "../panels/JobDetail";
import { StatusChip } from "../panels/StatusChip";
import { Kpi, Panel } from "../ui/Panel";

type ClientSummary = {
  id: string;
  name: string;
  kind: string;
  createdAt: string;
  ridersOnline: number;
  activeJobs: number;
  jobs24h: number;
  delivered24h: number;
  failed24h: number;
  avgAssignS1h: number | null;
  lastJobMinAgo: number | null;
};
type ClientRider = { id: string; name?: string; vehicle?: string; status: "available" | "offered" | "on_job"; lat: number; lng: number };
type KeyInfo = { id: string; kind: string; prefix: string; createdAt: string; revokedAt?: string };
type ClientDetail = { client: ClientSummary; keys: KeyInfo[]; riders: ClientRider[]; jobs: Job[] };

/** Polls a JSON URL every few seconds; null while loading or on error. */
function usePoll<T>(url: string | null, everyMs = 3000): { data: T | null; error: string | null } {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    setData(null);
    setError(null);
    if (!url) return;
    let stopped = false;
    const load = async () => {
      try {
        const resp = await fetch(url);
        if (stopped) return;
        if (!resp.ok) setError((await resp.text()).trim() || `HTTP ${resp.status}`);
        else {
          setData(await resp.json());
          setError(null);
        }
      } catch (e) {
        if (!stopped) setError(String(e));
      }
    };
    void load();
    const t = window.setInterval(load, everyMs);
    return () => {
      stopped = true;
      window.clearInterval(t);
    };
  }, [url, everyMs]);
  return { data, error };
}

const isActive = (c: ClientSummary) => c.ridersOnline > 0 || c.jobs24h > 0;

/** The platforms using the engine: pick one to see what the engine holds
 *  for it — keys, live riders, jobs. Restaurants, stores and menus live in
 *  each client's own admin, not here. */
export function ClientsPage(props: { selected: string }) {
  const list = usePoll<{ clients: ClientSummary[] }>("/api/clients", 5000);
  // Real platforms first; the sandbox (our own test fleet) last.
  const clients = [...(list.data?.clients ?? [])].sort((a, b) => Number(a.id === "app_sandbox") - Number(b.id === "app_sandbox"));
  const active = clients.filter(isActive);
  const idle = clients.filter((c) => !isActive(c));
  const [showIdle, setShowIdle] = useState(false);
  const selected = props.selected || active[0]?.id || "";

  return (
    <div className="flex-1 overflow-y-auto">
      <div className="mx-auto max-w-6xl space-y-4 px-6 py-6">
        <div className="flex flex-wrap items-center gap-2">
          {active.map((c) => (
            <ClientTab key={c.id} c={c} on={c.id === selected} />
          ))}
          {showIdle && idle.map((c) => <ClientTab key={c.id} c={c} on={c.id === selected} />)}
          {idle.length > 0 && (
            <button onClick={() => setShowIdle((v) => !v)} className="px-2 text-[12px] text-neutral-500 hover:text-neutral-300">
              {showIdle ? "Hide idle" : `+ ${idle.length} idle`}
            </button>
          )}
          <a href="#/partner" className="ml-auto rounded border border-white/12 px-3 py-1.5 text-[12px] text-neutral-300 hover:bg-white/5">
            Partner Console: register or sign in →
          </a>
        </div>
        {list.error && <p className="text-[12px] text-amber-300">Could not load clients: {list.error}</p>}
        {!list.data && !list.error && <p className="text-[13px] text-neutral-500">Loading clients…</p>}
        {list.data && !selected && <p className="text-[13px] text-neutral-500">No client has used the engine yet.</p>}
        {selected && <Client id={selected} />}
      </div>
    </div>
  );
}

function ClientTab(props: { c: ClientSummary; on: boolean }) {
  const { c, on } = props;
  return (
    <a
      href={`#/clients/${c.id}`}
      className={`rounded-md border px-3 py-2 text-left ${on ? "border-red-500/50 bg-red-500/8" : "border-white/8 bg-[#141414] hover:border-white/20"}`}
    >
      <div className="text-[13px] font-medium text-neutral-100">{c.name}</div>
      <div className="font-mono text-[11px] text-neutral-500">
        {c.ridersOnline} riders · {c.activeJobs} active
      </div>
    </a>
  );
}

function Client(props: { id: string }) {
  const { data, error } = usePoll<ClientDetail>(`/api/clients/${props.id}`);
  const [jobId, setJobId] = useState<string | null>(null);
  const job = usePoll<Job>(jobId ? `/api/clients/${props.id}/jobs/${jobId}` : null, 2000).data;
  useEffect(() => setJobId(null), [props.id]);

  if (error) return <p className="text-[12px] text-amber-300">Could not load client: {error}</p>;
  if (!data) return <p className="text-[13px] text-neutral-500">Loading…</p>;
  const c = data.client;
  const done = c.delivered24h + c.failed24h;
  const counts = { available: 0, offered: 0, on_job: 0 };
  for (const r of data.riders) counts[r.status] += 1;

  return (
    <>
      <div className="flex items-baseline gap-3">
        <h2 className="text-lg font-semibold text-neutral-50">{c.name}</h2>
        <span className="font-mono text-[12px] text-neutral-500">{c.id}</span>
        <span className="ml-auto text-[12px] text-neutral-500">
          {c.lastJobMinAgo == null ? "no jobs yet" : `last job ${ago(c.lastJobMinAgo)}`}
        </span>
      </div>

      <div className="grid grid-cols-2 gap-2 md:grid-cols-6">
        <Kpi label="Riders online" value={num(c.ridersOnline)} hint={`${counts.available} free · ${counts.offered} offered · ${counts.on_job} on a job`} />
        <Kpi label="Active jobs" value={num(c.activeJobs)} />
        <Kpi label="Jobs (24 h)" value={num(c.jobs24h)} />
        <Kpi label="Delivered (24 h)" value={num(c.delivered24h)} />
        <Kpi
          label="Failed (24 h)"
          value={num(c.failed24h)}
          hint="Cancelled, or no rider found"
          tone={done > 0 && c.failed24h / done > 0.1 ? "warn" : "normal"}
        />
        <Kpi label="Time to assign" value={c.avgAssignS1h == null ? "—" : c.avgAssignS1h.toFixed(1)} unit="s · 1 h" />
      </div>

      <div className="grid gap-4 lg:grid-cols-[1fr_1.5fr]">
        <Panel title={`Riders online · ${data.riders.length}`}>
          <div className="max-h-[420px] overflow-y-auto">
            <table className="w-full text-left text-[12.5px]">
              <thead className="sticky top-0 bg-[#141414] text-[11px] text-neutral-500">
                <tr>
                  <th className="py-1 font-normal">Rider</th>
                  <th className="py-1 font-normal">Vehicle</th>
                  <th className="py-1 text-right font-normal">State</th>
                </tr>
              </thead>
              <tbody>
                {data.riders.map((r) => (
                  <tr key={r.id} className="border-t border-white/4">
                    <td className="py-1.5">
                      <span className="text-neutral-100">{r.name ?? r.id}</span>{" "}
                      {r.name && <span className="font-mono text-[11px] text-neutral-500">{r.id}</span>}
                    </td>
                    <td className="py-1.5 text-neutral-400">{r.vehicle ?? "—"}</td>
                    <td className="py-1.5 text-right">
                      <RiderState s={r.status} />
                    </td>
                  </tr>
                ))}
                {data.riders.length === 0 && (
                  <tr>
                    <td colSpan={3} className="py-3 text-neutral-500">
                      No rider of this client is online.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </Panel>

        <Panel title={`Jobs · active and last 24 h`}>
          <div className="max-h-[420px] overflow-y-auto">
            <table className="w-full text-left text-[12.5px]">
              <thead className="sticky top-0 bg-[#141414] text-[11px] text-neutral-500">
                <tr>
                  <th className="py-1 font-normal">Pickup → drop</th>
                  <th className="py-1 font-normal">Rider</th>
                  <th className="py-1 font-normal">Created</th>
                  <th className="py-1 text-right font-normal">Status</th>
                </tr>
              </thead>
              <tbody>
                {data.jobs.map((j) => (
                  <tr
                    key={j.id}
                    onClick={() => setJobId(j.id)}
                    className={`cursor-pointer border-t border-white/4 hover:bg-white/4 ${j.id === jobId ? "bg-white/6" : ""}`}
                  >
                    <td className="max-w-[260px] truncate py-1.5 text-neutral-200">
                      {j.pickup.name ?? "Pickup"} <span className="text-neutral-500">→</span> {j.drop.name ?? "Drop"}
                    </td>
                    <td className="py-1.5 font-mono text-[11px] text-neutral-400">{j.riderId?.split("/").pop() ?? "—"}</td>
                    <td className="py-1.5 font-mono text-[11px] text-neutral-500">
                      {new Date(j.createdAt).toLocaleTimeString("en-IN", { hour12: false })}
                    </td>
                    <td className="py-1.5 text-right">
                      <StatusChip status={j.status} />
                    </td>
                  </tr>
                ))}
                {data.jobs.length === 0 && (
                  <tr>
                    <td colSpan={4} className="py-3 text-neutral-500">
                      No jobs in the last 24 hours.
                    </td>
                  </tr>
                )}
              </tbody>
            </table>
          </div>
        </Panel>
      </div>

      {jobId && (
        <div className="fixed top-20 right-6 z-30 max-h-[calc(100vh-7rem)] w-[380px] overflow-y-auto rounded-md shadow-[0_20px_60px_rgba(0,0,0,.6)]">
          <JobDetail job={job} onClose={() => setJobId(null)} readOnly />
        </div>
      )}

      <Panel title="API keys">
        <table className="w-full text-left text-[12.5px]">
          <thead className="text-[11px] text-neutral-500">
            <tr>
              <th className="py-1 font-normal">Key</th>
              <th className="py-1 font-normal">Type</th>
              <th className="py-1 font-normal">Created</th>
              <th className="py-1 text-right font-normal">State</th>
            </tr>
          </thead>
          <tbody>
            {data.keys.map((k) => (
              <tr key={k.id} className="border-t border-white/4">
                <td className="py-1.5 font-mono text-neutral-200">{k.prefix}…</td>
                <td className="py-1.5 text-neutral-400">{k.kind}</td>
                <td className="py-1.5 text-neutral-500">{new Date(k.createdAt).toLocaleDateString("en-IN")}</td>
                <td className={`py-1.5 text-right ${k.revokedAt ? "text-neutral-500" : "text-green-400"}`}>{k.revokedAt ? "revoked" : "active"}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <p className="mt-2 text-[11px] text-neutral-500">Only key prefixes are stored; the full secret is shown once, when it's created.</p>
      </Panel>
    </>
  );
}

function RiderState(props: { s: ClientRider["status"] }) {
  const tone = { available: "text-green-400", offered: "text-amber-300", on_job: "text-sky-300" }[props.s];
  const label = { available: "free", offered: "offered", on_job: "on a job" }[props.s];
  return <span className={`text-[11px] ${tone}`}>{label}</span>;
}

function ago(min: number): string {
  if (min < 1) return "just now";
  if (min < 60) return `${Math.round(min)} min ago`;
  if (min < 48 * 60) return `${Math.round(min / 60)} h ago`;
  return `${Math.round(min / 1440)} days ago`;
}
