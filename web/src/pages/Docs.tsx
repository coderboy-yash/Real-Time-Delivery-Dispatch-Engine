import type { ReactNode } from "react";
import { ApiReference } from "../docs/ApiReference";
import { RiderStreamDocs } from "../docs/RiderStream";
import { AgentsDocs, RiderAppDocs } from "../docs/Agents";
import { Code } from "../ui/Code";
import { Badge } from "../ui/Panel";

const SECTIONS = [
  { id: "quickstart", title: "Quickstart" },
  { id: "concepts", title: "Concepts" },
  { id: "authentication", title: "Authentication" },
  { id: "agents", title: "Drivers (agents)" },
  { id: "rider-app", title: "Connecting your rider app" },
  { id: "quotes", title: "Dark stores & quotes" },
  { id: "live-ops", title: "Live ops map" },
  { id: "busy", title: "Busy riders & bad weather" },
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
              <H1>Drivers</H1>
              <AgentsDocs />
            </>
          )}
          {section === "rider-app" && (
            <>
              <H1>Connecting your rider app</H1>
              <RiderAppDocs />
            </>
          )}
          {section === "quotes" && <Quotes />}
          {section === "live-ops" && <LiveOpsDocs />}
          {section === "busy" && <BusyDocs />}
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

// ---- Busy riders & bad weather ------------------------------------------------

function BusyDocs() {
  return (
    <>
      <H1>Busy riders & bad weather</H1>
      <P>
        At lunch rush, or when it rains, there can be more orders than free riders. Dispatch Engine never drops an order
        and never gives one rider two jobs. This is what happens:
      </P>
      <ol className="mb-3 list-decimal space-y-1.5 pl-5 text-[13px] text-neutral-400">
        <li>The order is accepted at once (201) and waits for a rider.</li>
        <li>
          Every 2 seconds all waiting orders are matched together against the riders who are free. The search widens from
          3 to 5 to 8 km. Orders that have waited longest go first, so a new order never takes the rider an older one has
          been waiting for.
        </li>
        <li>When a rider finishes a delivery they are free at once and go to the order that needs them most.</li>
        <li>
          After <C>searchTimeoutS</C> (you choose, 60–1800 s, default 300) with no rider, the job becomes{" "}
          <C>UNASSIGNED</C>. Tell your customer and don't charge them.
        </li>
      </ol>
      <Code label="your backend">{`curl -X POST http://localhost:8080/v1/jobs -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"pickup":{…},"drop":{…},"searchTimeoutS":480}'   # food: wait up to 8 min`}</Code>
      <H2>What your customer sees</H2>
      <P>
        On the hosted tracking page: "Finding a delivery partner" at first; after 90 seconds, "All delivery partners
        nearby are busy right now — we're still trying, for up to N more min"; and if time runs out, "No delivery partner
        available — your order wasn't sent out". On your live ops board, the order is flagged "No rider for N min" after
        2 minutes.
      </P>
      <H2>Before the order: quotes</H2>
      <P>
        <C>POST /v1/quotes</C> says if any of your riders are free near the pickup (<C>deliverable</C>). If none are,
        warn the customer or pause ordering instead of taking orders that will time out.
      </P>
      <H2>Rain and traffic</H2>
      <P>
        Road times come from OpenStreetMap, which knows nothing about weather or jams. In bad conditions the engine's
        operator sets <b className="text-neutral-200">rain</b> (×1.3) or <b className="text-neutral-200">heavy rain</b>{" "}
        (×1.6): pickup ETAs in offers, quotes, customers' ETAs, late alerts and <C>searchTimeoutS</C> are all stretched by
        that factor. Customers see a rain notice when tracking; quotes return <C>"conditions": "rain"</C>; the live ops
        board shows a banner.
      </P>
    </>
  );
}

// ---- Live ops map ------------------------------------------------------------

