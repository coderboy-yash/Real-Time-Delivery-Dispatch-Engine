import type { ReactNode } from "react";
import { ApiReference } from "../docs/ApiReference";
import { RiderStreamDocs } from "../docs/RiderStream";
import { AgentsDocs, RiderAppDocs } from "../docs/Agents";
import { SitesDocs } from "../docs/Sites";
import { Code } from "../ui/Code";
import { Badge } from "../ui/Panel";

const SECTIONS = [
  { id: "quickstart", title: "Quickstart" },
  { id: "concepts", title: "Concepts" },
  { id: "authentication", title: "Authentication" },
  { id: "agents", title: "Managing agents" },
  { id: "rider-app", title: "Connecting your rider app" },
  { id: "sites", title: "Sites (pickup points)" },
  { id: "errors", title: "Errors & limits" },
  { id: "jobs-api", title: "API reference" },
  { id: "rider-stream", title: "Rider Stream API" },
] as const;

/** Integration and usage docs for platforms. */
export function Docs(props: { section: string }) {
  const section = SECTIONS.some((s) => s.id === props.section) ? props.section : "quickstart";
  return (
    <div className="flex min-h-0 flex-1">
      <nav className="w-52 shrink-0 border-r border-white/8 bg-[#050505] px-3 py-5">
        <div className="mb-2 px-2 text-[11px] uppercase tracking-wider text-neutral-500">Documentation</div>
        {SECTIONS.map((s) => (
          <a
            key={s.id}
            href={`#/docs/${s.id}`}
            className={`block rounded px-2 py-1.5 text-[13px] ${
              s.id === section ? "bg-white/7 text-neutral-50" : "text-neutral-400 hover:bg-white/4 hover:text-neutral-200"
            }`}
          >
            {s.title}
          </a>
        ))}
      </nav>
      <div className="flex-1 overflow-y-auto">
        <article className="mx-auto max-w-4xl px-8 py-7">
          {section === "quickstart" && <Quickstart />}
          {section === "concepts" && <Concepts />}
          {section === "authentication" && <Authentication />}
          {section === "agents" && (
            <>
              <H1>Managing agents</H1>
              <AgentsDocs />
            </>
          )}
          {section === "rider-app" && (
            <>
              <H1>Connecting your rider app</H1>
              <RiderAppDocs />
            </>
          )}
          {section === "sites" && (
            <>
              <H1>Sites</H1>
              <SitesDocs />
            </>
          )}
          {section === "errors" && <Errors />}
          {section === "jobs-api" && (
            <>
              <H1>API reference</H1>
              <ApiReference />
            </>
          )}
          {section === "rider-stream" && (
            <>
              <H1>Rider Stream API</H1>
              <RiderStreamDocs />
            </>
          )}
        </article>
      </div>
    </div>
  );
}

function H1(props: { children: ReactNode }) {
  return <h1 className="mb-3 text-xl font-semibold text-neutral-50">{props.children}</h1>;
}
function H2(props: { children: ReactNode }) {
  return <h2 className="mt-7 mb-2 text-[15px] font-semibold text-neutral-100">{props.children}</h2>;
}
function P(props: { children: ReactNode }) {
  return <p className="mb-3 text-[13px] leading-relaxed text-neutral-400">{props.children}</p>;
}
function C(props: { children: ReactNode }) {
  return <code className="rounded bg-white/6 px-1 py-px font-mono text-[12px] text-neutral-200">{props.children}</code>;
}

// ---- Quickstart --------------------------------------------------------------

