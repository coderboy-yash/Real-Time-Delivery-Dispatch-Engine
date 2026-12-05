import { useEffect, useState } from "react";
import { api, rupees, type Order, type Restaurant } from "../lib/api";
import { estimateBill } from "../lib/offers";
import { go } from "../lib/route";
import { ADDRESSES, address, changeQty, clearCart, distanceM, rememberOrder, setAddress, useStore, DELIVERY_RADIUS_M } from "../lib/store";
import { VegMark } from "../ui/Art";
import { BillDetails } from "../ui/Bill";
import { dishKind } from "../ui/DishArt";
import { DishPhoto } from "../ui/Photo";
import { AddButton } from "./Restaurant";

/** Checkout: where it goes, how it's paid, what's in it, what it costs. */
export function CheckoutPage() {
  const s = useStore();
  const here = address(s);
  const [r, setR] = useState<Restaurant | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const cartRestaurant = s.cart.restaurant?.id;

  useEffect(() => {
    if (cartRestaurant) api<Restaurant>("GET", `/api/restaurants/${cartRestaurant}`).then(setR).catch(() => setR(null));
  }, [cartRestaurant]);

  if (!cartRestaurant || s.cart.lines.length === 0) {
    return (
      <div className="mx-auto max-w-md py-16 text-center">
        <img src="/photos/thali.jpg" alt="" className="mx-auto h-48 w-48 rounded-full object-cover opacity-90" />
        <h1 className="mt-6 text-2xl font-extrabold">Your cart is empty</h1>
        <p className="mt-1 text-stone-500">Good food is always cooking. Go ahead, order some yummy items from the menu.</p>
        <a href="#/" className="mt-6 inline-block rounded-xl bg-brand px-6 py-3 font-bold text-white">
          See restaurants near you
        </a>
      </div>
    );
  }
  if (!r) return <p className="text-stone-600">Loading your cart…</p>;

  const m = distanceM(here, r.location);
  const far = m > DELIVERY_RADIUS_M;
  const itemTotal = s.cart.lines.reduce((n, l) => n + l.item.price * l.qty, 0);
  const bill = estimateBill(r, itemTotal, m);

  const place = async () => {
    setBusy(true);
    setError(null);
    try {
      const order = await api<Order>("POST", "/api/orders", {
        restaurantId: r.id,
        items: s.cart.lines.map((l) => ({ id: l.item.id, qty: l.qty })),
        address: { label: here.label, text: here.text, lat: here.lat, lng: here.lng },
      });
      rememberOrder(order.id);
      clearCart();
      go(`#/order/${order.id}`);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_400px]">
      <div className="space-y-5">
        <section className="rounded-[24px] bg-white p-6 ring-1 ring-ink/8">
          <h2 className="text-[20px] font-extrabold">Delivery address</h2>
          <p className="text-sm text-stone-500">Choose where your food goes</p>
          <div className="mt-4 grid gap-3 sm:grid-cols-2">
            {ADDRESSES.map((a) => {
              const reach = distanceM(a, r.location) <= DELIVERY_RADIUS_M;
              const on = a.id === here.id;
              return (
                <button
                  key={a.id}
                  disabled={!reach}
                  onClick={() => setAddress(a.id)}
                  className={`rounded-2xl border-2 p-4 text-left transition disabled:opacity-40 ${on ? "border-brand bg-red-50" : "border-ink/10 hover:border-ink/30"}`}
                >
                  <div className="flex items-center justify-between font-bold">
                    {a.label}
                    {on && <span className="rounded-full bg-brand px-2 py-0.5 text-xs text-white">Delivering here</span>}
                  </div>
                  <div className="mt-1 text-sm text-stone-600">{a.text}</div>
                  <div className="mt-2 text-xs font-semibold text-stone-500">{reach ? `${(distanceM(a, r.location) / 1000).toFixed(1)} km from ${r.name}` : "Too far for this restaurant"}</div>
                </button>
              );
            })}
          </div>
        </section>
        <section className="rounded-[24px] bg-white p-6 ring-1 ring-ink/8">
          <h2 className="text-[20px] font-extrabold">Payment</h2>
          <div className="mt-4 flex items-center gap-3 rounded-2xl border-2 border-brand bg-red-50 p-4">
            <span className="flex h-10 w-10 items-center justify-center rounded-full bg-white text-lg">₹</span>
            <div>
              <div className="font-bold">Pay on delivery</div>
              <div className="text-sm text-stone-600">Cash or UPI to your delivery partner · demo, nothing is charged</div>
            </div>
          </div>
        </section>
      </div>

      <aside className="rounded-[24px] bg-white p-6 ring-1 ring-ink/8 lg:sticky lg:top-28">
        <a href={`#/r/${r.id}`} className="flex items-center gap-4">
          <DishPhoto kind={dishKind(r)} alt="" className="h-14 w-14 shrink-0 rounded-xl" />
          <div className="min-w-0">
            <div className="truncate text-lg font-extrabold">{r.name}</div>
            <div className="text-sm text-stone-500">{r.area}</div>
          </div>
        </a>
        <ul className="mt-5 space-y-4 border-t border-ink/8 pt-5">
          {s.cart.lines.map((l) => (
            <li key={l.item.id} className="flex items-center gap-3">
              <VegMark veg={l.item.veg} />
              <span className="min-w-0 flex-1 text-[15px]">{l.item.name}</span>
              <AddButton small qty={l.qty} onChange={(d) => changeQty(r, l.item, d)} />
              <span className="w-16 text-right text-[15px] tabular-nums">{rupees(l.item.price * l.qty)}</span>
            </li>
          ))}
        </ul>
        {r.offer && !bill.discount && (
          <div className="mt-4 rounded-xl bg-amber-50 px-3 py-2 text-sm font-semibold text-amber-800">
            Add {rupees(r.offer.minOrder - itemTotal)} more to unlock {r.offer.code}
          </div>
        )}
        <div className="mt-5 border-t border-ink/8 pt-5">
          <BillDetails bill={bill} distanceKm={m / 1000} />
        </div>
        <button
          disabled={busy || far}
          onClick={place}
          className="mt-6 w-full rounded-2xl bg-brand py-4 text-lg font-extrabold text-white shadow-[0_10px_24px_rgba(224,38,27,.35)] enabled:hover:bg-brand-dark disabled:opacity-50"
        >
          {far ? "Too far to deliver" : busy ? "Placing your order…" : `Place order · ${rupees(bill.total)}`}
        </button>
        {error && <p className="mt-2 text-sm text-brand">{error}</p>}
      </aside>
    </div>
  );
}
