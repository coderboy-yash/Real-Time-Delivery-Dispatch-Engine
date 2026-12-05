import { useEffect, useState } from "react";
import { api, rupees, type Order } from "../../lib/api";
import { AdminTitle, Card } from "./common";

const LABEL: Record<string, string> = {
  SEARCHING: "Finding a partner",
  OFFERED: "Finding a partner",
  ASSIGNED: "Partner to restaurant",
  AT_PICKUP: "Partner at restaurant",
  PICKED_UP: "Out for delivery",
  DELIVERED: "Delivered",
  CANCELLED: "Cancelled",
  UNASSIGNED: "No partner found",
};

export function AdminOrders() {
  const [orders, setOrders] = useState<Order[]>([]);
  useEffect(() => {
    const load = () => api<{ orders: Order[] }>("GET", "/api/admin/orders").then((r) => setOrders(r.orders));
    void load();
    const t = window.setInterval(load, 4000);
    return () => window.clearInterval(t);
  }, []);
  return (
    <>
      <AdminTitle title="Orders" sub="Customer orders, with the delivery status reported by Dispatch Engine." />
      <Card>
        {orders.length === 0 ? (
          <p className="text-sm text-stone-500">No orders yet — place one from the Customer UI.</p>
        ) : (
          <table className="w-full text-left text-sm">
            <thead className="text-xs text-stone-500">
              <tr className="border-b border-stone-100">
                <th className="py-2 font-medium">Order</th>
                <th className="py-2 font-medium">Restaurant</th>
                <th className="py-2 font-medium">Deliver to</th>
                <th className="py-2 font-medium">Total</th>
                <th className="py-2 font-medium">Delivery</th>
                <th className="py-2 font-medium">Placed</th>
              </tr>
            </thead>
            <tbody>
              {orders.map((o) => (
                <tr key={o.id} className="border-b border-stone-100">
                  <td className="py-2">
                    <a href={`#/order/${o.id}`} className="font-mono text-brand hover:underline">
                      {o.id}
                    </a>
                  </td>
                  <td className="py-2">{o.restaurant.name}</td>
                  <td className="py-2 text-stone-600">{o.address.label}</td>
                  <td className="py-2">{rupees(o.bill.total)}</td>
                  <td className="py-2 font-medium">{LABEL[o.deliveryStatus ?? ""] ?? "—"}</td>
                  <td className="py-2 text-stone-500">{new Date(o.placedAt).toLocaleTimeString("en-IN", { hour: "numeric", minute: "2-digit" })}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </Card>
    </>
  );
}
