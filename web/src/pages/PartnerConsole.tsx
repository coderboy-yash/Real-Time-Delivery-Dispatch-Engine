import { useCallback, useEffect, useState } from "react";
import { ApiError, api, loadSession, saveSession, type App, type KeyInfo, type NewKeys, type Session, type Site } from "../partner/api";
import type { Job } from "../live/messages";
import { StatusChip } from "../panels/JobsPanel";
import { Code, SecretValue } from "../ui/Code";
import { Badge, Panel } from "../ui/Panel";
import { AgentsTab } from "../partner/AgentsTab";
import { SitesTab } from "../partner/SitesTab";

type Tab = "overview" | "agents" | "sites";
const TABS: { id: Tab; label: string }[] = [
  { id: "overview", label: "Overview" },
  { id: "agents", label: "Agents" },
  { id: "sites", label: "Sites" },
];

/** The Partner Console: where a delivery platform registers its app, gets
 *  its keys and manages its integration. */
export function PartnerConsole(props: { tab: string }) {
  const tab: Tab = TABS.some((t) => t.id === props.tab) ? (props.tab as Tab) : "overview";
  const [session, setSession] = useState<Session | null>(loadSession);
  const [justCreated, setJustCreated] = useState<{ app: App; keys: NewKeys } | null>(null);

  const signIn = (s: Session) => {
    saveSession(s);
    setSession(s);
  };
  const signOut = () => {
    saveSession(null);
    setSession(null);
    setJustCreated(null);
  };

  return (
    <div className="flex-1 overflow-y-auto">
      <div className="mx-auto max-w-5xl space-y-4 px-6 py-6">
        {justCreated ? (
          <KeysReveal
            created={justCreated}
            onDone={() => {
              signIn({ appId: justCreated.app.id, appName: justCreated.app.name, secretKey: justCreated.keys.secretKey });
              setJustCreated(null);
            }}
          />
        ) : session ? (
          <AppDashboard session={session} tab={tab} onSignOut={signOut} />
        ) : (
          <Welcome onCreated={setJustCreated} onSignIn={signIn} />
        )}
      </div>
    </div>
  );
}

// ---- Sign up / sign in -------------------------------------------------------

function Welcome(props: { onCreated: (c: { app: App; keys: NewKeys }) => void; onSignIn: (s: Session) => void }) {
  return (
    <>
      <section>
        <h2 className="text-lg font-semibold text-neutral-50">Integrate Dispatch Engine into your app</h2>
        <p className="mt-1 max-w-2xl text-[13px] leading-relaxed text-neutral-400">
          Register your delivery platform to get API keys. Your backend creates delivery jobs with a secret key; Dispatch
          Engine finds the fastest rider by road time, offers the job, and tracks it to delivery — no delivery or map
          infrastructure of your own. See the{" "}
          <a href="#/docs/quickstart" className="text-red-300 underline underline-offset-2">
            quickstart
          </a>
          .
        </p>
      </section>
      <div className="grid grid-cols-2 gap-4">
        <SignUp onCreated={props.onCreated} />
        <SignIn onSignIn={props.onSignIn} />
      </div>
    </>
  );
}

function SignUp(props: { onCreated: (c: { app: App; keys: NewKeys }) => void }) {
  const [name, setName] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setBusy(true);
    setError(null);
    try {
      const res = await api<{ app: App; keys: NewKeys }>(null, "POST", "/v1/apps", { name, kind: "delivery" });
      props.onCreated(res);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Panel title="Register a new app">
      <label className="block text-[12px] text-neutral-400">
        App name
        <input
          value={name}
          onChange={(e) => setName(e.target.value)}
          placeholder="e.g. ForkFleet"
          className="mt-1 w-full rounded border border-white/10 bg-black px-2 py-1.5 text-[13px] text-neutral-100 outline-none focus:border-red-400/60"
        />
      </label>
      <div className="mt-3 flex items-center gap-2 text-[12px] text-neutral-400">
        Type <Badge tone="live">Delivery</Badge>
        <span className="text-neutral-500">· food, grocery, parcels</span>
      </div>
      <button
        disabled={!name.trim() || busy}
        onClick={submit}
        className="mt-4 w-full rounded bg-red-600 py-2 text-[13px] font-medium text-white enabled:hover:bg-red-500 disabled:opacity-40"
      >
        {busy ? "Registering…" : "Register app"}
      </button>
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
    </Panel>
  );
}

