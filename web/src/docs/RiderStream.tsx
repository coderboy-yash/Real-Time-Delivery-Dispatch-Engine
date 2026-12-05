import type { ReactNode } from "react";
import { Badge, Panel } from "../ui/Panel";

const GRPCURL = `grpcurl -plaintext -d @ 127.0.0.1:9090 rider.v1.RiderService/Connect <<EOF
{"hello": {"agentToken": "$TOKEN"}}
{"location": {"position": {"lat": 12.9716, "lng": 77.5946},
              "speedMps": 6.5, "headingDegrees": 90,
              "recordedAt": "$(date -u +%Y-%m-%dT%H:%M:%SZ)"}}
EOF`;

const GO_EXAMPLE = `conn, _ := grpc.NewClient("127.0.0.1:9090",
    grpc.WithTransportCredentials(insecure.NewCredentials()))
stream, _ := riderv1.NewRiderServiceClient(conn).Connect(ctx)

// 1. Log in with the agent's token (must be the first message).
stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Hello{
    Hello: &riderv1.Hello{AgentToken: token}}})

// 2. Stream GPS every few seconds.
stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_Location{
    Location: &riderv1.LocationUpdate{
        Position:   &geov1.LatLng{Lat: 12.9716, Lng: 77.5946},
        RecordedAt: timestamppb.Now(),
    }}})

// 3. Receive job offers on the same stream, and answer.
msg, _ := stream.Recv()
if offer := msg.GetOffer(); offer != nil {
    stream.Send(&riderv1.ConnectRequest{Payload: &riderv1.ConnectRequest_OfferAnswer{
        OfferAnswer: &riderv1.OfferAnswer{OfferId: offer.GetOfferId(), Accepted: true}}})
}`;

const JOBS_CURL = `# Create a job (pickup -> drop). Retrying with the same key returns the same job.
curl -X POST http://127.0.0.1:8080/v1/jobs \\
  -H 'Idempotency-Key: order-1042' \\
  -d '{"pickup": {"lat": 12.9716, "lng": 77.6412},
       "drop":   {"lat": 12.9352, "lng": 77.6245}}'

# Follow it: status, assigned rider, pickup ETA and the full timeline.
curl http://127.0.0.1:8080/v1/jobs/{id}

# Cancel before pickup.
curl -X POST http://127.0.0.1:8080/v1/jobs/{id}/cancel`;

