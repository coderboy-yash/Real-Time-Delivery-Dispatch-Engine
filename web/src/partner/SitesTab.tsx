import { useCallback, useEffect, useMemo, useState } from "react";
import { ApiError, api, type Session, type Site } from "./api";
import type { Job, Point } from "../live/messages";
import { SitesMap, type SitePin } from "../map/SitesMap";
import { Badge, Kpi, Panel } from "../ui/Panel";
import { Code } from "../ui/Code";

/** Partner Console → Sites: the app's fixed pickup points (restaurants,
 *  dark stores). Place them on the map; then create jobs with a siteId. */
export function SitesTab(props: { session: Session; onUnauthorized: () => void }) {
  const { session, onUnauthorized } = props;
  const [sites, setSites] = useState<Site[]>([]);
  const [showArchived, setShowArchived] = useState(false);
  const [placing, setPlacing] = useState(false);
  const [draft, setDraft] = useState<Point | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const res = await api<{ sites: Site[] }>(session.secretKey, "GET", `/v1/sites?includeArchived=${showArchived}`);
      setSites(res.sites);
      setError(null);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) onUnauthorized();
      else setError(e instanceof Error ? e.message : String(e));
    }
  }, [session.secretKey, onUnauthorized, showArchived]);

  useEffect(() => {
    void load();
    const t = window.setInterval(load, 4000);
    return () => window.clearInterval(t);
  }, [load]);

  const pins: SitePin[] = useMemo(
    () => sites.map((s) => ({ id: s.id, name: s.name, location: s.location, active: s.active, openJobs: s.stats?.openJobs ?? 0 })),
    [sites],
  );
  const active = sites.filter((s) => s.active);
  const jobsToday = sites.reduce((n, s) => n + (s.stats?.jobsToday ?? 0), 0);
  const open = sites.reduce((n, s) => n + (s.stats?.openJobs ?? 0), 0);

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-3 gap-3">
        <Kpi label="Active sites" value={String(active.length)} />
        <Kpi label="Orders from sites, 24 h" value={String(jobsToday)} />
        <Kpi label="Open orders at sites" value={String(open)} hint="Not yet delivered or cancelled" />
      </div>
      {error && <p className="text-[12px] text-amber-300">{error}</p>}

      <div className="grid grid-cols-[1fr_320px] gap-4">
        <section className="flex flex-col overflow-hidden rounded-md border border-white/8 bg-[#141414]">
          <header className="flex items-center justify-between border-b border-white/6 px-3 py-2">
            <h2 className="text-[11px] font-medium uppercase tracking-[0.08em] text-neutral-400">Your sites</h2>
            <span className="text-[11px] text-neutral-500">
              {placing ? "Click the map where the site is" : "Click a site to select it"}
            </span>
          </header>
          <div className="min-h-[380px] flex-1">
            <SitesMap
              sites={pins}
              draft={draft}
              placing={placing}
              selectedId={selected}
              onPlace={(p) => setDraft(p)}
              onSelect={setSelected}
            />
          </div>
        </section>
        <AddSite
          session={session}
          placing={placing}
          draft={draft}
          onStartPlacing={() => {
            setPlacing(true);
            setDraft(null);
          }}
          onAdded={(s) => {
            setPlacing(false);
            setDraft(null);
            setSelected(s.id);
            void load();
          }}
          onCancel={() => {
            setPlacing(false);
            setDraft(null);
          }}
        />
      </div>

      <SitesTable
        session={session}
        sites={sites}
        selected={selected}
        showArchived={showArchived}
        onShowArchived={setShowArchived}
        onSelect={setSelected}
        onChange={load}
      />
    </div>
  );
}

// ---- Add a site ---------------------------------------------------------------

