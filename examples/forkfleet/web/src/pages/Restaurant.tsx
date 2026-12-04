import { useEffect, useState } from "react";
import { api, rupees, type MenuItem, type Order, type Restaurant } from "../lib/api";
import { go } from "../lib/route";
import { DELIVERY_RADIUS_M, address, changeQty, clearCart, distanceM, promiseMin, rememberOrder, useStore } from "../lib/store";
import { Art, VegMark } from "../ui/Art";

export function RestaurantPage(props: { id: string }) {
  const [r, setR] = useState<Restaurant | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [vegOnly, setVegOnly] = useState(false);
  const s = useStore();
  const here = address(s);

  useEffect(() => {
    api<Restaurant>("GET", `/api/restaurants/${props.id}`).then(setR).catch((e) => setError(e.message));
  }, [props.id]);

  if (error) return <p className="text-red-700">{error}</p>;
  if (!r) return <p className="text-stone-500">Loading…</p>;
  const m = distanceM(here, r.location);

  return (
    <div className="grid grid-cols-1 gap-8 lg:grid-cols-[1fr_360px]">
      <div>
        <div className="flex overflow-hidden rounded-2xl border border-stone-200 bg-white">
          <Art r={r} className="w-44 shrink-0" big />
          <div className="p-5">
            <h1 className="text-2xl font-extrabold">{r.name}</h1>
            <p className="text-stone-500">{r.cuisine}</p>
            <p className="mt-1 text-sm text-stone-500">{r.address}</p>
            <div className="mt-3 flex gap-4 text-sm">
              <span className="rounded-md bg-green-700 px-2 py-0.5 font-bold text-white">★ {r.rating}</span>
              <span className="font-medium">{m > DELIVERY_RADIUS_M ? "Too far from your address" : `${promiseMin(r, m)} min`}</span>
              <span className="text-stone-500">{(m / 1000).toFixed(1)} km away</span>
            </div>
          </div>
        </div>

        <label className="mt-5 flex items-center gap-2 text-sm font-medium">
          <input type="checkbox" checked={vegOnly} onChange={(e) => setVegOnly(e.target.checked)} className="accent-green-700" />
          Veg only
        </label>

        {r.menu?.map((sec) => {
          const items = sec.items.filter((i) => !vegOnly || i.veg);
          if (!items.length) return null;
          return (
            <section key={sec.section} className="mt-6">
              <h2 className="mb-2 text-lg font-bold">{sec.section}</h2>
              <div className="divide-y divide-stone-200 rounded-2xl border border-stone-200 bg-white">
                {items.map((item) => (
                  <ItemRow key={item.id} r={r} item={item} qty={s.cart.restaurant?.id === r.id ? (s.cart.lines.find((l) => l.item.id === item.id)?.qty ?? 0) : 0} />
                ))}
              </div>
            </section>
          );
        })}
      </div>
      <CartPanel r={r} far={m > DELIVERY_RADIUS_M} distance={m} />
    </div>
  );
}

function ItemRow(props: { r: Restaurant; item: MenuItem; qty: number }) {
  const { item } = props;
  return (
    <div className="flex items-center gap-4 p-4">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <VegMark veg={item.veg} />
          {item.bestseller && <span className="text-xs font-semibold text-amber-600">★ Bestseller</span>}
        </div>
        <div className="mt-0.5 font-semibold">{item.name}</div>
        <div className="text-sm font-medium">{rupees(item.price)}</div>
        <div className="mt-0.5 text-sm text-stone-500">{item.desc}</div>
      </div>
      <Stepper qty={props.qty} onChange={(d) => changeQty(props.r, item, d)} />
    </div>
  );
}

function Stepper(props: { qty: number; onChange: (delta: number) => void }) {
  if (props.qty === 0) {
    return (
      <button onClick={() => props.onChange(1)} className="w-24 rounded-lg border border-stone-300 bg-white py-1.5 text-sm font-bold text-brand shadow-sm hover:bg-teal-50">
        ADD
      </button>
    );
  }
  return (
    <div className="flex w-24 items-center justify-between rounded-lg bg-brand py-1.5 text-sm font-bold text-white shadow-sm">
      <button onClick={() => props.onChange(-1)} className="px-3">
        −
      </button>
      {props.qty}
      <button onClick={() => props.onChange(1)} className="px-3">
        +
      </button>
    </div>
  );
}

function CartPanel(props: { r: Restaurant; far: boolean; distance: number }) {
  const s = useStore();
  const here = address(s);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const mine = s.cart.restaurant?.id === props.r.id;
  const lines = mine ? s.cart.lines : [];
  const itemTotal = lines.reduce((n, l) => n + l.item.price * l.qty, 0);
  // An estimate; the backend computes the real bill.
  const deliveryFee = 25 + Math.max(0, Math.ceil((props.distance - 3000) / 1000)) * 8;
  const taxes = Math.round(itemTotal * 0.05);
  const total = itemTotal + deliveryFee + 5 + taxes;

  const place = async () => {
    setBusy(true);
    setError(null);
    try {
      const order = await api<Order>("POST", "/api/orders", {
        restaurantId: props.r.id,
        items: lines.map((l) => ({ id: l.item.id, qty: l.qty })),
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
    <aside className="h-fit rounded-2xl border border-stone-200 bg-white p-5 lg:sticky lg:top-24">
      <h2 className="text-lg font-bold">Your order</h2>
      {lines.length === 0 ? (
        <p className="mt-3 text-sm text-stone-500">Your cart is empty. Add something tasty from the menu.</p>
      ) : (
        <>
          <ul className="mt-3 space-y-2 text-sm">
            {lines.map((l) => (
              <li key={l.item.id} className="flex items-center gap-2">
                <VegMark veg={l.item.veg} />
                <span className="flex-1">
                  {l.item.name} × {l.qty}
                </span>
                <span className="font-medium">{rupees(l.item.price * l.qty)}</span>
              </li>
            ))}
          </ul>
          <dl className="mt-4 space-y-1 border-t border-dashed border-stone-300 pt-3 text-sm text-stone-600">
            <Row k="Item total" v={rupees(itemTotal)} />
            <Row k={`Delivery fee · ${(props.distance / 1000).toFixed(1)} km`} v={rupees(deliveryFee)} />
            <Row k="Platform fee" v={rupees(5)} />
            <Row k="GST (5%)" v={rupees(taxes)} />
            <div className="flex justify-between border-t border-stone-200 pt-2 text-base font-bold text-ink">
              <span>To pay</span>
              <span>{rupees(total)}</span>
            </div>
          </dl>
          <div className="mt-4 rounded-xl bg-stone-50 p-3 text-sm">
            <div className="text-xs font-semibold tracking-wide text-stone-500 uppercase">Delivering to</div>
            <div className="font-semibold">{here.label}</div>
            <div className="text-stone-500">{here.text}</div>
          </div>
          <button
            disabled={busy || props.far}
            onClick={place}
            className="mt-4 w-full rounded-xl bg-brand py-3 font-bold text-white enabled:hover:bg-brand-dark disabled:opacity-50"
          >
            {props.far ? "Too far to deliver" : busy ? "Placing order…" : `Place order · ${rupees(total)}`}
          </button>
          <p className="mt-2 text-center text-xs text-stone-400">Pay on delivery (demo — no payment taken)</p>
        </>
      )}
      {error && <p className="mt-2 text-sm text-red-700">{error}</p>}
    </aside>
  );
}

function Row(props: { k: string; v: string }) {
  return (
    <div className="flex justify-between">
      <dt>{props.k}</dt>
      <dd>{props.v}</dd>
    </div>
  );
}
