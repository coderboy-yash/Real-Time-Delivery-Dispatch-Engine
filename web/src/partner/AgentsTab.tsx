import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { ApiError, VEHICLES, api, type Agent, type AgentList, type AgentStatus, type AppFleet, type Session, type Vehicle } from "./api";
import { FleetMap } from "../map/FleetMap";
import { Badge, Kpi, Panel } from "../ui/Panel";
import { Code, SecretValue } from "../ui/Code";

const FLEET_SIZES = [0, 10, 25, 50, 100, 200];
const ORDER_RATES = [0, 2, 6, 12, 30];

/** Partner Console → Agents: your drivers as Dispatch Engine sees them —
 *  live, while online. The engine keeps no driver list: you issue a token
 *  for your own driver ID, with the details to show customers. */
export function AgentsTab(props: { session: Session; onUnauthorized: () => void }) {
  const { session, onUnauthorized } = props;
  const [list, setList] = useState<AgentList | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [issued, setIssued] = useState<{ id: string; name: string; token: string } | null>(null);

  const load = useCallback(async () => {
    try {
      setList(await api<AgentList>(session.secretKey, "GET", "/v1/agents"));
      setError(null);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) onUnauthorized();
      else setError(e instanceof Error ? e.message : String(e));
    }
  }, [session.secretKey, onUnauthorized]);

  useEffect(() => {
    void load();
    const t = window.setInterval(load, 3000);
    return () => window.clearInterval(t);
  }, [load]);

  const agents = list?.agents ?? [];
  const c = list?.counts ?? {};
  const online = (c.available ?? 0) + (c.offered ?? 0) + (c.on_job ?? 0);

  return (
    <div className="space-y-4">
      <p className="text-[12px] leading-relaxed text-neutral-400">
        Dispatch Engine keeps <b className="text-neutral-200">no list of your drivers</b>. Your backend issues a token for
        your own driver ID (with name and vehicle inside); a driver appears here when their app connects with it, and
        is forgotten when they go offline.
      </p>
      <div className="grid grid-cols-4 gap-3">
        <Kpi label="Online now" value={String(online)} hint="Connected and reporting location" />
        <Kpi label="Available" value={String(c.available ?? 0)} />
        <Kpi label="On a job" value={String(c.on_job ?? 0)} />
        <Kpi label="Blocked" value={String(c.blocked ?? 0)} />
      </div>
      {error && <p className="text-[12px] text-amber-300">{error}</p>}

      {issued && <TokenReveal issued={issued} onClose={() => setIssued(null)} />}

      <div className="grid grid-cols-[1fr_320px] gap-4">
        <section className="flex flex-col overflow-hidden rounded-md border border-white/8 bg-[#141414]">
          <header className="flex items-center justify-between border-b border-white/6 px-3 py-2">
            <h2 className="text-[11px] font-medium uppercase tracking-[0.08em] text-neutral-400">Your drivers, live</h2>
            <span className="flex items-center gap-3 text-[11px] text-neutral-500">
              <Legend color="bg-red-500" label="available" />
              <Legend color="bg-amber-400" label="offered" />
              <Legend color="bg-neutral-50" label="on a job" />
            </span>
          </header>
          <div className="min-h-[360px] flex-1">
            <FleetMap agents={agents} />
          </div>
        </section>
        <div className="space-y-4">
          <IssueToken session={session} onIssued={setIssued} />
          <SimulateFleet session={session} />
        </div>
      </div>

      <AgentsTable session={session} agents={agents} onChange={load} />
    </div>
  );
}

function Legend(props: { color: string; label: string }) {
  return (
    <span className="flex items-center gap-1">
      <span className={`inline-block h-2 w-2 rounded-full ${props.color}`} />
      {props.label}
    </span>
  );
}

// ---- Issue a token -------------------------------------------------------------

