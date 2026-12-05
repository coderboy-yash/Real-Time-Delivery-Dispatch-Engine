import { useEffect, useState } from "react";
import { api, rupees, type Order } from "../lib/api";
import { useStore } from "../lib/store";
import { dishKind } from "../ui/DishArt";
import { DishPhoto } from "../ui/Photo";

const LABEL: Record<string, [string, string]> = {
  SEARCHING: ["Finding a partner", "bg-sun text-ink"],
  OFFERED: ["Finding a partner", "bg-sun text-ink"],
  ASSIGNED: ["Partner on the way", "bg-brand text-white"],
  AT_PICKUP: ["Being packed", "bg-brand text-white"],
  PICKED_UP: ["On its way to you", "bg-brand text-white"],
  DELIVERED: ["Delivered", "bg-leaf text-white"],
  CANCELLED: ["Cancelled", "bg-stone-200 text-stone-600"],
  UNASSIGNED: ["No partner found", "bg-stone-200 text-stone-600"],
};

export function OrdersPage() {
  const { orders: ids } = useStore();
  const [orders, setOrders] = useState<Order[] | null>(null);

  useEffect(() => {
    Promise.all(ids.map((id) => api<Order>("GET", `/api/orders/${id}`).catch(() => null))).then((list) =>
      setOrders(list.filter((o): o is Order => o !== null)),
    );
  }, [ids]);

  return (
    <>
      <h1 className="text-[clamp(30px,3.6vw,42px)] font-extrabold">Your orders</h1>
      {orders?.length === 0 && (
        <p className="mt-6 rounded-2xl bg-paper p-6 text-stone-600">
          No orders yet. <a href="#/" className="font-bold text-brand">Find something to eat →</a>
        </p>
      )}
      <div className="mt-6 grid gap-4 md:grid-cols-2">
        {orders?.map((o) => {
          const [label, tone] = LABEL[o.deliveryStatus ?? ""] ?? ["—", "bg-stone-200"];
          return (
            <a key={o.id} href={`#/order/${o.id}`} className="flex overflow-hidden rounded-[20px] bg-paper ring-1 ring-ink/8 hover:ring-2 hover:ring-brand">
              <DishPhoto kind={dishKind({ name: o.restaurant.name, art: { kind: o.restaurant.kind } })} alt="" className="block w-32 shrink-0" />
              <div className="min-w-0 flex-1 p-4">
                <div className="flex items-start justify-between gap-3">
                  <h2 className="text-lg font-bold">{o.restaurant.name}</h2>
                  <span className={`shrink-0 rounded-full px-2.5 py-1 text-xs font-bold whitespace-nowrap ${tone}`}>{label}</span>
                </div>
                <p className="mt-1 truncate text-sm text-stone-600">{o.lines.map((l) => `${l.name} × ${l.qty}`).join(", ")}</p>
                <p className="mt-2 text-sm text-stone-500">
                  {rupees(o.bill.total)} · {new Date(o.placedAt).toLocaleString("en-IN", { day: "numeric", month: "short", hour: "numeric", minute: "2-digit" })}
                </p>
              </div>
            </a>
          );
        })}
      </div>
    </>
  );
}