function LiveOpsDocs() {
  return (
    <>
      <H1>Live ops map</H1>
      <P>
        Give your operations staff one live board of all your riders and orders, without building a map. Dispatch
        Engine hosts it; you embed it in your admin. It shows only your app's riders and orders, and it is read-only.
      </P>
      <H2>1. Your backend asks for a link</H2>
      <Code label="your backend">{`curl -X POST http://localhost:8080/v1/ops/link -H "Authorization: Bearer $DISPATCH_SECRET_KEY"
# {"token":"ot_…","url":"http://localhost:5173/ops.html#ot_…","expiresAt":"…"}`}</Code>
      <P>
        The link works for 12 hours (about a shift). Reuse it and ask for a new one when it has an hour or less left.
        Only your staff admin should receive it: anyone holding it sees your live board until it expires.
      </P>
      <H2>2. Your admin embeds it</H2>
      <Code label="your admin page">{`<iframe src="http://localhost:5173/ops.html?accent=e0261b#ot_…" style="width:100%;height:80vh;border:0"></iframe>`}</Code>
      <P>
        <C>accent</C> is your brand colour (hex, no #). The token sits after <C>#</C>, so it is never sent in requests or
        Referer headers.
      </P>
      <H2>What it shows</H2>
      <P>
        Every rider online (free, offered a job, on a delivery) with the name and vehicle from their token; every live
        order with its stage, pickup and customer, the rider and a line to where they are heading; counts of free and
        busy riders, orders still finding a rider, and orders delivered or failed in the last hour. It refreshes every 3
        seconds. Staff can filter by stage and search by order number, store, customer or rider. The data comes from{" "}
        <C>GET /v1/ops/{"{token}"}</C>, which you can also call yourself to build your own board.
      </P>
      <H2>Needs attention</H2>
      <P>
        Orders that need a person come first, marked in red on the list and the map; the browser tab shows how many
        (e.g. <C>(2) Live ops</C>). They are judged against the engine's own estimates, so you send nothing extra:
      </P>
      <ul className="mb-3 list-disc space-y-1 pl-5 text-[13px] text-neutral-400">
        <li>
          <C>no_rider</C>: no rider has taken it for 2 minutes
        </li>
        <li>
          <C>late_to_pickup</C>: the rider is 5+ minutes past their pickup ETA
        </li>
        <li>
          <C>long_wait_pickup</C>: the rider has waited 10+ minutes at the pickup (is the order ready?)
        </li>
        <li>
          <C>late_to_customer</C>: 5+ minutes over the road time from pickup to customer
        </li>
      </ul>
      <P>
        Each order in <C>GET /v1/ops/{"{token}"}</C> carries <C>alert</C> and <C>alertS</C> (how far over, in seconds).
      </P>
      <P>
        Names on the board are what you send with each job: <C>pickup.name</C> (restaurant or store),{" "}
        <C>drop.name</C> and <C>drop.ref</C> (your order number).
      </P>
    </>
  );
}

// ---- Quickstart --------------------------------------------------------------

function Quickstart() {
  return (
    <>
      <H1>Integrate Dispatch Engine in 10 minutes</H1>
      <P>
        Dispatch Engine is rider dispatch as an API. Your backend says what needs to go where; the engine finds the
        fastest available driver by real road time, offers the job, and tracks it to delivery — and shows your
        customer a live map. You keep your restaurants, drivers and customers in your own systems: the engine{" "}
        <b className="text-neutral-200">stores no master data</b>, only the deliveries in progress.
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
          <C>sk_test_…</C> <b className="text-neutral-200">secret key</b> — on your servers only.
        </li>
        <li>
          <C>pk_test_…</C> <b className="text-neutral-200">publishable key</b> — safe in a browser.
        </li>
      </ul>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/apps -d '{"name": "BiteRush"}'`}</Code>

      <H2>2. Log your drivers in</H2>
      <P>
        When one of your drivers starts a shift, your backend asks for a login token for <b className="text-neutral-200">your</b>{" "}
        driver ID, with how to show them to customers. The details travel inside the signed token; nothing is stored.
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/agents/rider-17/token \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"name": "Ravi Kumar", "vehicle": "scooter"}'
# -> { "agentId": "rider-17", "token": "at_…", "expiresAt": "…" }`}</Code>
      <P>
        Your rider app connects to the Rider Stream with that token (see{" "}
        <a href="#/docs/rider-app" className="text-red-300 underline underline-offset-2">
          Connecting your rider app
        </a>
        ). No rider app yet? Partner Console → Agents → <b className="text-neutral-200">Simulate your fleet</b>.
      </P>

      <H2>3. Create a job for each order</H2>
      <P>
        Pickup (your restaurant or store) and drop (your customer), with your own names and IDs if you like — names
        are shown to the customer, refs come back to you. Send your order ID as the <C>Idempotency-Key</C>: a retried
        request returns the same job instead of sending a second driver.
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/jobs \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -H "Idempotency-Key: order-1042" \\
  -d '{"pickup": {"lat": 12.9719, "lng": 77.6412, "name": "Italian Darbaar", "ref": "rest-1"},
       "drop":   {"lat": 12.9352, "lng": 77.6245, "name": "Home"}}'`}</Code>
      <div className="mt-3" />
      <Code label="Node.js (18+)">{`const job = await fetch("http://localhost:8080/v1/jobs", {
  method: "POST",
  headers: {
    "Authorization": \`Bearer \${process.env.DISPATCH_SECRET_KEY}\`,
    "Idempotency-Key": order.id,
    "Content-Type": "application/json",
  },
  body: JSON.stringify({
    pickup: { ...restaurant.location, name: restaurant.name, ref: restaurant.id },
    drop:   { ...order.address.location, name: order.address.label },
  }),
}).then((r) => r.json()); // { id, status: "SEARCHING", route: {...}, ... }`}</Code>

      <H2>4. Show your customer the live delivery</H2>
      <P>Ask for a tracking link for the job, and put the widget on your order page. The map, driver and ETA are ours:</P>
      <Code label="your backend">{`curl -X POST http://localhost:8080/v1/jobs/$JOB_ID/tracking -H "Authorization: Bearer $DISPATCH_SECRET_KEY"
# -> { "token": "tt_…", "url": "http://localhost:5173/track.html#tt_…" }`}</Code>
      <div className="mt-3" />
      <Code label="your order page">{`<script src="http://localhost:5173/embed/dispatch-tracking.js" defer></script>
<dispatch-tracking token="tt_…" accent="0f766e"></dispatch-tracking>`}</Code>

      <H2>5. Follow the job from your backend</H2>
      <Code label="curl">{`curl http://localhost:8080/v1/jobs/$JOB_ID -H "Authorization: Bearer $DISPATCH_SECRET_KEY"`}</Code>
      <Code label="response (shortened)">{`{
  "id": "01a2…",
  "status": "ASSIGNED",
  "riderId": "rider-17",          // your driver ID
  "pickupEtaS": 102,
  "pickup": { "lat": 12.9719, "lng": 77.6412, "name": "Italian Darbaar", "ref": "rest-1" },
  "history": [
    { "status": "SEARCHING", "detail": "job created, looking for a rider" },
    { "status": "ASSIGNED",  "detail": "… accepted · 1.7 min to pickup" }
  ]
}`}</Code>
      <P>
        Cancel before pickup with <C>POST /v1/jobs/&#123;id&#125;/cancel</C>. Finished jobs are deleted after 7 days —
        keep your own order history.
      </P>

      <H2>What's next</H2>
      <ul className="ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>
          <a href="#/docs/concepts" className="text-red-300">Concepts</a> — what the engine stores, job lifecycle, how drivers are chosen.
        </li>
        <li>
          <a href="#/docs/agents" className="text-red-300">Drivers</a> — tokens, live status, blocking.
        </li>
        <li>
          <a href="#/docs/jobs-api" className="text-red-300">API reference</a> — every endpoint, from the OpenAPI spec.
        </li>
      </ul>
      <P>
        See it all working together:{" "}
        <a href="http://localhost:5175" className="text-red-300 underline underline-offset-2">
          BiteRush
        </a>
        , a demo food-delivery site built on these calls.
      </P>
    </>
  );
}

