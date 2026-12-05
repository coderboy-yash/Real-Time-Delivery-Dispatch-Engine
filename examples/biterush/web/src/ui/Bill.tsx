import { rupees } from "../lib/api";

export type BillData = { itemTotal: number; discount?: number; offerCode?: string; deliveryFee: number; platformFee: number; taxes: number; total: number };

/** Bill details, as on every delivery app's checkout. */
export function BillDetails(props: { bill: BillData; distanceKm?: number }) {
  const b = props.bill;
  return (
    <div>
      <div className="font-bold">Bill details</div>
      <dl className="mt-3 space-y-2 text-[15px] text-stone-600">
        <Line k="Item total" v={rupees(b.itemTotal)} />
        {!!b.discount && <Line k={`Offer ${b.offerCode ?? ""}`} v={`−${rupees(b.discount)}`} tone="text-leaf font-semibold" />}
        <Line k={props.distanceKm != null ? `Delivery fee · ${props.distanceKm.toFixed(1)} km` : "Delivery fee"} v={rupees(b.deliveryFee)} />
        <Line k="Platform fee" v={rupees(b.platformFee)} />
        <Line k="GST and restaurant charges" v={rupees(b.taxes)} />
      </dl>
      <div className="mt-4 flex items-baseline justify-between border-t-2 border-ink pt-4">
        <span className="font-extrabold tracking-wide uppercase">To pay</span>
        <span className="text-xl font-extrabold tabular-nums">{rupees(b.total)}</span>
      </div>
      {!!b.discount && <div className="mt-3 rounded-xl bg-green-50 px-3 py-2 text-sm font-semibold text-leaf">You save {rupees(b.discount)} on this order</div>}
    </div>
  );
}

function Line(props: { k: string; v: string; tone?: string }) {
  return (
    <div className={`flex justify-between gap-4 ${props.tone ?? ""}`}>
      <dt>{props.k}</dt>
      <dd className="tabular-nums">{props.v}</dd>
    </div>
  );
}