function Quickstart() {
  return (
    <>
      <H1>Integrate Dispatch Engine in 10 minutes</H1>
      <P>
        Dispatch Engine is rider dispatch as an API. Your backend tells it what needs to go where; it finds the fastest
        available rider by real road time, offers the job, and tracks the trip to delivery. You don't run delivery,
        routing or map infrastructure yourself.
      </P>

      <H2>1. Register your app</H2>
      <P>
        Open the{" "}
        <a href="#/partner" className="text-red-300 underline underline-offset-2">
          Partner Console
        </a>{" "}
        and register an app. You get two keys — copy them right away, they are shown only once:
      </P>
      <ul className="mb-3 ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>
          <C>sk_test_…</C> <b className="text-neutral-200">secret key</b> — on your servers only. Creates jobs and
          manages your integration.
        </li>
        <li>
          <C>pk_test_…</C> <b className="text-neutral-200">publishable key</b> — safe in a browser, for live tracking.
        </li>
      </ul>
      <P>Or from the command line:</P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/apps -d '{"name": "ForkFleet"}'`}</Code>

      <H2>2. Add your riders</H2>
      <P>
        Your riders are <b className="text-neutral-200">agents</b> of your app — jobs are offered only to them. Add
        them one by one or import your list; each gets a login token for your rider app.
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/agents/bulk \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"agents": [{"externalId": "rider-17", "name": "Ravi Kumar", "vehicle": "scooter"}]}'`}</Code>
      <P>
        Your rider app connects with that token (see{" "}
        <a href="#/docs/rider-app" className="text-red-300 underline underline-offset-2">
          Connecting your rider app
        </a>
        ). No rider app yet? In the Partner Console → Agents, <b className="text-neutral-200">Simulate your fleet</b>{" "}
        drives simulated riders on real roads as your agents.
      </P>

      <H2>3. Add your restaurants or stores (optional)</H2>
      <P>
        If orders are picked up from fixed places, register each once as a{" "}
        <a href="#/docs/sites" className="text-red-300 underline underline-offset-2">
          site
        </a>{" "}
        and send its <C>siteId</C> instead of coordinates:
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/sites \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"name": "Italian Darbaar", "location": {"lat": 12.9719, "lng": 77.6412}}'
# then: POST /v1/jobs  {"siteId": "site_…", "drop": {...}}`}</Code>

      <H2>4. Create a job for an order</H2>
      <P>
        When a customer places an order, your backend creates a job: <b className="text-neutral-200">pickup</b> (the
        restaurant or store) to <b className="text-neutral-200">drop</b> (the customer). Send your order ID as the{" "}
        <C>Idempotency-Key</C>: if the request is retried after a timeout, you get the same job back instead of a
        second rider being sent.
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/jobs \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -H "Idempotency-Key: order-1042" \\
  -d '{"pickup": {"lat": 12.9716, "lng": 77.6412},
       "drop":   {"lat": 12.9352, "lng": 77.6245}}'`}</Code>
      <div className="mt-3" />
      <Code label="Node.js (18+)">{`const res = await fetch("http://localhost:8080/v1/jobs", {
  method: "POST",
  headers: {
    "Authorization": \`Bearer \${process.env.DISPATCH_SECRET_KEY}\`,
    "Idempotency-Key": order.id,
    "Content-Type": "application/json",
  },
  body: JSON.stringify({
    pickup: { lat: restaurant.lat, lng: restaurant.lng },
    drop:   { lat: order.address.lat, lng: order.address.lng },
  }),
});
const job = await res.json(); // { id, status: "SEARCHING", route: {...}, ... }`}</Code>
      <div className="mt-3" />
      <Code label="Python">{`import os, requests

job = requests.post(
    "http://localhost:8080/v1/jobs",
    headers={"Authorization": f"Bearer {os.environ['DISPATCH_SECRET_KEY']}",
             "Idempotency-Key": order_id},
    json={"pickup": {"lat": 12.9716, "lng": 77.6412},
          "drop":   {"lat": 12.9352, "lng": 77.6245}},
    timeout=5,
).json()`}</Code>
      <P>
        The response comes back immediately with <C>status: "SEARCHING"</C>, the road route and its distance and
        duration. Dispatching happens in the background.
      </P>

      <H2>5. Follow the job</H2>
      <P>Read it any time — it includes the assigned rider, the pickup ETA and a full timeline:</P>
      <Code label="curl">{`curl http://localhost:8080/v1/jobs/$JOB_ID -H "Authorization: Bearer $DISPATCH_SECRET_KEY"`}</Code>
      <Code label="response (shortened)">{`{
  "id": "01a2…",
  "status": "ASSIGNED",
  "riderId": "agt_k2m9x0q7c1v3bz",
  "pickupEtaS": 102,
  "history": [
    { "status": "SEARCHING", "detail": "job created, looking for a rider" },
    { "status": "OFFERED",   "detail": "offered to agt_k2m9x0q7c1v3bz · 1.7 min to pickup" },
    { "status": "ASSIGNED",  "detail": "agt_k2m9x0q7c1v3bz accepted · 1.7 min to pickup" }
  ]
}`}</Code>
      <P>
        Cancel before pickup with <C>POST /v1/jobs/&#123;id&#125;/cancel</C> — any rider offered or assigned the job is
        released and notified.
      </P>

      <H2>What's next</H2>
      <ul className="ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>
          <a href="#/docs/concepts" className="text-red-300">Concepts</a> — the job lifecycle and how riders are chosen.
        </li>
        <li>
          <a href="#/docs/agents" className="text-red-300">Managing agents</a> — statuses, bulk import, deactivation.
        </li>
        <li>
          <a href="#/docs/jobs-api" className="text-red-300">API reference</a> — every endpoint, generated from the
          OpenAPI spec.
        </li>
        <li>
          <a href="#/docs/rider-stream" className="text-red-300">Rider Stream API</a> — connecting your riders' app.
        </li>
      </ul>
    </>
  );
}

