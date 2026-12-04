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

/** Docs: sites (fixed pickup points). */
export function SitesDocs() {
  return (
    <>
      <P>
        Food and grocery orders are picked up from the same places again and again: your restaurants, dark stores and
        warehouses. Register each once as a <b className="text-neutral-200">site</b>, then create jobs with its{" "}
        <C>siteId</C> — your backend never sends the restaurant's coordinates again, and moving a site is one call.
      </P>
      <P>Parcel or pick-and-drop services, where every pickup is a different address, send coordinates instead. An app can do both.</P>

      <H2>Add a site</H2>
      <P>
        From your backend, or by placing it on the map in the{" "}
        <a href="#/partner/sites" className="text-red-300 underline underline-offset-2">
          Partner Console → Sites
        </a>
        .
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/sites \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -d '{"name": "Italian Darbaar", "address": "12th Main, Indiranagar",
       "location": {"lat": 12.9719, "lng": 77.6412},
       "externalId": "rest-1"}'`}</Code>
      <div className="mt-3" />
      <Code label="response">{`{
  "id": "site_4k2m9x0q7c1v",
  "externalId": "rest-1",          // your own ID, unique within your app
  "name": "Italian Darbaar",
  "location": { "lat": 12.9719, "lng": 77.6412 },
  "regionId": "8661892a7ffffff",   // the city zone it belongs to
  "active": true
}`}</Code>

      <H2>Create orders from a site</H2>
      <P>
        Send <C>siteId</C> <b className="text-neutral-200">instead of</b> <C>pickup</C> — exactly one of the two. The job
        picks up at the site's current location and records which site it came from.
      </P>
      <Code label="curl">{`curl -X POST http://localhost:8080/v1/jobs \\
  -H "Authorization: Bearer $DISPATCH_SECRET_KEY" \\
  -H "Idempotency-Key: order-1042" \\
  -d '{"siteId": "site_4k2m9x0q7c1v",
       "drop": {"lat": 12.9352, "lng": 77.6245}}'`}</Code>
      <div className="mt-3" />
      <Code label="Node.js">{`await fetch("http://localhost:8080/v1/jobs", {
  method: "POST",
  headers: { Authorization: \`Bearer \${process.env.DISPATCH_SECRET_KEY}\`,
             "Idempotency-Key": order.id, "Content-Type": "application/json" },
  body: JSON.stringify({ siteId: restaurant.dispatchSiteId, drop: order.address }),
});`}</Code>

      <H2>Rename, move or archive</H2>
      <P>
        <C>PATCH /v1/sites/&#123;id&#125;</C> with only the fields to change. Moving a site affects new orders; jobs
        already created keep their pickup. <C>"active": false</C> archives it: new orders from it are refused with{" "}
        <C>422</C>, open orders continue. Archived sites are hidden from <C>GET /v1/sites</C> unless you pass{" "}
        <C>?includeArchived=true</C>.
      </P>

      <H2>Busy sites at a glance</H2>
      <P>
        <C>GET /v1/sites</C> returns each site's <C>stats</C>: orders created in the last 24 hours and orders still open.
        The Partner Console shows them on the map.
      </P>

      <H2>Errors</H2>
      <table className="mb-3 w-full text-left text-[12px]">
        <tbody className="text-neutral-300">
          {[
            ["422", "siteId and pickup both sent, or neither"],
            ["422", "siteId is not one of your sites (another app's site counts as not yours)"],
            ["422", "site is archived"],
            ["422", "site location outside the service area"],
            ["409", "externalId already used by another of your sites"],
          ].map(([code, d], i) => (
            <tr key={i} className="border-b border-white/4">
              <td className="w-16 py-1.5 font-mono text-neutral-200">{code}</td>
              <td className="py-1.5 text-neutral-400">{d}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </>
  );
}
