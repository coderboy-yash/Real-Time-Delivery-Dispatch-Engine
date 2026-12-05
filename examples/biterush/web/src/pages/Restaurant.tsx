import { useEffect, useState } from "react";
import { api, rupees, type MenuItem, type Order, type Restaurant } from "../lib/api";
import { go } from "../lib/route";
import { DELIVERY_RADIUS_M, address, changeQty, clearCart, distanceM, promiseMin, rememberOrder, useStore } from "../lib/store";
import { VegMark } from "../ui/Art";
import { DishArt, dishKind } from "../ui/DishArt";
import { Ticket, type TicketLine } from "../ui/Ticket";

export function RestaurantPage(props: { id: string }) {
  const [r, setR] = useState<Restaurant | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [vegOnly, setVegOnly] = useState(false);
  const s = useStore();
  const here = address(s);

  useEffect(() => {
    api<Restaurant>("GET", `/api/restaurants/${props.id}`).then(setR).catch((e) => setError(e.message));
  }, [props.id]);

  if (error) return <p className="text-brand">{error}</p>;
  if (!r) return <p className="text-stone-600">Loading the menu…</p>;
  const m = distanceM(here, r.location);
  const far = m > DELIVERY_RADIUS_M;
  const qtyOf = (id: string) => (s.cart.restaurant?.id === r.id ? (s.cart.lines.find((l) => l.item.id === id)?.qty ?? 0) : 0);

  return (
    <>
      <a href="#/" className="text-sm font-medium text-stone-600 hover:text-ink">
        ← All restaurants
      </a>
      <header className="mt-3 grid overflow-hidden rounded-[24px] bg-paper ring-1 ring-ink/8 sm:grid-cols-[280px_minmax(0,1fr)]">
        <DishArt kind={dishKind(r)} className="block h-44 w-full sm:h-full" scale={1.05} />
        <div className="p-6 sm:p-7">
          <h1 className="text-[clamp(30px,3.6vw,42px)] font-extrabold">{r.name}</h1>
          <p className="mt-1 text-lg text-stone-600">{r.cuisine}</p>
          <p className="text-sm text-stone-500">{r.address}</p>
          <div className="mt-5 flex flex-wrap gap-x-8 gap-y-3">
            <Fact big={`${r.rating.toFixed(1)} ★`} small="rating" tone="leaf" />
            <Fact big={far ? "—" : `${promiseMin(r, m)} min`} small={far ? "too far to deliver" : "to your door"} />
            <Fact big={`${(m / 1000).toFixed(1)} km`} small={`from ${here.label.toLowerCase()}`} />
            <Fact big={rupees(r.priceForTwo)} small="for two" />
          </div>
        </div>
      </header>

      <div className="mt-8 grid items-start gap-8 lg:grid-cols-[minmax(0,1fr)_380px]">
        <section className="rounded-[24px] bg-paper px-5 py-6 ring-1 ring-ink/8 sm:px-8">
          <div className="flex items-center justify-between gap-4">
            <h2 className="text-2xl font-extrabold">Menu</h2>
            <label className="flex cursor-pointer items-center gap-2 text-sm font-medium">
              <input type="checkbox" checked={vegOnly} onChange={(e) => setVegOnly(e.target.checked)} className="h-4 w-4 accent-[#1f8a3a]" />
              Veg only
            </label>
          </div>
          {r.menu?.map((sec) => {
            const items = sec.items.filter((i) => !vegOnly || i.veg);
            if (!items.length) return null;
            return (
              <div key={sec.section} className="mt-7">
                <h3 className="border-b-2 border-brand pb-1.5 text-lg font-bold text-brand">{sec.section}</h3>
                <ul>
                  {items.map((item) => (
                    <ItemRow key={item.id} item={item} qty={qtyOf(item.id)} onChange={(d) => changeQty(r, item, d)} />
                  ))}
                </ul>
              </div>
            );
          })}
        </section>
        <Cart r={r} far={far} distance={m} />
      </div>
    </>
  );
}

function Fact(props: { big: string; small: string; tone?: "leaf" }) {
  return (
    <div>
      <div className={`text-xl font-extrabold whitespace-nowrap ${props.tone === "leaf" ? "text-leaf" : ""}`}>{props.big}</div>
      <div className="text-xs text-stone-500">{props.small}</div>
    </div>
  );
}