function IssueToken(props: { session: Session; onIssued: (i: { id: string; name: string; token: string }) => void }) {
  const [id, setId] = useState("");
  const [name, setName] = useState("");
  const [vehicle, setVehicle] = useState<Vehicle>("bike");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await api<{ token: string }>(props.session.secretKey, "POST", `/v1/agents/${encodeURIComponent(id.trim())}/token`, { name, vehicle });
      props.onIssued({ id: id.trim(), name, token: res.token });
      setId("");
      setName("");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const input =
    "mt-1 w-full rounded border border-white/10 bg-black px-2 py-1.5 text-[12px] text-neutral-100 outline-none focus:border-red-400/60";
  return (
    <Panel title="Log a driver in">
      <div className="grid grid-cols-2 gap-2">
        <label className="text-[11px] text-neutral-400">
          Your driver ID
          <input value={id} onChange={(e) => setId(e.target.value)} placeholder="rider-17" className={`${input} font-mono`} />
        </label>
        <label className="text-[11px] text-neutral-400">
          Vehicle
          <select value={vehicle} onChange={(e) => setVehicle(e.target.value as Vehicle)} className={input}>
            {VEHICLES.map((v) => (
              <option key={v}>{v}</option>
            ))}
          </select>
        </label>
        <label className="col-span-2 text-[11px] text-neutral-400">
          Name shown to customers
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Ravi Kumar" className={input} />
        </label>
      </div>
      <button
        disabled={!id.trim() || !name.trim() || busy}
        onClick={submit}
        className="mt-3 w-full rounded bg-red-600 py-1.5 text-[12px] font-medium text-white enabled:hover:bg-red-500 disabled:opacity-40"
      >
        {busy ? "Issuing…" : "Issue login token"}
      </button>
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
      <p className="mt-2 text-[11px] leading-relaxed text-neutral-500">
        Your backend does this with <code className="text-neutral-400">POST /v1/agents/{"{id}"}/token</code> — nothing is stored.
      </p>
    </Panel>
  );
}

function TokenReveal(props: { issued: { id: string; name: string; token: string }; onClose: () => void }) {
  const { id, name, token } = props.issued;
  return (
    <Panel
      title={`Login token for ${name} (${id})`}
      action={
        <button onClick={props.onClose} className="text-[11px] text-neutral-400 hover:text-neutral-100">
          Done
        </button>
      }
    >
      <p className="mb-2 text-[12px] text-neutral-300">
        Give this to the driver's app. It sends it as the first message on the Rider Stream; the driver then appears in the
        list below. Valid 24 hours; blocking the driver stops it at once.
      </p>
      <SecretValue value={token} />
      <div className="mt-3">
        <Code label="rider app · first message on the stream">{`Hello { agent_token: "${token.slice(0, 16)}…" }`}</Code>
      </div>
      <a href="#/docs/rider-app" className="mt-2 inline-block text-[11px] text-red-300">
        Connecting your rider app →
      </a>
    </Panel>
  );
}

// ---- Simulated drivers as this app's own -------------------------------------