// ---- Concepts ----------------------------------------------------------------

function Concepts() {
  return (
    <>
      <H1>Concepts</H1>
      <H2>Apps</H2>
      <P>
        Each platform that integrates is an <b className="text-neutral-200">app</b>. Everything belongs to exactly one
        app — its jobs, agents and sites. Apps never see each other's data: another app's job, agent or site ID returns{" "}
        <C>404</C>.
      </P>

      <H2>Agents</H2>
      <P>
        An <b className="text-neutral-200">agent</b> is one of your riders. A job is offered only to agents of the app
        that created it, so platforms share the engine but never each other's fleets. Agents log in from your rider
        app with a signed token you issue through the API.
      </P>

      <H2>Jobs</H2>
      <P>
        A job moves something from a <b className="text-neutral-200">pickup</b> to a <b className="text-neutral-200">drop</b>.
        For food and grocery the pickup is a restaurant or store; for parcels it can be any address.
      </P>
      <Code label="job lifecycle">{`SEARCHING ─► OFFERED ─► ASSIGNED ─► AT_PICKUP ─► PICKED_UP ─► DELIVERED
    ▲           │
    └───────────┘  rider declined, or didn't answer within 15 s
SEARCHING, OFFERED, ASSIGNED, AT_PICKUP ─► CANCELLED   (by you)
SEARCHING ─► UNASSIGNED                                (no rider found within 5 min)`}</Code>

      <H2>Sites</H2>
      <P>
        A <b className="text-neutral-200">site</b> is one of your fixed pickup points — a restaurant, dark store or
        warehouse. A job's pickup is either a site (food, grocery) or any coordinates (parcels).
      </P>

      <H2>How a rider is chosen</H2>
      <ol className="mb-3 ml-5 list-decimal space-y-1 text-[13px] text-neutral-400">
        <li>Available riders near the pickup are found (3 km, widening to 5 and 8 km if needed).</li>
        <li>Their <b className="text-neutral-200">real road travel time</b> to the pickup is computed — not straight-line distance.</li>
        <li>
          Jobs arriving within the same ~2 seconds are assigned <b className="text-neutral-200">together</b>, minimising
          total pickup time (Hungarian algorithm). At peak hour this cuts average pickup time by ~11% in busy areas
          compared with "each job takes the nearest rider".
        </li>
        <li>The chosen rider gets an offer with 15 seconds to accept; a decline or timeout moves to the next rider.</li>
      </ol>

      <H2>Guarantees</H2>
      <ul className="ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>A rider never has two active jobs — enforced by the database, not just by code.</li>
        <li>A created job is never lost, even if a dispatch server crashes; another takes over within ~10 s.</li>
        <li>Retries with the same <C>Idempotency-Key</C> never create a second job.</li>
      </ul>
    </>
  );
}