function ItemRow(props: { item: MenuItem; qty: number; onChange: (delta: number) => void }) {
  const { item } = props;
  return (
    <li className="flex items-center gap-4 border-b border-dashed border-amber-200 py-4 last:border-0">
      <div className="min-w-0 flex-1">
        <div className="flex items-end">
          <VegMark veg={item.veg} />
          <span className="ml-2.5 font-semibold">{item.name}</span>
          <span className="leader" />
          <span className="font-bold tabular-nums">{rupees(item.price)}</span>
        </div>
        <p className="mt-1 pl-[26px] text-sm text-stone-500">
          {item.bestseller && <span className="mr-2 rounded bg-sun px-1.5 py-px text-xs font-bold text-ink">Bestseller</span>}
          {item.desc}
        </p>
      </div>
      <Stepper qty={props.qty} onChange={props.onChange} />
    </li>
  );
}

function Stepper(props: { qty: number; onChange: (delta: number) => void; small?: boolean }) {
  const size = props.small ? "h-8 w-[84px] text-sm" : "h-10 w-[96px]";
  if (props.qty === 0) {
    return (
      <button onClick={() => props.onChange(1)} className={`${size} shrink-0 rounded-xl bg-sun font-extrabold text-ink shadow-[0_3px_0_#d9a40d] hover:bg-yellow-300 active:translate-y-px active:shadow-none`}>
        Add
      </button>
    );
  }
  return (
    <div className={`${size} flex shrink-0 items-center justify-between rounded-xl bg-brand font-extrabold text-white shadow-[0_3px_0_#a8160f]`}>
      <button onClick={() => props.onChange(-1)} className="h-full px-3" aria-label="One less">
        −
      </button>
      <span className="tabular-nums">{props.qty}</span>
      <button onClick={() => props.onChange(1)} className="h-full px-3" aria-label="One more">
        +
      </button>
    </div>
  );
}

function Cart(props: { r: Restaurant; far: boolean; distance: number }) {
  const s = useStore();
  const here = address(s);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const lines = s.cart.restaurant?.id === props.r.id ? s.cart.lines : [];
  const ticketLines: TicketLine[] = lines.map((l) => ({ id: l.item.id, name: l.item.name, price: l.item.price, qty: l.qty, veg: l.item.veg }));
  // An estimate; the backend computes the real bill.
  const itemTotal = lines.reduce((n, l) => n + l.item.price * l.qty, 0);
  const bill = { itemTotal, deliveryFee: 25 + Math.max(0, Math.ceil((props.distance - 3000) / 1000)) * 8, platformFee: 5, taxes: Math.round(itemTotal * 0.05), total: 0 };
  bill.total = bill.itemTotal + bill.deliveryFee + bill.platformFee + bill.taxes;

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

  if (lines.length === 0) {
    return (
      <aside className="ticket rounded-t-2xl px-5 pt-5 pb-7 lg:sticky lg:top-24">
        <h2 className="text-xl font-extrabold">Your order</h2>
        <p className="rule mt-4 pt-4 text-sm text-stone-500">Nothing yet. Tap Add on any dish — your ticket builds up here.</p>
      </aside>
    );
  }
  return (
    <aside className="lg:sticky lg:top-24">
      <Ticket
        title="Your order"
        sub={props.r.name}
        lines={ticketLines}
        bill={bill}
        distanceKm={props.distance / 1000}
        stepper={(l) => <Stepper small qty={l.qty} onChange={(d) => changeQty(props.r, lines.find((x) => x.item.id === l.id)!.item, d)} />}
      >
        <div className="mt-5 rounded-xl bg-amber-50 px-3.5 py-3 text-sm ring-1 ring-amber-200">
          <span className="font-bold">{here.label}</span> <span className="text-stone-600">· {here.text}</span>
        </div>
        <button
          disabled={busy || props.far}
          onClick={place}
          className="mt-4 w-full rounded-xl bg-brand py-3.5 text-lg font-extrabold text-white shadow-[0_4px_0_#a8160f] enabled:hover:bg-[#c41f18] enabled:active:translate-y-px disabled:opacity-50"
        >
          {props.far ? "Too far to deliver" : busy ? "Placing your order…" : `Place order · ${rupees(bill.total)}`}
        </button>
        <p className="mt-2.5 text-center text-xs text-stone-500">Pay on delivery · demo, no payment taken</p>
        {error && <p className="mt-2 text-sm text-brand">{error}</p>}
      </Ticket>
    </aside>
  );
}
