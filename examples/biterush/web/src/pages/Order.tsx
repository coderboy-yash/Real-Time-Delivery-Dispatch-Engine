import { useCallback, useEffect, useState } from "react";
import { api, type Order } from "../lib/api";
import { Ticket } from "../ui/Ticket";

const CANCELLABLE = ["SEARCHING", "OFFERED", "ASSIGNED", "AT_PICKUP"];
const HEADLINE: Record<string, string> = {
  SEARCHING: "Order placed",
  OFFERED: "Order placed",
  ASSIGNED: "Your order is on its way",
  AT_PICKUP: "Your order is being packed",
  PICKED_UP: "Your order is on its way",
  DELIVERED: "Delivered — enjoy your meal",
  CANCELLED: "Order cancelled",
  UNASSIGNED: "We couldn't find a partner",
};

/** Order page. The live map, partner and ETA are Dispatch Engine's widget:
 *  BiteRush only passes the tracking token it got from its backend. */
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

  if (error && !order) return <p className="text-brand">{error}</p>;
  if (!order) return <p className="text-stone-600">Loading your order…</p>;
  const status = order.deliveryStatus ?? "SEARCHING";

  return (
    <div className="grid items-start gap-8 lg:grid-cols-[minmax(0,1fr)_380px]">
      <div className="min-w-0">
        <a href="#/orders" className="text-sm font-medium text-stone-600 hover:text-ink">
          ← Your orders
        </a>
        <h1 className="mt-2 text-[clamp(30px,3.6vw,42px)] font-extrabold">{HEADLINE[status] ?? "Your order"}</h1>
        <p className="mt-1 mb-5 text-stone-600">
          From <b className="text-ink">{order.restaurant.name}</b>, {order.restaurant.area} · to {order.address.label.toLowerCase()}
        </p>
        {/* Everything inside this element is rendered by Dispatch Engine. */}
        <dispatch-tracking
          token={order.trackingToken}
          accent="d7261e"
          style={{ height: 600, display: "block" }}
          className="overflow-hidden rounded-[24px] bg-paper ring-1 ring-ink/10"
        />
      </div>

      <aside className="space-y-4 lg:sticky lg:top-24 lg:mt-[88px]">
        <Ticket
          title={`Order #${order.id.slice(2, 8)}`}
          sub={`${order.restaurant.name} · placed ${new Date(order.placedAt).toLocaleTimeString("en-IN", { hour: "numeric", minute: "2-digit" })}`}
          lines={order.lines}
          bill={order.bill}
          distanceKm={order.distanceM / 1000}
        >
          <div className="mt-5 rounded-xl bg-amber-50 px-3.5 py-3 text-sm ring-1 ring-amber-200">
            <span className="font-bold">{order.address.label}</span> <span className="text-stone-600">· {order.address.text}</span>
          </div>
          <p className="mt-3 text-center text-xs text-stone-500">Paid on delivery</p>
        </Ticket>
        {CANCELLABLE.includes(status) && !order.cancelledAt && (
          <button onClick={cancel} className="w-full rounded-xl border-2 border-ink/15 bg-paper py-3 text-sm font-bold text-stone-700 hover:border-brand hover:text-brand">
            Cancel order
          </button>
        )}
        {error && <p className="text-sm text-brand">{error}</p>}
      </aside>
    </div>
  );
}