function SignIn(props: { onSignIn: (s: Session) => void }) {
  const [key, setKey] = useState("");
  const [error, setError] = useState<string | null>(null);

  const submit = async () => {
    setError(null);
    try {
      const me = await api<{ app: App }>(key.trim(), "GET", "/v1/app");
      props.onSignIn({ appId: me.app.id, appName: me.app.name, secretKey: key.trim() });
    } catch (e) {
      setError(e instanceof ApiError && e.status === 401 ? "That key is not valid or was revoked." : String(e));
    }
  };

  return (
    <Panel title="Sign in to an existing app">
      <label className="block text-[12px] text-neutral-400">
        Secret key
        <input
          value={key}
          onChange={(e) => setKey(e.target.value)}
          placeholder="sk_test_…"
          type="password"
          className="mt-1 w-full rounded border border-white/10 bg-black px-2 py-1.5 font-mono text-[12px] text-neutral-100 outline-none focus:border-red-400/60"
        />
      </label>
      <button
        disabled={!key.startsWith("sk_")}
        onClick={submit}
        className="mt-4 w-full rounded border border-white/15 py-2 text-[13px] text-neutral-200 enabled:hover:bg-white/5 disabled:opacity-40"
      >
        Sign in
      </button>
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
      <p className="mt-3 text-[11px] leading-relaxed text-neutral-500">
        Sandbox shortcut: the console uses your secret key for this browser tab only. A production dashboard would use
        user accounts instead.
      </p>
    </Panel>
  );
}

function KeysReveal(props: { created: { app: App; keys: NewKeys }; onDone: () => void }) {
  const [stored, setStored] = useState(false);
  const { app, keys } = props.created;
  return (
    <Panel title="Your app is registered" action={<Badge tone="live">{app.id}</Badge>}>
      <p className="mb-3 text-[13px] text-neutral-300">
        <b className="text-neutral-50">{app.name}</b> is ready. Copy your keys now —{" "}
        <b className="text-red-300">they are shown only once</b>; Dispatch Engine stores only a hash.
      </p>
      <div className="space-y-3">
        <div>
          <div className="mb-1 flex items-center gap-2 text-[12px] text-neutral-300">
            Secret key <span className="text-neutral-500">· server-side only: create jobs, manage agents and sites</span>
          </div>
          <SecretValue value={keys.secretKey} />
        </div>
        <div>
          <div className="mb-1 flex items-center gap-2 text-[12px] text-neutral-300">
            Publishable key <span className="text-neutral-500">· safe in browsers, for live tracking (with a per-job token)</span>
          </div>
          <SecretValue value={keys.publishableKey} reveal />
        </div>
      </div>
      <label className="mt-4 flex items-center gap-2 text-[12px] text-neutral-300">
        <input type="checkbox" checked={stored} onChange={(e) => setStored(e.target.checked)} className="accent-red-500" />
        I have stored my secret key somewhere safe
      </label>
      <button
        disabled={!stored}
        onClick={props.onDone}
        className="mt-3 rounded bg-red-600 px-4 py-2 text-[13px] font-medium text-white enabled:hover:bg-red-500 disabled:opacity-40"
      >
        Continue to the dashboard
      </button>
    </Panel>
  );
}

// ---- Dashboard ---------------------------------------------------------------

