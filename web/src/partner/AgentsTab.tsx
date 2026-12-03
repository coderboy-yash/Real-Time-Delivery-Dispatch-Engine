import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import { ApiError, VEHICLES, api, type Agent, type AgentList, type AgentStatus, type AppFleet, type Session, type Vehicle } from "./api";
import { FleetMap } from "../map/FleetMap";
import { Badge, Kpi, Panel } from "../ui/Panel";
import { Code, SecretValue } from "../ui/Code";

const FLEET_SIZES = [0, 10, 25, 50, 100, 200];
const ORDER_RATES = [0, 2, 6, 12, 30];

/** Partner Console → Agents: the app's own riders. Add them, hand each its
 *  login token, see who is online, deactivate instantly. */
export function AgentsTab(props: { session: Session; onUnauthorized: () => void }) {
  const { session, onUnauthorized } = props;
  const [list, setList] = useState<AgentList | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [issued, setIssued] = useState<{ agent: Agent; token: string } | null>(null);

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
      <div className="grid grid-cols-5 gap-3">
        <Kpi label="Agents" value={String(agents.length)} />
        <Kpi label="Online" value={String(online)} hint="Connected and reporting location" />
        <Kpi label="On a job" value={String(c.on_job ?? 0)} />
        <Kpi label="Offline" value={String(c.offline ?? 0)} />
        <Kpi label="Deactivated" value={String(c.deactivated ?? 0)} />
      </div>
      {error && <p className="text-[12px] text-amber-300">{error}</p>}

      {issued && <TokenReveal issued={issued} onClose={() => setIssued(null)} />}

      <div className="grid grid-cols-[1fr_320px] gap-4">
        <section className="flex flex-col overflow-hidden rounded-md border border-white/8 bg-[#141414]">
          <header className="flex items-center justify-between border-b border-white/6 px-3 py-2">
            <h2 className="text-[11px] font-medium uppercase tracking-[0.08em] text-neutral-400">Your fleet, live</h2>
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
          <AddAgent session={session} onAdded={(agent, token) => { setIssued({ agent, token }); void load(); }} />
          <SimulateFleet session={session} />
        </div>
      </div>

      <AgentsTable session={session} agents={agents} onChange={load} onToken={(agent, token) => setIssued({ agent, token })} />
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

// ---- Add an agent ------------------------------------------------------------

function AddAgent(props: { session: Session; onAdded: (a: Agent, token: string) => void }) {
  const [name, setName] = useState("");
  const [phone, setPhone] = useState("");
  const [vehicle, setVehicle] = useState<Vehicle>("bike");
  const [externalId, setExternalId] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const a = await api<Agent>(props.session.secretKey, "POST", "/v1/agents", { name, phone, vehicle, externalId });
      props.onAdded(a, a.token ?? "");
      setName("");
      setPhone("");
      setExternalId("");
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const input =
    "mt-1 w-full rounded border border-white/10 bg-black px-2 py-1.5 text-[12px] text-neutral-100 outline-none focus:border-red-400/60";
  return (
    <Panel title="Add an agent">
      <div className="grid grid-cols-2 gap-2">
        <label className="col-span-2 text-[11px] text-neutral-400">
          Name
          <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Ravi Kumar" className={input} />
        </label>
        <label className="text-[11px] text-neutral-400">
          Phone
          <input value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="+91 …" className={input} />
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
          Your ID for this agent <span className="text-neutral-600">(optional)</span>
          <input value={externalId} onChange={(e) => setExternalId(e.target.value)} placeholder="rider-17" className={`${input} font-mono`} />
        </label>
      </div>
      <button
        disabled={!name.trim() || busy}
        onClick={submit}
        className="mt-3 w-full rounded bg-red-600 py-1.5 text-[12px] font-medium text-white enabled:hover:bg-red-500 disabled:opacity-40"
      >
        {busy ? "Adding…" : "Add agent and issue token"}
      </button>
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
      <p className="mt-2 text-[11px] leading-relaxed text-neutral-500">
        Importing many? <code className="text-neutral-400">POST /v1/agents/bulk</code> upserts up to 500 by your ID.
      </p>
    </Panel>
  );
}

function TokenReveal(props: { issued: { agent: Agent; token: string }; onClose: () => void }) {
  const { agent, token } = props.issued;
  return (
    <Panel
      title={`Login token for ${agent.name}`}
      action={
        <button onClick={props.onClose} className="text-[11px] text-neutral-400 hover:text-neutral-100">
          Done
        </button>
      }
    >
      <p className="mb-2 text-[12px] text-neutral-300">
        Give this to <b className="text-neutral-50">{agent.name}</b>'s rider app — <b className="text-red-300">it is shown only once</b>. The app
        sends it in its first message to the Rider Stream; Dispatch Engine then knows which app and which agent is
        connected. Valid 30 days; deactivating the agent blocks it at once.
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

// ---- Simulated riders as this app's own agents ------------------------------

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
        No rider app yet? The simulator drives riders on real Bengaluru roads as <b className="text-neutral-200">your</b> agents — created
        through the Agents API, logged in with their tokens — and can place orders for you.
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

// ---- The list ---------------------------------------------------------------

const STATUS_STYLE: Record<AgentStatus, string> = {
  available: "border-red-500/40 bg-red-500/10 text-red-300",
  offered: "border-amber-400/40 bg-amber-400/10 text-amber-300",
  on_job: "border-white/30 bg-white/10 text-neutral-50",
  offline: "border-white/10 bg-transparent text-neutral-500",
  deactivated: "border-white/10 bg-transparent text-neutral-600 line-through",
};

const FILTERS: (AgentStatus | "all")[] = ["all", "available", "offered", "on_job", "offline", "deactivated"];
const PAGE = 100;

function AgentsTable(props: {
  session: Session;
  agents: Agent[];
  onChange: () => void;
  onToken: (a: Agent, token: string) => void;
}) {
  const [filter, setFilter] = useState<AgentStatus | "all">("all");
  const [query, setQuery] = useState("");
  const [shown, setShown] = useState(PAGE);
  const [error, setError] = useState<string | null>(null);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return props.agents.filter(
      (a) =>
        (filter === "all" || a.status === filter) &&
        (!q || a.name.toLowerCase().includes(q) || a.id.includes(q) || (a.externalId ?? "").toLowerCase().includes(q)),
    );
  }, [props.agents, filter, query]);

  const act = async (a: Agent, action: "token" | "deactivate" | "activate") => {
    if (action === "deactivate" && !window.confirm(`Deactivate ${a.name}? They are disconnected now and get no more offers.`)) return;
    try {
      const res = await api<{ token?: string }>(props.session.secretKey, "POST", `/v1/agents/${a.id}/${action}`, {});
      if (action === "token" && res.token) props.onToken(a, res.token);
      props.onChange();
      setError(null);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <Panel
      title="Agents"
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
          No agents yet — add one above, import with <code>POST /v1/agents/bulk</code>, or simulate a fleet.
        </p>
      ) : (
        <table className="w-full text-left text-[12px]">
          <thead className="text-[11px] text-neutral-500">
            <tr className="border-b border-white/6">
              <th className="py-1.5 font-normal">Agent</th>
              <th className="py-1.5 font-normal">Your ID</th>
              <th className="py-1.5 font-normal">Vehicle</th>
              <th className="py-1.5 font-normal">Status</th>
              <th className="py-1.5 font-normal">Agent ID</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {rows.slice(0, shown).map((a) => (
              <tr key={a.id} className="border-b border-white/4">
                <td className="py-1.5 text-neutral-100">
                  {a.name}
                  {a.phone && <span className="ml-2 text-[11px] text-neutral-500">{a.phone}</span>}
                </td>
                <td className="py-1.5 font-mono text-neutral-400">{a.externalId || "—"}</td>
                <td className="py-1.5 text-neutral-400">{a.vehicle}</td>
                <td className="py-1.5">
                  <span className={`inline-flex rounded border px-1.5 py-px text-[10px] font-medium ${STATUS_STYLE[a.status]}`}>
                    {a.status.replace("_", " ")}
                  </span>
                </td>
                <td className="py-1.5 font-mono text-[11px] text-neutral-500">{a.id}</td>
                <td className="py-1.5 text-right text-[11px]">
                  {a.active ? (
                    <>
                      <button onClick={() => act(a, "token")} className="text-neutral-400 hover:text-neutral-100">
                        New token
                      </button>
                      <button onClick={() => act(a, "deactivate")} className="ml-3 text-red-300 hover:text-red-200">
                        Deactivate
                      </button>
                    </>
                  ) : (
                    <button onClick={() => act(a, "activate")} className="text-neutral-300 hover:text-neutral-100">
                      Activate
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
