import { useEffect, useMemo, useState } from "react";
import { api, rupees, type MenuItem, type Restaurant } from "../lib/api";
import { etaRange, offerTitle, ratingsLabel } from "../lib/offers";
import { DELIVERY_RADIUS_M, address, changeQty, distanceM, promiseMin, useStore } from "../lib/store";
import { VegMark } from "../ui/Art";
import { dishKind } from "../ui/DishArt";
import { DishPhoto } from "../ui/Photo";

export function RestaurantPage(props: { id: string }) {
  const [r, setR] = useState<Restaurant | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [vegOnly, setVegOnly] = useState(false);
  const [q, setQ] = useState("");
  const [closed, setClosed] = useState<Set<string>>(new Set());
  const s = useStore();
  const here = address(s);

  useEffect(() => {
    api<Restaurant>("GET", `/api/restaurants/${props.id}`).then(setR).catch((e) => setError(e.message));
  }, [props.id]);

  const sections = useMemo(() => {
    if (!r?.menu) return [];
    const needle = q.trim().toLowerCase();
    const keep = (i: MenuItem) => (!vegOnly || i.veg) && (!needle || `${i.name} ${i.desc}`.toLowerCase().includes(needle));
    const recommended = r.menu.flatMap((x) => x.items).filter((i) => i.bestseller && keep(i));
    return [...(recommended.length ? [{ section: "Recommended", items: recommended }] : []), ...r.menu.map((x) => ({ ...x, items: x.items.filter(keep) }))].filter((x) => x.items.length);
  }, [r, vegOnly, q]);

  if (error) return <p className="text-brand">{error}</p>;
  if (!r) return <p className="text-stone-600">Loading the menu…</p>;
  const m = distanceM(here, r.location);
  const far = m > DELIVERY_RADIUS_M;
  const mine = s.cart.restaurant?.id === r.id;
  const qtyOf = (id: string) => (mine ? (s.cart.lines.find((l) => l.item.id === id)?.qty ?? 0) : 0);
  const count = mine ? s.cart.lines.reduce((n, l) => n + l.qty, 0) : 0;
  const subtotal = mine ? s.cart.lines.reduce((n, l) => n + l.qty * l.item.price, 0) : 0;

  return (
    <div className="mx-auto max-w-[820px] pb-24">
      <nav className="text-sm text-stone-500">
        <a href="#/" className="hover:text-ink">
          Home
        </a>{" "}
        / Bengaluru / <span className="text-ink">{r.name}</span>
      </nav>
      <h1 className="mt-6 text-[32px] font-extrabold">{r.name}</h1>

      {/* Info card */}
      <section className="mt-4 rounded-[28px] bg-gradient-to-b from-white to-mist p-4 pt-0">
        <div className="overflow-hidden rounded-[22px] border border-ink/10 bg-white">
          <div className="grid sm:grid-cols-[minmax(0,1fr)_220px]">
            <div className="p-5">
              <div className="flex flex-wrap items-center gap-2 text-[17px] font-bold">
                <span className="flex h-5 w-5 items-center justify-center rounded-full bg-leaf text-[11px] text-white">★</span>
                {r.rating.toFixed(1)} ({ratingsLabel(r.ratingsCount)})<span className="text-stone-400">•</span>₹{r.priceForTwo} for two
              </div>
              <div className="mt-1 font-semibold text-brand underline underline-offset-4">{r.cuisine}</div>
              <ol className="mt-4 space-y-3 border-l-2 border-stone-300 pl-4 text-[15px]">
                <li className="relative">
                  <span className="absolute top-1.5 -left-[21px] h-2.5 w-2.5 rounded-full bg-stone-400" />
                  <b>Outlet</b> <span className="text-stone-500">{r.area}</span>
                </li>
                <li className="relative">
                  <span className="absolute top-1.5 -left-[21px] h-2.5 w-2.5 rounded-full bg-stone-400" />
                  <b>{far ? "Too far to deliver" : etaRange(promiseMin(r, m))}</b> <span className="text-stone-500">· {(m / 1000).toFixed(1)} km to {here.label.toLowerCase()}</span>
                </li>
              </ol>
            </div>
            <DishPhoto kind={dishKind(r)} alt={`${r.name}: ${r.cuisine}`} className="hidden h-full w-full sm:block" />
          </div>
          {r.offer && (
            <div className="flex items-center gap-2 border-t border-dashed border-ink/15 px-5 py-3 text-[15px] text-stone-600">
              <span className="font-bold text-brand">%</span> Applied automatically when your order qualifies
            </div>
          )}
        </div>
      </section>

      {/* Deals */}
      {r.offer && (
        <section className="mt-8">
          <h2 className="text-[22px] font-extrabold">Deals for you</h2>
          <div className="mt-4 flex gap-4 overflow-x-auto pb-2">
            <div className="flex min-w-[300px] items-center gap-4 rounded-[20px] border border-ink/10 p-4">
              <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-gradient-to-br from-brand to-[#ff7a45] text-xl font-extrabold text-white">%</span>
              <div>
                <div className="text-[17px] font-extrabold">{offerTitle(r.offer)}</div>
                <div className="text-sm font-semibold text-stone-500">
                  CODE {r.offer.code} · ABOVE ₹{r.offer.minOrder}
                </div>
              </div>
            </div>
            <div className="flex min-w-[300px] items-center gap-4 rounded-[20px] border border-ink/10 p-4">
              <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-sun text-xl font-extrabold text-ink">★</span>
              <div>
                <div className="text-[17px] font-extrabold">LIVE ORDER TRACKING</div>
                <div className="text-sm font-semibold text-stone-500">WATCH YOUR RIDER ON THE MAP</div>
              </div>
            </div>
          </div>
        </section>
      )}

      {/* Menu */}
      <div className="mt-10 text-center text-sm font-semibold tracking-[0.3em] text-stone-500">MENU</div>
      <label className="mt-4 flex items-center gap-3 rounded-2xl bg-mist px-5 py-3.5">
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Search for dishes" className="w-full bg-transparent text-[16px] outline-none placeholder:text-stone-500" />
        <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="#55555c" strokeWidth="2.2" strokeLinecap="round" aria-hidden>
          <circle cx="11" cy="11" r="7" />
          <path d="M20 20l-4-4" />
        </svg>
      </label>
      <div className="mt-4 flex items-center gap-3 border-b border-ink/10 pb-5">
        <button
          onClick={() => setVegOnly((v) => !v)}
          className={`flex items-center gap-2 rounded-full border px-4 py-2 text-[15px] font-medium ${vegOnly ? "border-leaf bg-green-50 text-leaf" : "border-ink/15"}`}
        >
          <VegMark veg /> Veg only
        </button>
      </div>

      {sections.length === 0 && <p className="py-10 text-center text-stone-500">No dishes match.</p>}
      {sections.map((sec) => {
        const open = !closed.has(sec.section);
        return (
          <section key={sec.section} className="border-b-[14px] border-mist">
            <button
              onClick={() =>
                setClosed((c) => {
                  const n = new Set(c);
                  if (n.has(sec.section)) n.delete(sec.section);
                  else n.add(sec.section);
                  return n;
                })
              }
              className="flex w-full items-center justify-between py-6 text-left"
            >
              <h3 className="text-[20px] font-extrabold">
                {sec.section} ({sec.items.length})
              </h3>
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" className={open ? "rotate-180" : ""} aria-hidden>
                <path d="M6 9l6 6 6-6" />
              </svg>
            </button>
            {open &&
              sec.items.map((item) => (
                <Dish key={`${sec.section}-${item.id}`} item={item} kind={dishKind(r)} qty={qtyOf(item.id)} disabled={far} onChange={(d) => changeQty(r, item, d)} />
              ))}
          </section>
        );
      })}

      {/* Cart bar */}
      {count > 0 && (
        <a
          href="#/checkout"
          className="fixed inset-x-4 bottom-5 z-30 mx-auto flex max-w-[820px] items-center justify-between rounded-2xl bg-brand px-6 py-4 font-bold text-white shadow-[0_14px_36px_rgba(224,38,27,.45)]"
        >
          <span>
            {count} item{count > 1 ? "s" : ""} added · {rupees(subtotal)}
          </span>
          <span className="flex items-center gap-2">
            View cart
            <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinejoin="round" aria-hidden>
              <path d="M5 8h14l-1 12H6L5 8z" />
              <path d="M9 8V6a3 3 0 0 1 6 0v2" />
            </svg>
          </span>
        </a>
      )}
    </div>
  );
}

/** A dish: details on the left, its photo on the right with ADD on it. */
function Dish(props: { item: MenuItem; kind: ReturnType<typeof dishKind>; qty: number; disabled: boolean; onChange: (d: number) => void }) {
  const { item } = props;
  return (
    <div className="flex gap-6 border-t border-ink/8 py-7 first:border-0">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <VegMark veg={item.veg} />
          {item.bestseller && <span className="text-sm font-bold text-[#ee6a1b]">★ Bestseller</span>}
        </div>
        <h4 className="mt-1.5 text-[19px] font-bold text-stone-800">{item.name}</h4>
        <div className="mt-0.5 text-[17px] font-semibold">{rupees(item.price)}</div>
        <p className="mt-3 line-clamp-2 text-[15px] text-stone-500">{item.desc}</p>
      </div>
      <div className="relative w-[156px] shrink-0 pb-4">
        {item.photo ? (
          <DishPhoto kind={props.kind} src={item.photo} alt={item.name} className="h-[144px] w-[156px] rounded-[18px]" />
        ) : (
          <div className="h-[64px]" />
        )}
        <div className="absolute inset-x-0 bottom-0 flex justify-center">
          <AddButton qty={props.qty} disabled={props.disabled} onChange={props.onChange} />
        </div>
      </div>
    </div>
  );
}

export function AddButton(props: { qty: number; disabled?: boolean; onChange: (d: number) => void; small?: boolean }) {
  const size = props.small ? "h-9 w-[96px] text-[15px]" : "h-11 w-[120px] text-[18px]";
  if (props.qty === 0)
    return (
      <button
        disabled={props.disabled}
        onClick={() => props.onChange(1)}
        className={`${size} rounded-xl border border-ink/10 bg-white font-extrabold text-brand shadow-[0_6px_16px_rgba(0,0,0,.12)] hover:bg-red-50 disabled:opacity-40`}
      >
        ADD
      </button>
    );
  return (
    <div className={`${size} flex items-center justify-between rounded-xl border border-ink/10 bg-white font-extrabold text-brand shadow-[0_6px_16px_rgba(0,0,0,.12)]`}>
      <button onClick={() => props.onChange(-1)} className="h-full px-3.5" aria-label="One less">
        −
      </button>
      <span className="tabular-nums">{props.qty}</span>
      <button onClick={() => props.onChange(1)} className="h-full px-3.5" aria-label="One more">
        +
      </button>
    </div>
  );
}
