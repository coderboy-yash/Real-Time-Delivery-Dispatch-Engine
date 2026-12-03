import type { ReactNode } from "react";
import { Code } from "../ui/Code";

function H2(props: { children: ReactNode }) {
  return <h2 className="mt-7 mb-2 text-[15px] font-semibold text-neutral-100">{props.children}</h2>;
}
function P(props: { children: ReactNode }) {
  return <p className="mb-3 text-[13px] leading-relaxed text-neutral-400">{props.children}</p>;
}
function C(props: { children: ReactNode }) {
  return <code className="rounded bg-white/6 px-1 py-px font-mono text-[12px] text-neutral-200">{props.children}</code>;
}

/** Docs: managing an app's agents (its riders). */
export function AgentsDocs() {
  return (
    <>
      <P>
        Agents are <b className="text-neutral-200">your riders</b>. Dispatch Engine offers your jobs only to your own
        agents — never to another platform's, however close they are — and another app can't see, change or even
        confirm the existence of yours.
      </P>

      <H2>Add agents</H2>
      <P>
        One at a time from your onboarding flow, or from the{" "}
        <a href="#/partner/agents" className="text-red-300 underline underline-offset-2">
          Partner Console
        </a>
        . The response carries the agent's <b className="text-neutral-200">login token</b>, shown once: hand it to that
        agent's rider app.
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/agents \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"name": "Ravi Kumar", "phone": "+91 90000 00001",
       "vehicle": "scooter", "externalId": "rider-17"}'`}</Code>
      <div className="mt-3" />
      <Code label="response">{`{
  "id": "agt_k2m9x0q7c1v3bz",      // also the riderId on your jobs
  "externalId": "rider-17",        // your own ID, unique within your app
  "name": "Ravi Kumar",
  "vehicle": "scooter",
  "active": true,
  "status": "offline",
  "token": "at_eyJhIjoiYXBwXz…"    // shown once
}`}</Code>

      <H2>Import or sync your rider list</H2>
      <P>
        Already have riders in your own system? Upsert up to 500 per call, matched on <C>externalId</C>: new ones are
        created, existing ones updated, and each comes back with a fresh token. Safe to re-run — nothing is duplicated.
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/agents/bulk \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"agents": [
        {"externalId": "rider-17", "name": "Ravi Kumar", "vehicle": "scooter"},
        {"externalId": "rider-18", "name": "Asha N.",    "vehicle": "bicycle"}
      ]}'`}</Code>

      <H2>See who is online</H2>
      <P>
        <C>GET /v1/agents</C> returns every agent with a live <C>status</C> and <C>position</C>, plus counts per
        status:
      </P>
      <table className="mb-3 w-full text-left text-[12px]">
        <tbody className="text-neutral-300">
          {[
            ["offline", "Not connected, or silent for 30 s."],
            ["available", "Connected and free: can be offered jobs."],
            ["offered", "Has an offer to answer (15 s)."],
            ["on_job", "Doing one of your deliveries."],
            ["deactivated", "Blocked by you."],
          ].map(([s, d]) => (
            <tr key={s} className="border-b border-white/4">
              <td className="w-32 py-1.5 font-mono text-neutral-200">{s}</td>
              <td className="py-1.5 text-neutral-400">{d}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <H2>Deactivate instantly</H2>
      <P>
        <C>POST /v1/agents/&#123;id&#125;/deactivate</C> takes effect within a second: the agent's open connection is
        closed, all its tokens stop working, and it gets no more offers. <C>/activate</C> reverses it. Lost phone? Issue a
        new token with <C>POST /v1/agents/&#123;id&#125;/token</C> (older tokens stay valid until they expire — deactivate
        to block them all).
      </P>

      <H2>How isolation is enforced</H2>
      <ul className="ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>
          The token is signed by Dispatch Engine and names the app and the agent; a rider app cannot claim to be someone
          else, and changing one character breaks the signature.
        </li>
        <li>
          Live positions are indexed per app, so the search for riders near a job's pickup only ever looks at the job's
          own app.
        </li>
        <li>Every API call is scoped to the calling key's app: another app's agent ID returns 404.</li>
      </ul>
    </>
  );
}