// ---- Concepts ----------------------------------------------------------------

function Concepts() {
  return (
    <>
      <H1>Concepts</H1>
      <H2>What Dispatch Engine stores — and doesn't</H2>
      <P>
        The engine is only an engine. Your restaurants, stores, menus, customers and drivers live in your systems; you
        send what a delivery needs with each request.
      </P>
      <table className="mb-3 w-full text-left text-[12px]">
        <tbody className="text-neutral-300">
          {[
            ["Restaurant / store", "Not stored", "Sent as the job's pickup: coordinates, name, your ref"],
            ["Customer", "Not stored", "Sent as the job's drop: coordinates, optional label"],
            ["Driver", "Not stored", "Your driver ID, name and vehicle travel inside their signed token; while online the engine holds their live position (expires)"],
            ["Job", "While active + 7 days", "Needed to dispatch safely: retries, failover, no double assignment. Then deleted"],
            ["Your app and keys", "Stored", "Keys as hashes only"],
          ].map(([what, kept, how]) => (
            <tr key={what} className="border-b border-white/4 align-top">
              <td className="w-40 py-1.5 font-medium text-neutral-200">{what}</td>
              <td className="w-40 py-1.5 text-red-300">{kept}</td>
              <td className="py-1.5 text-neutral-400">{how}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <H2>Apps</H2>
      <P>
        Each platform that integrates is an <b className="text-neutral-200">app</b>. Its jobs and drivers are isolated:
        a job is offered only to the same app's drivers, and another app's job ID returns <C>404</C>. Driver IDs are
        yours — two platforms may both have a driver "17"; they are different drivers.
      </P>

      <H2>Jobs</H2>
      <P>
        A job moves something from a <b className="text-neutral-200">pickup</b> to a <b className="text-neutral-200">drop</b>.
      </P>
      <Code label="job lifecycle">{`SEARCHING ─► OFFERED ─► ASSIGNED ─► AT_PICKUP ─► PICKED_UP ─► DELIVERED
    ▲           │
    └───────────┘  driver declined, or didn't answer within 15 s
SEARCHING, OFFERED, ASSIGNED, AT_PICKUP ─► CANCELLED   (by you)
SEARCHING ─► UNASSIGNED                                (no driver found within 5 min)`}</Code>

      <H2>How a driver is chosen</H2>
      <ol className="mb-3 ml-5 list-decimal space-y-1 text-[13px] text-neutral-400">
        <li>Your available drivers near the pickup are found (3 km, widening to 5 and 8 km if needed).</li>
        <li>Their <b className="text-neutral-200">real road travel time</b> to the pickup is computed — not straight-line distance.</li>
        <li>
          Jobs arriving within the same ~2 seconds are assigned <b className="text-neutral-200">together</b>, minimising
          total pickup time (Hungarian algorithm) — about 11% faster pickups in busy areas than "nearest driver first".
        </li>
        <li>The chosen driver gets an offer with 15 seconds to accept; a decline or timeout moves to the next driver.</li>
      </ol>

      <H2>Guarantees</H2>
      <ul className="ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>A driver never has two active jobs — enforced by the database, not just by code.</li>
        <li>A created job is never lost, even if a dispatch server crashes; another takes over within ~10 s.</li>
        <li>Retries with the same <C>Idempotency-Key</C> never create a second job.</li>
      </ul>
    </>
  );
}

// ---- Dark stores & quotes ----------------------------------------------------

function Quotes() {
  return (
    <>
      <H1>Dark stores & quotes</H1>
      <P>
        Quick-commerce apps keep stock in small warehouses — dark stores — and show customers products and a delivery
        time, never a store. Dispatch Engine already delivers from any pickup; the one thing such an app needs before the
        order is a <b className="text-neutral-200">quote</b>: from each nearby store, how soon could a delivery reach this
        customer right now, with my riders?
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/quotes \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"drop": {"lat": 12.9105, "lng": 77.638},
       "pickups": [{"lat": 12.9128, "lng": 77.6389, "ref": "store-hsr"},
                   {"lat": 12.9345, "lng": 77.6229, "ref": "store-koramangala"}]}'`}</Code>
      <div className="mt-3" />
      <Code label="response (fastest deliverable first)">{`{ "quotes": [
  { "ref": "store-hsr", "ridersNearby": 3, "pickupEtaS": 40, "tripS": 210, "etaS": 250, "deliverable": true },
  { "ref": "store-koramangala", "ridersNearby": 2, "pickupEtaS": 95, "tripS": 540, "etaS": 635, "deliverable": true }
]}`}</Code>
      <H2>How it is computed</H2>
      <ul className="mb-3 ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>Your free riders within 5 km of each pickup (another platform's riders never count).</li>
        <li>One road-time matrix: those riders to each pickup; the fastest gives <C>pickupEtaS</C>.</li>
        <li>One more: each pickup to the customer, <C>tripS</C>. <C>etaS</C> is the sum.</li>
        <li>If routing is unavailable, straight-line estimates are used and <C>estimated</C> is true.</li>
        <li>Nothing is stored — stores, stock and products stay in your system.</li>
      </ul>
      <H2>The usual flow</H2>
      <ol className="mb-3 ml-5 list-decimal space-y-1 text-[13px] text-neutral-400">
        <li>Customer sets an address: quote the stores within your serving radius, take the fastest that is deliverable, add your packing time — that is the "delivery in N minutes" you show.</li>
        <li>Show that store's stock as the catalogue.</li>
        <li>At checkout, quote again and take the fastest store that has every item; create the job with that store as the pickup (name it with your brand, not the store, if customers shouldn't see it).</li>
        <li>Keep riders based at each store (their home zone): the nearest free rider is usually already outside.</li>
      </ol>
      <P>
        See it working in{" "}
        <a href="http://localhost:5176" className="text-red-300 underline underline-offset-2">
          OrderNow
        </a>
        , a demo 10-minute grocery app built this way.
      </P>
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
        Each key may make <b className="text-neutral-200">100 requests per second</b>, with bursts up to 200. The limit is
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