function AppDashboard(props: { session: Session; tab: Tab; onSignOut: () => void }) {
  const { session } = props;
  const [app, setApp] = useState<App | null>(null);
  const [keys, setKeys] = useState<KeyInfo[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [siteNames, setSiteNames] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const me = await api<{ app: App; keys: KeyInfo[] }>(session.secretKey, "GET", "/v1/app");
      setApp(me.app);
      setKeys(me.keys);
      const list = await api<{ jobs: Job[] }>(session.secretKey, "GET", "/v1/jobs?limit=50");
      setJobs(list.jobs);
      const s = await api<{ sites: Site[] }>(session.secretKey, "GET", "/v1/sites?includeArchived=true");
      setSiteNames(Object.fromEntries(s.sites.map((x) => [x.id, x.name])));
      setError(null);
    } catch (e) {
      if (e instanceof ApiError && e.status === 401) props.onSignOut();
      else setError(String(e));
    }
  }, [session.secretKey, props]);

  useEffect(() => {
    if (props.tab !== "overview") return;
    void load();
    const t = window.setInterval(load, 3000);
    return () => window.clearInterval(t);
  }, [load, props.tab]);

  return (
    <>
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-lg font-semibold text-neutral-50">{app?.name ?? session.appName}</h2>
          <p className="font-mono text-[12px] text-neutral-500">
            {session.appId} · {app?.kind ?? "delivery"} · sandbox
          </p>
        </div>
        <button onClick={props.onSignOut} className="rounded border border-white/15 px-3 py-1.5 text-[12px] text-neutral-300 hover:bg-white/5">
          Sign out
        </button>
      </div>
      <nav className="flex gap-1 border-b border-white/8">
        {TABS.map((t) => (
          <a
            key={t.id}
            href={`#/partner/${t.id}`}
            className={`-mb-px border-b-2 px-3 py-2 text-[13px] ${
              props.tab === t.id ? "border-red-500 text-neutral-50" : "border-transparent text-neutral-400 hover:text-neutral-200"
            }`}
          >
            {t.label}
          </a>
        ))}
      </nav>
      {error && <p className="text-[12px] text-amber-300">{error}</p>}

      {props.tab === "agents" ? (
        <AgentsTab session={session} onUnauthorized={props.onSignOut} />
      ) : props.tab === "sites" ? (
        <SitesTab session={session} onUnauthorized={props.onSignOut} />
      ) : (
        <>
          <KeysPanel session={session} keys={keys} onChange={load} />
          <TestJob session={session} onCreated={load} />
          <JobsTable jobs={jobs} siteNames={siteNames} />
        </>
      )}
    </>
  );
}

