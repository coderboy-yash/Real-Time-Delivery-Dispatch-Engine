import { useCallback, useEffect, useState } from "react";
import { api, rupees, type Order } from "../lib/api";
import { VegMark } from "../ui/Art";

const CANCELLABLE = ["SEARCHING", "OFFERED", "ASSIGNED", "AT_PICKUP"];
const DONE = ["DELIVERED", "CANCELLED", "UNASSIGNED"];

/** Order page. The live map, partner and ETA are Dispatch Engine's widget:
 *  ForkFleet only passes the tracking token it got from its backend. */
export function OrderPage(props: { id: string }) {
  const [order, setOrder] = useState<Order | null>(null);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setOrder(await api<Order>("GET", `/api/orders/${props.id}`));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, [props.id]);

  useEffect(() => {
    void load();
    const t = window.setInterval(load, 5000);
    return () => window.clearInterval(t);
  }, [load]);

  const cancel = async () => {
    if (!window.confirm("Cancel this order?")) return;
    try {
      setOrder(await api<Order>("POST", `/api/orders/${props.id}/cancel`));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  if (error && !order) return <p className="text-red-700">{error}</p>;
  if (!order) return <p className="text-stone-500">Loading your order…</p>;
  const status = order.deliveryStatus ?? "";

  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-[1fr_360px]">
      <div>
        <h1 className="mb-1 text-2xl font-extrabold">
          {status === "DELIVERED" ? "Delivered — enjoy!" : DONE.includes(status) ? "Order closed" : "Your order is on its way"}
        </h1>
        <p className="mb-4 text-sm text-stone-500">
          Order #{order.id} · {order.restaurant.name}, {order.restaurant.area}
        </p>
        {/* Everything inside this element is rendered by Dispatch Engine. */}
        <dispatch-tracking token={order.trackingToken} accent="0f766e" style={{ height: 620, display: "block" }} className="rounded-2xl border border-stone-200 shadow-sm" />
      </div>

      <aside className="h-fit space-y-4 lg:sticky lg:top-24">
        <div className="rounded-2xl border border-stone-200 bg-white p-5">
          <h2 className="font-bold">Order summary</h2>
          <ul className="mt-3 space-y-2 text-sm">
            {order.lines.map((l) => (
              <li key={l.id} className="flex items-center gap-2">
                <VegMark veg={l.veg} />
                <span className="flex-1">
                  {l.name} × {l.qty}
                </span>
                <span>{rupees(l.price * l.qty)}</span>
              </li>
            ))}
          </ul>
          <div className="mt-3 space-y-1 border-t border-dashed border-stone-300 pt-3 text-sm text-stone-600">
            <div className="flex justify-between">
              <span>Item total</span>
              <span>{rupees(order.bill.itemTotal)}</span>
            </div>
            <div className="flex justify-between">
              <span>Delivery, platform fee, GST</span>
              <span>{rupees(order.bill.deliveryFee + order.bill.platformFee + order.bill.taxes)}</span>
            </div>
            <div className="flex justify-between pt-1 text-base font-bold text-ink">
              <span>Paid on delivery</span>
              <span>{rupees(order.bill.total)}</span>
            </div>
          </div>
        </div>
        <div className="rounded-2xl border border-stone-200 bg-white p-5 text-sm">
          <div className="text-xs font-semibold tracking-wide text-stone-500 uppercase">Delivering to</div>
          <div className="font-semibold">{order.address.label}</div>
          <div className="text-stone-500">{order.address.text}</div>
          <div className="mt-3 text-xs text-stone-400">Placed {new Date(order.placedAt).toLocaleString("en-IN")}</div>
        </div>
        {CANCELLABLE.includes(status) && !order.cancelledAt && (
          <button onClick={cancel} className="w-full rounded-xl border border-stone-300 bg-white py-2.5 text-sm font-semibold text-stone-700 hover:bg-stone-50">
            Cancel order
          </button>
        )}
        {error && <p className="text-sm text-red-700">{error}</p>}
      </aside>
    </div>
  );
}
