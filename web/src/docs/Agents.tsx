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

/** Docs: drivers ("agents") — tokens, no directory. */
export function AgentsDocs() {
  return (
    <>
      <P>
        Your drivers stay in <b className="text-neutral-200">your</b> system. Dispatch Engine keeps no driver list: when a
        driver starts a shift, your backend asks for a login token for your own driver ID and says how to show them to
        customers. Those details travel inside the signed token. While the driver is online the engine holds their live
        position and state — and forgets them when they go offline.
      </P>

      <H2>Log a driver in</H2>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/agents/rider-17/token \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"name": "Ravi Kumar", "vehicle": "scooter", "ttlHours": 12}'`}</Code>
      <div className="mt-3" />
      <Code label="response">{`{
  "agentId": "rider-17",            // your ID; also "riderId" on jobs
  "token": "at_eyJhIjoiYXBwXz…",    // give it to the driver's app
  "expiresAt": "2026-12-05T22:00:00Z"
}`}</Code>
      <P>
        Default lifetime 24 hours (up to 30 days). Issue a fresh one each shift. Many drivers at once:{" "}
        <C>POST /v1/agents/tokens</C> with up to 500.
      </P>

      <H2>See who is online</H2>
      <P>
        <C>GET /v1/agents</C> lists your drivers connected right now (and any you blocked) with live <C>status</C> and{" "}
        <C>position</C>. Offline drivers don't appear — the engine doesn't know them until they connect.
      </P>
      <table className="mb-3 w-full text-left text-[12px]">
        <tbody className="text-neutral-300">
          {[
            ["available", "Connected and free: can be offered jobs."],
            ["offered", "Has an offer to answer (15 s)."],
            ["on_job", "Doing one of your deliveries."],
            ["blocked", "Blocked by you."],
            ["offline", "Not connected (only from GET /v1/agents/{id})."],
          ].map(([st, d]) => (
            <tr key={st} className="border-b border-white/4">
              <td className="w-32 py-1.5 font-mono text-neutral-200">{st}</td>
              <td className="py-1.5 text-neutral-400">{d}</td>
            </tr>
          ))}
        </tbody>
      </table>

      <H2>Block a driver instantly</H2>
      <P>
        <C>POST /v1/agents/&#123;id&#125;/block</C>: within a second the driver's connection is closed, their tokens are
        refused and they get no more offers. It lasts until you <C>/unblock</C>, or at most 30 days — by then every token
        issued before the block has expired. Also stop issuing them tokens on your side.
      </P>

      <H2>How isolation is enforced</H2>
      <ul className="ml-5 list-disc space-y-1 text-[13px] text-neutral-400">
        <li>The token is signed by Dispatch Engine and names your app and driver; changing one character breaks it.</li>
        <li>Driver IDs are namespaced by app, so your "rider-17" and another platform's "rider-17" never mix.</li>
        <li>Live positions are indexed per app: a job only ever looks at its own app's drivers.</li>
      </ul>
    </>
  );
}

const GO_CLIENT = `conn, _ := grpc.NewClient("127.0.0.1:9090",
    grpc.WithTransportCredentials(insecure.NewCredentials()))
stream, _ := riderv1.NewRiderServiceClient(conn).Connect(ctx)

// 1. Log in: the token your backend got from POST /v1/agents/{id}/token.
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
        case codes.PermissionDenied: // blocked by the platform: stop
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
   │                        │── POST /v1/agents/{id}/token ────►│  name + vehicle go
   │                        │◄── { token } ─────────────────────│  inside the token
   │◄── token ──────────────│                                   │
   │                                                            │
   │══ Connect (gRPC stream) ══════════════════════════════════►│
   │── Hello { agent_token } ──────────────────────────────────►│  verifies signature,
   │── LocationUpdate every 2–5 s ─────────────────────────────►│  expiry, not blocked  
   │◄─ Offer { job, pickup, drop, eta } ────────────────────────│
   │── OfferAnswer { accepted } ───────────────────────────────►│
   │── TripUpdate  ARRIVED → PICKED_UP → DELIVERED ────────────►│`}</Code>
      <P>
        Store the token on the device like any session secret. It lasts as long as you asked (24 h by default); your
        backend issues a new one with <C>POST /v1/agents/&#123;id&#125;/token</C> each shift.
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
            ["PERMISSION_DENIED", "The driver was blocked", "Stop reconnecting; show 'contact support'"],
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
      <Code label="shell">{`TOKEN=at_...   # from POST /v1/agents/rider-17/token
grpcurl -plaintext -d @ 127.0.0.1:9090 rider.v1.RiderService/Connect <<EOF
{"hello": {"agentToken": "$TOKEN"}}
{"location": {"position": {"lat": 12.9716, "lng": 77.5946},
              "recordedAt": "$(date -u +%Y-%m-%dT%H:%M:%SZ)"}}
EOF`}</Code>
      <P>The agent turns "available" in the Partner Console within about a second.</P>
    </>
  );
}