function SimulateFleet(props: { session: Session }) {
  const [fleet, setFleet] = useState<AppFleet | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      setFleet(await api<AppFleet>(props.session.secretKey, "GET", "/api/partner/fleet"));
      setError(null);
    } catch (e) {
      setError(e instanceof ApiError && e.status === 503 ? "Simulator not running (make dev starts it)." : String(e));
    }
  }, [props.session.secretKey]);

  useEffect(() => {
    void load();
    const t = window.setInterval(load, 3000);
    return () => window.clearInterval(t);
  }, [load]);

  const set = async (count: number, jobsPerMinute: number) => {
    setBusy(true);
    try {
      setFleet(await api<AppFleet>(props.session.secretKey, "POST", "/api/partner/fleet", { count, jobsPerMinute }));
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const target = fleet?.target ?? 0;
  const rate = fleet?.jobsPerMinute ?? 0;
  return (
    <Panel title="Simulate your fleet" action={<Badge tone="next">sandbox</Badge>}>
      <p className="mb-2 text-[11px] leading-relaxed text-neutral-400">
        No rider app yet? Simulated drivers ride real Bengaluru roads as <b className="text-neutral-200">yours</b> — logged
        in with tokens from the API, like a real rider app — and can place orders for you.
      </p>
      <div className="text-[11px] text-neutral-500">Riders</div>
      <div className="mt-1 flex flex-wrap gap-1">
        {FLEET_SIZES.map((n) => (
          <Chip key={n} active={target === n} disabled={busy} onClick={() => set(n, rate)}>
            {n}
          </Chip>
        ))}
      </div>
      <div className="mt-2 text-[11px] text-neutral-500">Orders per minute</div>
      <div className="mt-1 flex flex-wrap gap-1">
        {ORDER_RATES.map((n) => (
          <Chip key={n} active={rate === n} disabled={busy || target === 0} onClick={() => set(target, n)}>
            {n}
          </Chip>
        ))}
      </div>
      {fleet && (
        <p className="mt-2 font-mono text-[11px] text-neutral-400">
          {fleet.running}/{fleet.target} riding · {fleet.jobsCreated} orders placed
        </p>
      )}
      {(error || fleet?.error) && <p className="mt-1 text-[11px] text-amber-300">{error || fleet?.error}</p>}
    </Panel>
  );
}

function Chip(props: { active: boolean; disabled?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      disabled={props.disabled}
      onClick={props.onClick}
      className={`min-w-9 rounded border px-2 py-0.5 font-mono text-[11px] disabled:opacity-40 ${
        props.active ? "border-red-500/60 bg-red-500/15 text-red-300" : "border-white/10 text-neutral-300 enabled:hover:bg-white/5"
      }`}
    >
      {props.children}
    </button>
  );
}

// ---- The list -----------------------------------------------------------------

const STATUS_STYLE: Record<AgentStatus, string> = {
  available: "border-red-500/40 bg-red-500/10 text-red-300",
  offered: "border-amber-400/40 bg-amber-400/10 text-amber-300",
  on_job: "border-white/30 bg-white/10 text-neutral-50",
  offline: "border-white/10 bg-transparent text-neutral-500",
  blocked: "border-white/10 bg-transparent text-neutral-600 line-through",
};

const FILTERS: (AgentStatus | "all")[] = ["all", "available", "offered", "on_job", "blocked"];
const PAGE = 100;

function AgentsTable(props: { session: Session; agents: Agent[]; onChange: () => void }) {
  const [filter, setFilter] = useState<AgentStatus | "all">("all");
  const [query, setQuery] = useState("");
  const [shown, setShown] = useState(PAGE);
  const [error, setError] = useState<string | null>(null);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return props.agents.filter(
      (a) => (filter === "all" || a.status === filter) && (!q || a.id.toLowerCase().includes(q) || (a.name ?? "").toLowerCase().includes(q)),
    );
  }, [props.agents, filter, query]);

  const act = async (a: Agent, action: "block" | "unblock") => {
    if (action === "block" && !window.confirm(`Block ${a.name ?? a.id}? They are disconnected now and get no more offers.`)) return;
    try {
      await api(props.session.secretKey, "POST", `/v1/agents/${encodeURIComponent(a.id)}/${action}`, {});
      props.onChange();
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <Panel
      title="Drivers online now"
      action={
        <input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder="Search name or ID"
          className="w-48 rounded border border-white/10 bg-black px-2 py-1 text-[11px] text-neutral-100 outline-none focus:border-red-400/60"
        />
      }
    >
      <div className="mb-2 flex gap-1">
        {FILTERS.map((f) => (
          <Chip key={f} active={filter === f} onClick={() => { setFilter(f); setShown(PAGE); }}>
            {f.replace("_", " ")}
          </Chip>
        ))}
      </div>
      {error && <p className="mb-2 text-[12px] text-amber-300">{error}</p>}
      {props.agents.length === 0 ? (
        <p className="text-[12px] text-neutral-500">
          No drivers online. Issue a token above and connect a rider app, or simulate a fleet.
        </p>
      ) : (
        <table className="w-full text-left text-[12px]">
          <thead className="text-[11px] text-neutral-500">
            <tr className="border-b border-white/6">
              <th className="py-1.5 font-normal">Your driver ID</th>
              <th className="py-1.5 font-normal">Name (from token)</th>
              <th className="py-1.5 font-normal">Vehicle</th>
              <th className="py-1.5 font-normal">Status</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {rows.slice(0, shown).map((a) => (
              <tr key={a.id} className="border-b border-white/4">
                <td className="py-1.5 font-mono text-neutral-300">{a.id}</td>
                <td className="py-1.5 text-neutral-100">{a.name ?? "—"}</td>
                <td className="py-1.5 text-neutral-400">{a.vehicle ?? "—"}</td>
                <td className="py-1.5">
                  <span className={`inline-flex rounded border px-1.5 py-px text-[10px] font-medium ${STATUS_STYLE[a.status]}`}>
                    {a.status.replace("_", " ")}
                  </span>
                  {a.blockedUntil && (
                    <span className="ml-2 text-[10px] text-neutral-500">until {new Date(a.blockedUntil).toLocaleDateString("en-IN")}</span>
                  )}
                </td>
                <td className="py-1.5 text-right text-[11px]">
                  {a.status === "blocked" ? (
                    <button onClick={() => act(a, "unblock")} className="text-neutral-300 hover:text-neutral-100">
                      Unblock
                    </button>
                  ) : (
                    <button onClick={() => act(a, "block")} className="text-red-300 hover:text-red-200">
                      Block
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {rows.length > shown && (
        <button onClick={() => setShown((n) => n + PAGE)} className="mt-2 text-[11px] text-red-300">
          Show more ({rows.length - shown} more)
        </button>
      )}
    </Panel>
  );
}