function KeysPanel(props: { session: Session; keys: KeyInfo[]; onChange: () => void }) {
  const [error, setError] = useState<string | null>(null);
  const revoke = async (id: string) => {
    if (!window.confirm("Revoke this key? Anything using it stops working within 30 seconds.")) return;
    try {
      await api(props.session.secretKey, "POST", `/v1/keys/${id}/revoke`, {});
      props.onChange();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };
  const current = props.session.secretKey.slice(0, 12);

  return (
    <Panel title="API keys" action={<a href="#/docs/authentication" className="text-[11px] text-red-300">How keys work →</a>}>
      <table className="w-full text-left text-[12px]">
        <thead className="text-[11px] text-neutral-500">
          <tr className="border-b border-white/6">
            <th className="py-1.5 font-normal">Key</th>
            <th className="py-1.5 font-normal">Type</th>
            <th className="py-1.5 font-normal">Created</th>
            <th className="py-1.5 font-normal">Status</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {props.keys.map((k) => {
            const isCurrent = k.prefix === current;
            return (
              <tr key={k.id} className="border-b border-white/4">
                <td className="py-2 font-mono text-neutral-200">{k.prefix}…</td>
                <td className="py-2 text-neutral-400">{k.kind}</td>
                <td className="py-2 text-neutral-500">{new Date(k.createdAt).toLocaleString("en-IN")}</td>
                <td className="py-2">{k.revokedAt ? <Badge tone="down">revoked</Badge> : <Badge tone="live">active</Badge>}</td>
                <td className="py-2 text-right">
                  {!k.revokedAt &&
                    (isCurrent ? (
                      <span className="text-[11px] text-neutral-500">signed in with this key</span>
                    ) : (
                      <button onClick={() => revoke(k.id)} className="text-[11px] text-red-300 hover:text-red-200">
                        Revoke
                      </button>
                    ))}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
      {error && <p className="mt-2 text-[12px] text-amber-300">{error}</p>}
    </Panel>
  );
}

const TEST_JOB = { pickup: { lat: 12.9716, lng: 77.6412 }, drop: { lat: 12.9352, lng: 77.6245 } };

function TestJob(props: { session: Session; onCreated: () => void }) {
  const [result, setResult] = useState<string | null>(null);
  const create = async () => {
    try {
      const job = await api<Job>(props.session.secretKey, "POST", "/v1/jobs", TEST_JOB);
      setResult(`Created job ${job.id} — ${job.status}`);
      props.onCreated();
    } catch (e) {
      setResult(e instanceof Error ? e.message : String(e));
    }
  };
  return (
    <Panel title="Try the API">
      <p className="mb-2 text-[12px] text-neutral-400">
        This is the call your backend makes for every order: pickup (restaurant) → drop (customer).
      </p>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/jobs \\
  -H "Authorization: Bearer ${props.session.secretKey.slice(0, 12)}…" \\
  -H "Idempotency-Key: order-1042" \\
  -d '${JSON.stringify(TEST_JOB)}'`}</Code>
      <div className="mt-2 flex items-center gap-3">
        <button onClick={create} className="rounded bg-red-600 px-3 py-1.5 text-[12px] font-medium text-white hover:bg-red-500">
          Send a test job
        </button>
        {result && <span className="font-mono text-[11px] text-neutral-300">{result}</span>}
      </div>
    </Panel>
  );
}

function JobsTable(props: { jobs: Job[]; siteNames: Record<string, string> }) {
  return (
    <Panel title="Your jobs" action={<span className="text-[11px] text-neutral-500">only this app's jobs · refreshes every 3 s</span>}>
      {props.jobs.length === 0 ? (
        <p className="text-[12px] text-neutral-500">No jobs yet — send a test job above, or call POST /v1/jobs from your backend.</p>
      ) : (
        <table className="w-full text-left text-[12px]">
          <thead className="text-[11px] text-neutral-500">
            <tr className="border-b border-white/6">
              <th className="py-1.5 font-normal">Job</th>
              <th className="py-1.5 font-normal">From</th>
              <th className="py-1.5 font-normal">Status</th>
              <th className="py-1.5 font-normal">Rider</th>
              <th className="py-1.5 font-normal">Pickup ETA</th>
              <th className="py-1.5 font-normal">Created</th>
            </tr>
          </thead>
          <tbody>
            {props.jobs.map((j) => (
              <tr key={j.id} className="border-b border-white/4">
                <td className="py-2 font-mono text-neutral-300">{j.id.slice(-12)}</td>
                <td className="py-2 text-neutral-300">
                  {j.siteId ? (props.siteNames[j.siteId] ?? j.siteId) : <span className="text-neutral-500">address</span>}
                </td>
                <td className="py-2">
                  <StatusChip status={j.status} />
                </td>
                <td className="py-2 font-mono text-neutral-400">{j.riderId ?? "—"}</td>
                <td className="py-2 text-neutral-400">{j.pickupEtaS ? `${(j.pickupEtaS / 60).toFixed(1)} min` : "—"}</td>
                <td className="py-2 text-neutral-500">{new Date(j.createdAt).toLocaleTimeString("en-IN")}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </Panel>
  );
}
