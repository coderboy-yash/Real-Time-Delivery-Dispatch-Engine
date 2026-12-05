import { useCallback, useEffect, useState } from "react";
import { Wrap } from "../App";
import { api, rupees, type Order } from "../lib/api";
import { useStore } from "../lib/store";

const HEAD: Record<string, string> = {
  SEARCHING: "Packing your order",
  OFFERED: "Packing your order",
  ASSIGNED: "Packing your order",
  AT_PICKUP: "Your rider is picking up your order",
  PICKED_UP: "On the way",
  DELIVERED: "Delivered",
  CANCELLED: "Order cancelled",
  UNASSIGNED: "All riders are busy right now",
};
const CANCELLABLE = ["SEARCHING", "OFFERED", "ASSIGNED", "AT_PICKUP"];

/** The live map is Dispatch Engine's widget; OrderNow only passes the token. */
export function OrderPage(props: { id: string }) {
  const [o, setO] = useState<Order | null>(null);
  const [error, setError] = useState<string | null>(null);
  const load = useCallback(() => api<Order>("GET", `/api/orders/${props.id}`).then(setO).catch((e) => setError(e.message)), [props.id]);
  useEffect(() => {
    void load();
    const t = window.setInterval(load, 5000);
    return () => window.clearInterval(t);
  }, [load]);
  if (!o) return <Wrap className="py-10 text-stone-500">{error ?? "Loading your order…"}</Wrap>;
  const st = o.deliveryStatus ?? "SEARCHING";
  const cancel = async () => {
    if (window.confirm("Cancel this order?")) setO(await api<Order>("POST", `/api/orders/${o.id}/cancel`).catch((e) => (setError(e.message), o)));
  };
  return (
    <Wrap className="grid items-start gap-6 py-6 lg:grid-cols-[minmax(0,1fr)_380px]">
      <div className="min-w-0">
        <div className="rounded-2xl bg-brand p-5 text-white">
          <div className="text-[13px] font-semibold uppercase opacity-80">Order #{o.id.slice(2, 8)}</div>
          <h1 className="mt-1 text-[28px] font-extrabold">{HEAD[st] ?? "Your order"}</h1>
          {!["DELIVERED", "CANCELLED", "UNASSIGNED"].includes(st) && <p className="opacity-90">Promised in {o.etaMin} minutes · to {o.address.label.toLowerCase()}</p>}
          {st === "UNASSIGNED" && (
            <p className="opacity-90">No rider was free within 3 minutes, so we didn't send your order. Nothing was charged and the items are back in stock — please try again shortly.</p>
          )}
        </div>
        <dispatch-tracking token={o.trackingToken} accent="128a3e" style={{ height: 560, display: "block" }} className="mt-4 overflow-hidden rounded-2xl border border-line" />
      </div>
      <aside className="space-y-3">
        <section className="rounded-2xl border border-line bg-white p-4">
          <h2 className="font-extrabold">
            {o.lines.reduce((n, l) => n + l.qty, 0)} items in this order
          </h2>
          <ul className="mt-3 space-y-3">
            {o.lines.map((l) => (
              <li key={l.id} className="flex items-center gap-3 text-[14px]">
                <img src={l.photo} alt="" className="h-12 w-12 shrink-0 rounded-lg border border-line object-cover" />
                <span className="min-w-0 flex-1">
                  <span className="line-clamp-1 font-medium">{l.name}</span>
                  <span className="text-[12px] text-stone-500">
                    {l.unit} × {l.qty}
                  </span>
                </span>
                <span className="font-bold">{rupees(l.price * l.qty)}</span>
              </li>
            ))}
          </ul>
          <dl className="mt-4 space-y-2 border-t border-line pt-3 text-[14px]">
            <div className="flex justify-between">
              <dt className="text-stone-600">Items total</dt>
              <dd>{rupees(o.bill.itemTotal)}</dd>
            </div>
            <div className="flex justify-between">
              <dt className="text-stone-600">Delivery</dt>
              <dd>{o.bill.deliveryFee ? rupees(o.bill.deliveryFee) : "FREE"}</dd>
            </div>
            <div className="flex justify-between">
              <dt className="text-stone-600">Handling</dt>
              <dd>{rupees(o.bill.handling)}</dd>
            </div>
            <div className="flex justify-between border-t border-line pt-2 text-[16px] font-extrabold">
              <dt>Grand total</dt>
              <dd>{rupees(o.bill.total)}</dd>
            </div>
          </dl>
          {o.bill.saved > 0 && <p className="mt-3 rounded-lg bg-[#eef4ff] px-3 py-2 text-[13px] font-bold text-[#256fef]">You saved {rupees(o.bill.saved)} on this order</p>}
        </section>
        <section className="rounded-2xl border border-line bg-white p-4 text-[14px]">
          <b>{o.address.label}</b> <span className="text-stone-600">· {o.address.text}</span>
        </section>
        {CANCELLABLE.includes(st) && !o.cancelledAt && (
          <button onClick={cancel} className="w-full rounded-xl border border-line bg-white py-3 text-[14px] font-bold text-stone-700 hover:border-[#d23a1a] hover:text-[#d23a1a]">
            Cancel order
          </button>
        )}
        {error && <p className="text-sm text-[#d23a1a]">{error}</p>}
      </aside>
    </Wrap>
  );
}

export function OrdersPage() {
  const { orders: ids } = useStore();
  const [list, setList] = useState<Order[] | null>(null);
  useEffect(() => {
    Promise.all(ids.map((id) => api<Order>("GET", `/api/orders/${id}`).catch(() => null))).then((l) => setList(l.filter((x): x is Order => !!x)));
  }, [ids]);
  return (
    <Wrap className="max-w-[820px] py-6">
      <h1 className="text-[24px] font-extrabold">My orders</h1>
      {list?.length === 0 && <p className="mt-6 text-stone-500">No orders yet.</p>}
      <div className="mt-4 space-y-3">
        {list?.map((o) => (
          <a key={o.id} href={`#/order/${o.id}`} className="flex items-center gap-4 rounded-2xl border border-line bg-white p-4 hover:border-brand">
            <div className="flex -space-x-3">
              {o.lines.slice(0, 4).map((l) => (
                <img key={l.id} src={l.photo} alt="" className="h-12 w-12 rounded-full border-2 border-white object-cover" />
              ))}
            </div>
            <div className="min-w-0 flex-1">
              <div className="font-bold">{HEAD[o.deliveryStatus ?? ""] ?? "—"}</div>
              <div className="text-[13px] text-stone-500">
                {rupees(o.bill.total)} · {new Date(o.placedAt).toLocaleString("en-IN", { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" })}
              </div>
            </div>
            <span className="text-brand">›</span>
          </a>
        ))}
      </div>
    </Wrap>
  );
}
