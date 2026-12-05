import { useEffect, useState } from "react";
import { api, rupees, type Order } from "../lib/api";
import { useStore } from "../lib/store";

const LABEL: Record<string, string> = {
  SEARCHING: "Finding a partner",
  OFFERED: "Finding a partner",
  ASSIGNED: "Partner on the way to restaurant",
  AT_PICKUP: "Partner at restaurant",
  PICKED_UP: "On the way to you",
  DELIVERED: "Delivered",
  CANCELLED: "Cancelled",
  UNASSIGNED: "No partner available",
};

export function OrdersPage() {
  const { orders: ids } = useStore();
  const [orders, setOrders] = useState<Order[]>([]);

  useEffect(() => {
    Promise.all(ids.map((id) => api<Order>("GET", `/api/orders/${id}`).catch(() => null))).then((list) =>
      setOrders(list.filter((o): o is Order => o !== null)),
    );
  }, [ids]);

  return (
    <>
      <h1 className="mb-4 text-2xl font-extrabold">Your orders</h1>
      {orders.length === 0 && <p className="text-stone-500">No orders yet.</p>}
      <div className="space-y-3">
        {orders.map((o) => (
          <a key={o.id} href={`#/order/${o.id}`} className="flex items-center gap-4 rounded-2xl border border-stone-200 bg-white p-4 hover:shadow-md">
            <div className="flex-1">
              <div className="font-bold">{o.restaurant.name}</div>
              <div className="text-sm text-stone-500">
                {o.lines.map((l) => `${l.name} × ${l.qty}`).join(", ")}
              </div>
              <div className="text-xs text-stone-400">
                #{o.id} · {new Date(o.placedAt).toLocaleString("en-IN")}
              </div>
            </div>
            <div className="text-right">
              <div className="font-semibold">{rupees(o.bill.total)}</div>
              <div className="text-sm text-brand">{LABEL[o.deliveryStatus ?? ""] ?? "—"}</div>
            </div>
          </a>
        ))}
      </div>
    </>
  );
}