const GO_CLIENT = `conn, _ := grpc.NewClient("127.0.0.1:9090",
    grpc.WithTransportCredentials(insecure.NewCredentials()))
stream, _ := riderv1.NewRiderServiceClient(conn).Connect(ctx)

// 1. Log in: the token your backend got from POST /v1/agents.
stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{
    Hello: &riderv1.Hello{AgentToken: token}}})

// 2. Report position every 2–5 s while on shift.
stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Location{
    Location: &riderv1.LocationUpdate{
        Position:   &geov1.LatLng{Lat: 12.9716, Lng: 77.5946},
        RecordedAt: timestamppb.Now(),
    }}})

// 3. Offers arrive on the same stream.
for {
    msg, err := stream.Recv()
    if err != nil {
        switch status.Code(err) {
        case codes.Unauthenticated:  // token expired or invalid: get a new one
        case codes.PermissionDenied: // deactivated by the platform: stop
        default:                     // UNAVAILABLE etc.: reconnect with backoff
        }
        return err
    }
    if offer := msg.GetOffer(); offer != nil {
        stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_OfferAnswer{
            OfferAnswer: &riderv1.OfferAnswer{OfferId: offer.GetOfferId(), Accepted: true}}})
    }
}`;

/** Docs: how a platform's rider app logs in and connects. */
export function RiderAppDocs() {
  return (
    <>
      <P>
        Your rider app keeps one stream open to Dispatch Engine while the rider is on shift: it sends location, and
        receives job offers. It logs in with the agent's token — Dispatch Engine never sees your riders' passwords, and
        you stay in charge of who your riders are.
      </P>

      <H2>The flow</H2>
      <Code label="login and connect">{`Rider app            Your backend                     Dispatch Engine
   │  log in (your auth) ──►│                                   │
   │                        │── POST /v1/agents  (once) ───────►│
   │                        │◄── { id, token } ─────────────────│
   │◄── token ──────────────│   store it with the rider         │
   │                                                            │
   │══ Connect (gRPC stream) ══════════════════════════════════►│
   │── Hello { agent_token } ──────────────────────────────────►│  verifies signature,
   │── LocationUpdate every 2–5 s ─────────────────────────────►│  expiry, not deactivated
   │◄─ Offer { job, pickup, drop, eta } ────────────────────────│
   │── OfferAnswer { accepted } ───────────────────────────────►│
   │── TripUpdate  ARRIVED → PICKED_UP → DELIVERED ────────────►│`}</Code>
      <P>
        Store the token on the device like any session secret. It lasts 30 days; ask your backend for a new one with{" "}
        <C>POST /v1/agents/&#123;id&#125;/token</C> before it expires.
      </P>

      <H2>When the stream ends</H2>
      <table className="mb-3 w-full text-left text-[12px]">
        <thead className="text-neutral-500">
          <tr className="border-b border-white/6">
            <th className="py-1.5 font-normal">gRPC status</th>
            <th className="py-1.5 font-normal">Meaning</th>
            <th className="py-1.5 font-normal">What the app should do</th>
          </tr>
        </thead>
        <tbody className="text-neutral-300">
          {[
            ["UNAUTHENTICATED", "Token missing, tampered or expired", "Fetch a new token from your backend"],
            ["PERMISSION_DENIED", "The agent was deactivated", "Stop reconnecting; show 'contact support'"],
            ["UNAVAILABLE", "Server restarting or moving the connection", "Reconnect with backoff (0.5 s → 10 s)"],
            ["DEADLINE_EXCEEDED", "No Hello within 5 s", "Send Hello first, right after connecting"],
          ].map(([code, meaning, todo]) => (
            <tr key={code} className="border-b border-white/4 align-top">
              <td className="py-1.5 pr-3 font-mono text-neutral-200">{code}</td>
              <td className="py-1.5 pr-3 text-neutral-400">{meaning}</td>
              <td className="py-1.5 text-neutral-400">{todo}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <H2>Rider app in Go</H2>
      <Code label="go">{GO_CLIENT}</Code>

      <H2>Try it with grpcurl</H2>
      <Code label="shell">{`TOKEN=at_...   # from POST /v1/agents
grpcurl -plaintext -d @ 127.0.0.1:9090 rider.v1.RiderService/Connect <<EOF
{"hello": {"agentToken": "$TOKEN"}}
{"location": {"position": {"lat": 12.9716, "lng": 77.5946},
              "recordedAt": "$(date -u +%Y-%m-%dT%H:%M:%SZ)"}}
EOF`}</Code>
      <P>The agent turns "available" in the Partner Console within about a second.</P>
    </>
  );
}