function AddSite(props: {
  session: Session;
  placing: boolean;
  draft: Point | null;
  onStartPlacing: () => void;
  onAdded: (s: Site) => void;
  onCancel: () => void;
}) {
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [externalId, setExternalId] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (!props.draft) return;
    setBusy(true);
    setError(null);
    try {
      const s = await api<Site>(props.session.secretKey, "POST", "/v1/sites", {
        name,
        address,
        externalId,
        location: props.draft,
      });
      setName("");
      setAddress("");
      setExternalId("");
      props.onAdded(s);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  const input =
    "mt-1 w-full rounded border border-white/10 bg-black px-2 py-1.5 text-[12px] text-neutral-100 outline-none focus:border-red-400/60";

  if (!props.placing) {
    return (
      <Panel title="Add a site">
        <p className="text-[12px] leading-relaxed text-neutral-400">
          A site is a fixed pickup point — a restaurant, dark store or warehouse. Orders from it just send its{" "}
          <code className="text-neutral-200">siteId</code>; Dispatch Engine knows where it is.
        </p>
        <button onClick={props.onStartPlacing} className="mt-3 w-full rounded bg-red-600 py-1.5 text-[12px] font-medium text-white hover:bg-red-500">
          Place a new site on the map
        </button>
        <div className="mt-3">
          <Code label="or with the API">{`POST /v1/sites
{ "name": "Italian Darbaar",
  "address": "12th Main, Indiranagar",
  "location": { "lat": 12.9719, "lng": 77.6412 },
  "externalId": "rest-1" }`}</Code>
        </div>
      </Panel>
    );
  }

  return (
    <Panel
      title="New site"
      action={
        <button onClick={props.onCancel} className="text-[11px] text-neutral-400 hover:text-neutral-100">
          Cancel
        </button>
      }
    >
      <div className="mb-2 rounded border border-white/8 bg-black px-2 py-1.5 font-mono text-[11px]">
        {props.draft ? (
          <span className="text-neutral-200">
            {props.draft.lat.toFixed(5)}, {props.draft.lng.toFixed(5)}
          </span>
        ) : (
          <span className="text-red-300">← click the map to place it</span>
        )}
      </div>
      <label className="block text-[11px] text-neutral-400">
        Name
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Italian Darbaar" className={input} />
      </label>
      <label className="mt-2 block text-[11px] text-neutral-400">
        Address
        <input value={address} onChange={(e) => setAddress(e.target.value)} placeholder="12th Main, Indiranagar" className={input} />
      </label>
      <label className="mt-2 block text-[11px] text-neutral-400">
        Your ID for this site <span className="text-neutral-600">(optional)</span>
        <input value={externalId} onChange={(e) => setExternalId(e.target.value)} placeholder="rest-1" className={`${input} font-mono`} />
      </label>
      <button
        disabled={!name.trim() || !props.draft || busy}
        onClick={submit}
        className="mt-3 w-full rounded bg-red-600 py-1.5 text-[12px] font-medium text-white enabled:hover:bg-red-500 disabled:opacity-40"
      >
        {busy ? "Saving…" : "Save site"}
      </button>
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
    </Panel>
  );
}

// ---- The list -----------------------------------------------------------------

/** A drop 2–4 km from p, in a random direction (a plausible customer). */
function customerNear(p: Point): Point {
  const dist = 2000 + Math.random() * 2000;
  const angle = Math.random() * 2 * Math.PI;
  return {
    lat: p.lat + (dist * Math.cos(angle)) / 111_320,
    lng: p.lng + (dist * Math.sin(angle)) / (111_320 * Math.cos((p.lat * Math.PI) / 180)),
  };
}

function SitesTable(props: {
  session: Session;
  sites: Site[];
  selected: string | null;
  showArchived: boolean;
  onShowArchived: (v: boolean) => void;
  onSelect: (id: string) => void;
  onChange: () => void;
}) {
  const [message, setMessage] = useState<string | null>(null);
  const key = props.session.secretKey;

  const testOrder = async (s: Site) => {
    try {
      const job = await api<Job>(key, "POST", "/v1/jobs", { siteId: s.id, drop: customerNear(s.location), source: "console" });
      setMessage(`Order from ${s.name}: job ${job.id.slice(-12)} — ${job.status}`);
      props.onChange();
    } catch (e) {
      setMessage(e instanceof Error ? e.message : String(e));
    }
  };
  const patch = async (s: Site, body: Record<string, unknown>) => {
    try {
      await api(key, "PATCH", `/v1/sites/${s.id}`, body);
      props.onChange();
    } catch (e) {
      setMessage(e instanceof Error ? e.message : String(e));
    }
  };
  const rename = (s: Site) => {
    const name = window.prompt("New name", s.name);
    if (name && name.trim() !== s.name) void patch(s, { name });
  };

  return (
    <Panel
      title="Sites"
      action={
        <label className="flex items-center gap-1.5 text-[11px] text-neutral-400">
          <input type="checkbox" checked={props.showArchived} onChange={(e) => props.onShowArchived(e.target.checked)} className="accent-red-500" />
          Show archived
        </label>
      }
    >
      {message && <p className="mb-2 font-mono text-[11px] text-neutral-300">{message}</p>}
      {props.sites.length === 0 ? (
        <p className="text-[12px] text-neutral-500">No sites yet — place your first restaurant or store on the map.</p>
      ) : (
        <table className="w-full text-left text-[12px]">
          <thead className="text-[11px] text-neutral-500">
            <tr className="border-b border-white/6">
              <th className="py-1.5 font-normal">Site</th>
              <th className="py-1.5 font-normal">Your ID</th>
              <th className="py-1.5 font-normal">Orders 24 h</th>
              <th className="py-1.5 font-normal">Open</th>
              <th className="py-1.5 font-normal">Site ID</th>
              <th />
            </tr>
          </thead>
          <tbody>
            {props.sites.map((s) => (
              <tr
                key={s.id}
                onClick={() => props.onSelect(s.id)}
                className={`cursor-pointer border-b border-white/4 ${s.id === props.selected ? "bg-white/4" : "hover:bg-white/2"}`}
              >
                <td className="py-1.5">
                  <span className={s.active ? "text-neutral-100" : "text-neutral-500 line-through"}>{s.name}</span>
                  {!s.active && (
                    <span className="ml-2">
                      <Badge tone="neutral">archived</Badge>
                    </span>
                  )}
                  {s.address && <div className="text-[11px] text-neutral-500">{s.address}</div>}
                </td>
                <td className="py-1.5 font-mono text-neutral-400">{s.externalId || "—"}</td>
                <td className="py-1.5 font-mono text-neutral-300">{s.stats?.jobsToday ?? 0}</td>
                <td className="py-1.5 font-mono text-neutral-300">{s.stats?.openJobs ?? 0}</td>
                <td className="py-1.5 font-mono text-[11px] text-neutral-500">{s.id}</td>
                <td className="py-1.5 text-right text-[11px] whitespace-nowrap" onClick={(e) => e.stopPropagation()}>
                  {s.active ? (
                    <>
                      <button onClick={() => testOrder(s)} className="text-red-300 hover:text-red-200">
                        Test order
                      </button>
                      <button onClick={() => rename(s)} className="ml-3 text-neutral-400 hover:text-neutral-100">
                        Rename
                      </button>
                      <button onClick={() => patch(s, { active: false })} className="ml-3 text-neutral-400 hover:text-neutral-100">
                        Archive
                      </button>
                    </>
                  ) : (
                    <button onClick={() => patch(s, { active: true })} className="text-neutral-300 hover:text-neutral-100">
                      Restore
                    </button>
                  )}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      <p className="mt-2 text-[11px] text-neutral-500">
        "Test order" is the call your backend makes: <code className="text-neutral-400">POST /v1/jobs</code> with{" "}
        <code className="text-neutral-400">siteId</code> and the customer's location.
      </p>
    </Panel>
  );
}
