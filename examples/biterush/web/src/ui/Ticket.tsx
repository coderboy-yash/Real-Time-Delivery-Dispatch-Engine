import type { ReactNode } from "react";
import { rupees } from "../lib/api";
import { VegMark } from "./Art";

export type TicketLine = { id: string; name: string; price: number; qty: number; veg: boolean };
export type Bill = { itemTotal: number; deliveryFee: number; platformFee: number; taxes: number; total: number };

/** The order ticket: a paper slip with a torn edge, like the one stapled
 *  to a takeaway bag. `stepper` makes lines editable (the cart). */
export function Ticket(props: {
  title: string;
  sub?: ReactNode;
  lines: TicketLine[];
  bill: Bill;
  distanceKm?: number;
  stepper?: (line: TicketLine) => ReactNode;
  children?: ReactNode;
}) {
  const b = props.bill;
  return (
    <div className="ticket rounded-t-2xl px-5 pt-5 pb-6 shadow-[0_1px_0_rgba(43,23,18,.08)]">
      <div className="flex items-baseline justify-between gap-3">
        <h2 className="text-xl font-extrabold">{props.title}</h2>
        <Logo />
      </div>
      {props.sub && <div className="mt-0.5 text-sm text-stone-500">{props.sub}</div>}

      <ul className="rule mt-4 space-y-3 pt-4 text-[15px]">
        {props.lines.map((l) => (
          <li key={l.id} className="flex items-center gap-2.5">
            <VegMark veg={l.veg} />
            <span className="min-w-0 flex-1">{l.name}</span>
            {props.stepper ? props.stepper(l) : <span className="text-stone-500">× {l.qty}</span>}
            <span className="w-16 text-right font-medium tabular-nums">{rupees(l.price * l.qty)}</span>
          </li>
        ))}
      </ul>

      <dl className="rule mt-4 space-y-1.5 pt-4 text-sm text-stone-600">
        <Row k="Item total" v={rupees(b.itemTotal)} />
        <Row k={props.distanceKm != null ? `Delivery · ${props.distanceKm.toFixed(1)} km` : "Delivery"} v={rupees(b.deliveryFee)} />
        <Row k="Platform fee" v={rupees(b.platformFee)} />
        <Row k="GST 5%" v={rupees(b.taxes)} />
      </dl>
      <div className="rule mt-4 flex items-baseline justify-between pt-4">
        <span className="font-bold">To pay</span>
        <span className="text-2xl font-extrabold tabular-nums">{rupees(b.total)}</span>
      </div>
      {props.children}
    </div>
  );
}

function Row(props: { k: string; v: string }) {
  return (
    <div className="flex justify-between gap-4">
      <dt>{props.k}</dt>
      <dd className="tabular-nums">{props.v}</dd>
    </div>
  );
}

function Logo() {
  return <span className="text-sm font-extrabold text-brand">BiteRush</span>;
}