/** Docs: the Rider Stream API (agent apps). */
export function RiderStreamDocs() {
  return (
    <div className="space-y-5">
        <section>
          <h2 className="text-lg font-semibold text-neutral-50">Integrate Dispatch Engine</h2>
          <p className="mt-1 max-w-2xl text-[13px] leading-relaxed text-neutral-400">
            A delivery or mobility platform plugs in at two points: its <b className="text-neutral-200">rider app</b>{" "}
            streams location and receives job offers, and its <b className="text-neutral-200">backend</b> submits jobs
            and receives status updates. Dispatch Engine does tracking, matching and offer management in between.
          </p>
        </section>

        <div className="grid grid-cols-3 gap-3">
          <Surface
            title="Rider Stream API"
            badge={<Badge tone="live">Live</Badge>}
            body="gRPC, one bidirectional stream per rider. Location in, job offers out."
          />
          <Surface
            title="Jobs API"
            badge={<Badge tone="live">Live</Badge>}
            body="REST. Idempotent POST /v1/jobs, job status and timeline, cancel."
          />
          <Surface
            title="Webhooks"
            badge={<Badge tone="next">Next release</Badge>}
            body="Offered, assigned, picked up, delivered. HMAC-signed, retried."
          />
        </div>

        <Panel title="Rider Stream API" action={<Badge tone="live">v1 · Live</Badge>}>
          <dl className="grid grid-cols-[140px_1fr] gap-y-1.5 text-[13px]">
            <dt className="text-neutral-500">Endpoint</dt>
            <dd className="font-mono text-neutral-200">127.0.0.1:9090 (gRPC, sandbox)</dd>
            <dt className="text-neutral-500">Method</dt>
            <dd className="font-mono text-neutral-200">rider.v1.RiderService/Connect</dd>
            <dt className="text-neutral-500">Type</dt>
            <dd className="text-neutral-300">Bidirectional stream, one per online rider</dd>
            <dt className="text-neutral-500">Discovery</dt>
            <dd className="text-neutral-300">gRPC reflection enabled — explore with grpcurl, Postman or Kreya</dd>
          </dl>

          <h3 className="mt-4 mb-2 text-[12px] font-medium text-neutral-300">Messages</h3>
          <table className="w-full text-left text-[12px]">
            <thead className="text-neutral-500">
              <tr className="border-b border-white/6">
                <th className="py-1.5 font-normal">Direction</th>
                <th className="py-1.5 font-normal">Message</th>
                <th className="py-1.5 font-normal">Purpose</th>
              </tr>
            </thead>
            <tbody className="text-neutral-300">
              <Row dir="App → Engine" msg="Hello { agent_token }" note="Must be the first message, within 5 s. Token from POST /v1/agents/{id}/token." />
              <Row
                dir="Engine → App"
                msg="ActiveTrip { job_id, pickup, drop, stage, pickup_name, drop_name }"
                note="Right after Hello, only if the rider already has a job (app restarted mid-delivery). Resume it from stage."
              />
              <Row
                dir="App → Engine"
                msg="LocationUpdate { position, heading_degrees, speed_mps, recorded_at }"
                note="Every 2–5 s while online."
              />
              <Row dir="Engine → App" msg="Offer { offer_id, job_id, pickup, drop, pickup_eta_seconds, expires_at }" note="A job for this rider; 15 s to answer." />
              <Row dir="App → Engine" msg="OfferAnswer { offer_id, accepted }" note="Accept or decline. No answer = expired." />
              <Row dir="Engine → App" msg="OfferResult { offer_id, outcome }" note="ASSIGNED, EXPIRED or CANCELLED." />
              <Row dir="App → Engine" msg="TripUpdate { job_id, stage, at }" note="ARRIVED_AT_PICKUP → PICKED_UP → DELIVERED." />
            </tbody>
          </table>

          <h3 className="mt-4 mb-2 text-[12px] font-medium text-neutral-300">Rules the engine enforces</h3>
          <ul className="grid grid-cols-2 gap-x-6 gap-y-1 text-[12px] text-neutral-400">
            <li>· Up to 2 updates/s per rider, bursts of 4 — extra updates are dropped, not errors</li>
            <li>· Position must be inside the service area</li>
            <li>
              · <span className="font-mono">recorded_at</span> no more than 30 s ahead or 60 s old
            </li>
            <li>· Late or duplicate updates never overwrite a newer position</li>
            <li>· Silent for 30 s → rider marked offline</li>
            <li>· Silent for 60 s before pickup → job taken back and offered to another rider</li>
            <li>· Online but not at pickup 15 min after the ETA → job offered to another rider</li>
            <li>· Silent after pickup → job stays with the rider and is flagged for support</li>
            <li>
              · Invalid or expired token → <span className="font-mono">UNAUTHENTICATED</span>; blocked driver →{" "}
              <span className="font-mono">PERMISSION_DENIED</span>
            </li>
            <li>
              · On server shutdown the stream ends with <span className="font-mono">UNAVAILABLE</span>: reconnect with
              backoff
            </li>
          </ul>
        </Panel>

        <Panel title="Jobs API" action={<Badge tone="live">v1 · Live</Badge>}>
          <dl className="mb-3 grid grid-cols-[140px_1fr] gap-y-1.5 text-[13px]">
            <dt className="text-neutral-500">Base URL</dt>
            <dd className="font-mono text-neutral-200">http://127.0.0.1:8080 (sandbox)</dd>
            <dt className="text-neutral-500">Endpoints</dt>
            <dd className="font-mono text-[12px] leading-relaxed text-neutral-200">
              POST /v1/jobs · GET /v1/jobs/{"{id}"} · POST /v1/jobs/{"{id}"}/cancel · GET /v1/jobs
            </dd>
            <dt className="text-neutral-500">Spec</dt>
            <dd className="font-mono text-[12px] text-neutral-200">
              OpenAPI 3.1 · GET /v1/openapi.yaml — import into Postman, Swagger UI or a client generator
            </dd>
            <dt className="text-neutral-500">Guarantees</dt>
            <dd className="text-neutral-300">
              Idempotency-Key for safe retries · a rider never gets two jobs (enforced by the database) · every status
              change recorded in the timeline
            </dd>
          </dl>
          <Code>{JOBS_CURL}</Code>
        </Panel>

        <Panel title="Try the Rider Stream API with grpcurl">
          <Code>{GRPCURL}</Code>
          <p className="mt-2 text-[12px] text-neutral-500">
            Use a token from <span className="font-mono">POST /v1/agents/{"{id}"}/token</span>. The rider appears on the Live
            operations map within about a second.
          </p>
        </Panel>

        <Panel title="Rider app in Go">
          <Code>{GO_EXAMPLE}</Code>
        </Panel>
    </div>
  );
}

function Surface(props: { title: string; badge: ReactNode; body: string }) {
  return (
    <div className="rounded-md border border-white/8 bg-[#141414] p-3">
      <div className="mb-1.5 flex items-center justify-between">
        <span className="text-[13px] font-medium text-neutral-100">{props.title}</span>
        {props.badge}
      </div>
      <p className="text-[12px] leading-relaxed text-neutral-400">{props.body}</p>
    </div>
  );
}

function Row(props: { dir: string; msg: string; note: string; muted?: boolean }) {
  return (
    <tr className={`border-b border-white/4 align-top ${props.muted ? "opacity-50" : ""}`}>
      <td className="py-1.5 pr-3 whitespace-nowrap text-neutral-500">{props.dir}</td>
      <td className="py-1.5 pr-3 font-mono text-[11.5px] text-neutral-200">{props.msg}</td>
      <td className="py-1.5 text-neutral-400">{props.note}</td>
    </tr>
  );
}

function Code(props: { children: string }) {
  return (
    <pre className="overflow-x-auto rounded border border-white/6 bg-[#050505] p-3 font-mono text-[12px] leading-relaxed text-neutral-300">
      {props.children}
    </pre>
  );
}