// ---- Authentication ----------------------------------------------------------

function Authentication() {
  return (
    <>
      <H1>Authentication</H1>
      <P>
        Every API call except registering an app carries your key as a bearer token:
      </P>
      <Code label="header">{`Authorization: Bearer sk_test_...`}</Code>
      <table className="my-4 w-full text-left text-[13px]">
        <thead className="text-[11px] text-neutral-500">
          <tr className="border-b border-white/6">
            <th className="py-1.5 font-normal">Key</th>
            <th className="py-1.5 font-normal">Where it lives</th>
            <th className="py-1.5 font-normal">What it can do</th>
          </tr>
        </thead>
        <tbody className="text-neutral-300">
          <tr className="border-b border-white/4">
            <td className="py-2 font-mono">sk_test_…</td>
            <td className="py-2">Your servers (environment variable / secrets manager)</td>
            <td className="py-2">Everything for your app: create, read and cancel jobs; manage keys</td>
          </tr>
          <tr className="border-b border-white/4">
            <td className="py-2 font-mono">pk_test_…</td>
            <td className="py-2">Your website or app — safe to ship</td>
            <td className="py-2">Nothing on its own; used with a per-job tracking token for live tracking</td>
          </tr>
        </tbody>
      </table>
      <H2>Keeping keys safe</H2>
      <ul className="mb-3 ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>Keys are shown once. Dispatch Engine stores only a SHA-256 hash, so a leaked database leaks no keys.</li>
        <li>Never put a secret key in a browser or mobile app — server endpoints reject publishable keys with <C>403</C>.</li>
        <li>
          Rotate by creating a new key, deploying it, then revoking the old one in the{" "}
          <a href="#/partner" className="text-red-300">Partner Console</a> (effective within 30 s).
        </li>
      </ul>
    </>
  );
}

// ---- Errors & limits ---------------------------------------------------------

function Errors() {
  const rows: [string, string, string][] = [
    ["400", "Malformed request", "Fix the JSON body."],
    ["401", "Missing, unknown or revoked key", "Check the Authorization header."],
    ["403", "Publishable key used on a server endpoint", "Use your secret key from your backend."],
    ["404", "Not found — or belongs to another app", "Check the ID and which app's key you use."],
    ["409", "Not allowed in the job's current state", "E.g. cancelling after pickup."],
    ["422", "Invalid values", "E.g. pickup outside the service area, or pickup and drop < 200 m apart."],
    ["429", "Rate limit exceeded", "Wait for Retry-After seconds, then retry."],
  ];
  return (
    <>
      <H1>Errors & limits</H1>
      <P>
        Errors are JSON: <C>{`{"error": "human-readable message"}`}</C> with a meaningful HTTP status.
      </P>
      <table className="mb-4 w-full text-left text-[13px]">
        <tbody>
          {rows.map(([code, what, fix]) => (
            <tr key={code} className="border-b border-white/4">
              <td className="w-14 py-2 font-mono text-amber-300">{code}</td>
              <td className="py-2 text-neutral-200">{what}</td>
              <td className="py-2 text-neutral-400">{fix}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <H2>Rate limits</H2>
      <P>
        Each key may make <b className="text-neutral-200">20 requests per second</b>, with bursts up to 40. The limit is
        shared across all Dispatch Engine servers. Over the limit you get <C>429</C> and a <C>Retry-After</C> header
        (seconds).
      </P>
      <H2>Retrying safely</H2>
      <P>
        Network errors and <C>5xx</C> responses can be retried. For <C>POST /v1/jobs</C>, always send an{" "}
        <C>Idempotency-Key</C> (your order ID): a retry then returns the original job with <C>200</C> instead of creating a
        second one (<C>201</C> means it was newly created).
      </P>
      <div className="mt-4 flex gap-2">
        <Badge tone="neutral">Service area: Bengaluru (sandbox)</Badge>
      </div>
    </>
  );
}
