import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { AddressPicker, Brand, CartButton, SearchIcon, Wrap } from "../App";
import { api, type Restaurant } from "../lib/api";
import { etaRange, offerTitle } from "../lib/offers";
import { hashParam } from "../lib/route";
import { DELIVERY_RADIUS_M, address, distanceM, promiseMin, useStore } from "../lib/store";
import { dishKind, type DishKind } from "../ui/DishArt";
import { DishPhoto } from "../ui/Photo";

/** "Order our best food options": round plates, two rows. */
const BEST: { label: string; kind: DishKind; photo: string }[] = [
  { label: "North Indian", kind: "thali", photo: "/photos/items/butter-chicken.jpg" },
  { label: "Biryani", kind: "biryani", photo: "/photos/items/chicken-dum.jpg" },
  { label: "Dosa", kind: "dosa", photo: "/photos/items/masala-dosa.jpg" },
  { label: "Pizza", kind: "pizza", photo: "/photos/items/margherita.jpg" },
  { label: "Noodles", kind: "noodles", photo: "/photos/items/hakka-noodles.jpg" },
  { label: "Momos", kind: "momos", photo: "/photos/items/momos.jpg" },
  { label: "Paneer tikka", kind: "kebab", photo: "/photos/items/paneer-tikka.jpg" },
  { label: "Chaat", kind: "chaat", photo: "/photos/items/dahi-papdi.jpg" },
  { label: "Pasta", kind: "pizza", photo: "/photos/items/arrabbiata.jpg" },
  { label: "Tandoori", kind: "kebab", photo: "/photos/items/tandoori-chicken.jpg" },
  { label: "Idli vada", kind: "dosa", photo: "/photos/items/idli-vada.jpg" },
  { label: "Salads", kind: "bowl", photo: "/photos/items/millet-bowl.jpg" },
  { label: "Fried rice", kind: "noodles", photo: "/photos/items/chicken-fried-rice.jpg" },
  { label: "Vada pav", kind: "chaat", photo: "/photos/items/vada-pav.jpg" },
  { label: "Desserts", kind: "coffee", photo: "/photos/items/tiramisu.jpg" },
  { label: "Filter coffee", kind: "coffee", photo: "/photos/items/filter-coffee.jpg" },
];

type Row = { r: Restaurant; m: number; kind: DishKind; eta: number };
type Sort = "relevance" | "time" | "rating" | "costLow" | "costHigh";

const QUICK: { id: string; label: string; test: (x: Row) => boolean }[] = [
  { id: "near", label: "Within 5 km", test: (x) => x.m <= 5000 },
  { id: "fast", label: "Fast delivery", test: (x) => x.eta <= 30 },
  { id: "rated", label: "Rating 4.5+", test: (x) => x.r.rating >= 4.5 },
  { id: "veg", label: "Pure veg", test: (x) => !!x.r.pureVeg },
  { id: "offers", label: "Offers", test: (x) => !!x.r.offer },
  { id: "low", label: "Less than ₹400", test: (x) => x.r.priceForTwo < 400 },
];

export function Home() {
  const s = useStore();
  const here = address(s);
  const [list, setList] = useState<Restaurant[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [kind, setKind] = useState<{ label: string; kind: DishKind } | null>(null);
  const [quick, setQuick] = useState<Set<string>>(new Set());
  const [sort, setSort] = useState<Sort>("relevance");
  const [q, setQ] = useState(hashParam("q"));
  const listTop = useRef<HTMLDivElement>(null);

  useEffect(() => {
    api<{ restaurants: Restaurant[] }>("GET", "/api/restaurants")
      .then((r) => setList(r.restaurants))
      .catch((e) => setError(String(e.message ?? e)));
    if (hashParam("q")) setTimeout(() => listTop.current?.scrollIntoView({ block: "start" }), 300);
  }, []);

  const rows: Row[] = useMemo(
    () =>
      (list ?? []).map((r) => {
        const m = distanceM(here, r.location);
        return { r, m, kind: dishKind(r), eta: promiseMin(r, m) };
      }),
    [list, here],
  );
  const top = rows.filter((x) => x.m <= DELIVERY_RADIUS_M).sort((a, b) => (b.r.ratingsCount ?? 0) - (a.r.ratingsCount ?? 0));
  const bestOffer = Math.max(0, ...rows.map((x) => (x.r.offer?.type === "percent" ? x.r.offer.pct : 0)));

  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const out = rows
      .filter((x) => !kind || x.kind === kind.kind)
      .filter((x) => QUICK.every((f) => !quick.has(f.id) || f.test(x)))
      .filter((x) => !needle || `${x.r.name} ${x.r.cuisine} ${x.r.area}`.toLowerCase().includes(needle));
    const by: Record<Sort, (a: Row, b: Row) => number> = {
      relevance: (a, b) => a.m - b.m,
      time: (a, b) => a.eta - b.eta,
      rating: (a, b) => b.r.rating - a.r.rating,
      costLow: (a, b) => a.r.priceForTwo - b.r.priceForTwo,
      costHigh: (a, b) => b.r.priceForTwo - a.r.priceForTwo,
    };
    return out.sort((a, b) => Number(a.m > DELIVERY_RADIUS_M) - Number(b.m > DELIVERY_RADIUS_M) || by[sort](a, b));
  }, [rows, kind, quick, sort, q]);

  const toList = () => listTop.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  const toggle = (id: string) =>
    setQuick((cur) => {
      const next = new Set(cur);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  return (
    <>
      {/* ---- The red band: header, promise, where + what, three doors ---- */}
      <section className="relative overflow-hidden bg-brand text-white">
        <img src="/photos/items/paneer-tikka.jpg" alt="" className="pointer-events-none absolute top-[150px] -left-[90px] hidden h-[300px] w-[300px] rotate-[-14deg] rounded-[44px] object-cover shadow-[0_24px_60px_rgba(0,0,0,.35)] xl:block" />
        <img src="/photos/items/hakka-noodles.jpg" alt="" className="pointer-events-none absolute top-[110px] -right-[80px] hidden h-[280px] w-[280px] rotate-[12deg] rounded-full object-cover shadow-[0_24px_60px_rgba(0,0,0,.35)] xl:block" />
        <Wrap className="relative">
          <div className="flex h-[96px] items-center gap-6">
            <Brand onRed />
            <div className="ml-auto">
              <CartButton onRed />
            </div>
          </div>

          <h1 className="mx-auto mt-10 max-w-[18ch] text-center text-[clamp(34px,4.4vw,56px)] leading-[1.08] font-extrabold">
            Hot food from Bengaluru's best kitchens. Fast.
          </h1>
          <div className="mx-auto mt-8 grid max-w-[820px] gap-3 sm:grid-cols-[minmax(0,.85fr)_minmax(0,1.15fr)]">
            <AddressPicker big />
            <form
              onSubmit={(e) => {
                e.preventDefault();
                toList();
              }}
              className="flex h-[60px] items-center gap-3 rounded-2xl bg-white px-5 text-ink"
            >
              <input
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder="Search for restaurant, dish or cuisine"
                className="w-full bg-transparent text-[16px] outline-none placeholder:text-stone-500"
              />
              <button aria-label="Search">
                <SearchIcon />
              </button>
            </form>
          </div>

          <div className="mt-12 grid gap-5 pb-14 md:grid-cols-3">
            <Door title="Food delivery" sub="From restaurants" offer={`Upto ${bestOffer || 50}% off`} photo="/photos/items/chicken-dum.jpg" onClick={toList} />
            <Door title="Live tracking" sub="Watch it reach you" offer="Every order, on the map" photo="/photos/thali.jpg" href="#/orders" />
            <Door title="Partner with us" sub="Restaurants & riders" offer="Join BiteRush" photo="/photos/items/masala-dosa.jpg" href="#/admin/restaurants" />
          </div>
        </Wrap>
      </section>

      <Wrap className="pt-14">
        {/* ---- Order our best food options ---- */}
        <Shelf title="Order our best food options">
          <div className="grid grid-flow-col grid-rows-2 gap-x-6 gap-y-6">
            {BEST.map((b) => (
              <button
                key={b.label}
                onClick={() => {
                  setKind((cur) => (cur?.label === b.label ? null : b));
                  toList();
                }}
                className="group flex w-[132px] flex-col items-center gap-3"
              >
                <span className={`block h-[124px] w-[124px] overflow-hidden rounded-full shadow-[0_10px_22px_rgba(0,0,0,.18)] ring-4 transition ${kind?.label === b.label ? "ring-brand" : "ring-white group-hover:ring-sun"}`}>
                  <DishPhoto kind={b.kind} src={b.photo} alt="" className="h-full w-full transition duration-300 group-hover:scale-110" />
                </span>
                <span className="text-[17px] text-stone-700">{b.label}</span>
              </button>
            ))}
          </div>
        </Shelf>

        {/* ---- Top chains ---- */}
        <div className="mt-16" />
        <Shelf title="Top restaurant chains in Bengaluru">
          <div className="flex gap-6">
            {top.map((x) => (
              <div key={x.r.id} className="w-[300px] shrink-0">
                <Card row={x} />
              </div>
            ))}
          </div>
        </Shelf>

        {/* ---- Everything, with filters ---- */}
        <div ref={listTop} className="mt-16 scroll-mt-4">
          <h2 className="text-[26px] font-bold">{shown.length} restaurants to explore</h2>
          <div className="sticky top-0 z-20 -mx-4 flex flex-wrap items-center gap-2.5 bg-white/95 px-4 py-4 backdrop-blur sm:mx-0 sm:px-0">
            <label className="relative">
              <select
                value={sort}
                onChange={(e) => setSort(e.target.value as Sort)}
                className="appearance-none rounded-full border border-ink/15 bg-white py-2.5 pr-10 pl-5 text-[15px] font-medium"
              >
                <option value="relevance">Sort by: Relevance</option>
                <option value="time">Delivery time</option>
                <option value="rating">Rating</option>
                <option value="costLow">Cost: low to high</option>
                <option value="costHigh">Cost: high to low</option>
              </select>
              <svg className="pointer-events-none absolute top-1/2 right-4 -translate-y-1/2" width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="3" aria-hidden>
                <path d="M6 9l6 6 6-6" />
              </svg>
            </label>
            {kind && (
              <Pill on onClick={() => setKind(null)}>
                {kind.label} ✕
              </Pill>
            )}
            {q && (
              <Pill on onClick={() => setQ("")}>
                “{q}” ✕
              </Pill>
            )}
            {QUICK.map((f) => (
              <Pill key={f.id} on={quick.has(f.id)} onClick={() => toggle(f.id)}>
                {f.label}
                {quick.has(f.id) && " ✕"}
              </Pill>
            ))}
          </div>

          {error && <p className="mt-4 text-brand">{error}</p>}
          {list && shown.length === 0 && (
            <div className="mt-6 rounded-3xl bg-mist p-10 text-center">
              <p className="text-lg font-bold">No restaurants match these filters</p>
              <button
                onClick={() => {
                  setQuick(new Set());
                  setKind(null);
                  setQ("");
                }}
                className="mt-4 rounded-full bg-brand px-6 py-2.5 font-semibold text-white"
              >
                Clear filters
              </button>
            </div>
          )}
          <div className="mt-4 grid grid-cols-1 gap-x-7 gap-y-8 sm:grid-cols-2 lg:grid-cols-3">
            {shown.map((x) => (
              <Card key={x.r.id} row={x} />
            ))}
          </div>
        </div>
      </Wrap>
    </>
  );
}

/** One of the three big white cards on the red band. */
function Door(props: { title: string; sub: string; offer: string; photo: string; href?: string; onClick?: () => void }) {
  const body = (
    <>
      <div className="relative z-10">
        <div className="text-[30px] leading-none font-extrabold tracking-tight text-ink uppercase">{props.title}</div>
        <div className="mt-2 text-[17px] font-semibold tracking-wide text-stone-500 uppercase">{props.sub}</div>
        <div className="mt-4 inline-block rounded-full bg-gradient-to-r from-red-50 to-transparent py-1.5 pr-6 pl-3 text-[16px] font-bold text-brand uppercase">{props.offer}</div>
      </div>
      <span className="absolute bottom-6 left-6 z-10 flex h-12 w-12 items-center justify-center rounded-full bg-brand text-white transition group-hover:translate-x-1">
        <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" aria-hidden>
          <path d="M5 12h14M13 6l6 6-6 6" />
        </svg>
      </span>
      <img src={props.photo} alt="" className="absolute -right-10 -bottom-10 h-[200px] w-[200px] rounded-full object-cover shadow-[0_16px_30px_rgba(0,0,0,.2)] transition duration-300 group-hover:scale-105" />
    </>
  );
  const cls = "group relative flex h-[280px] flex-col items-start justify-start overflow-hidden rounded-[36px] bg-white p-7 text-left";
  return props.href ? (
    <a href={props.href} className={cls}>
      {body}
    </a>
  ) : (
    <button onClick={props.onClick} className={cls}>
      {body}
    </button>
  );
}

/** A titled horizontal row with arrow buttons. */
function Shelf(props: { title: string; children: ReactNode }) {
  const track = useRef<HTMLDivElement>(null);
  const move = (dir: number) => track.current?.scrollBy({ left: dir * track.current.clientWidth * 0.8, behavior: "smooth" });
  return (
    <section>
      <div className="mb-6 flex items-center justify-between gap-4">
        <h2 className="text-[26px] font-bold">{props.title}</h2>
        <div className="flex gap-2.5">
          {[-1, 1].map((d) => (
            <button
              key={d}
              onClick={() => move(d)}
              aria-label={d < 0 ? "Scroll left" : "Scroll right"}
              className="flex h-10 w-10 items-center justify-center rounded-full bg-mist hover:bg-stone-200"
            >
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.4" strokeLinecap="round" aria-hidden>
                <path d={d < 0 ? "M19 12H5M11 6l-6 6 6 6" : "M5 12h14M13 6l6 6-6 6"} />
              </svg>
            </button>
          ))}
        </div>
      </div>
      <div ref={track} className="-mx-2 overflow-x-auto scroll-smooth px-2 pt-1 pb-3 [scrollbar-width:none]">
        {props.children}
      </div>
    </section>
  );
}

function Pill(props: { on?: boolean; onClick: () => void; children: ReactNode }) {
  return (
    <button
      onClick={props.onClick}
      className={`rounded-full border px-5 py-2.5 text-[15px] font-medium whitespace-nowrap ${
        props.on ? "border-brand bg-red-50 text-brand" : "border-ink/15 bg-white text-ink hover:border-ink/40"
      }`}
    >
      {props.children}
    </button>
  );
}

/** Restaurant card: photo with the name and rating on it; details and the
 *  offer underneath. */
function Card(props: { row: Row }) {
  const { r, m, kind, eta } = props.row;
  const far = m > DELIVERY_RADIUS_M;
  return (
    <a
      href={far ? undefined : `#/r/${r.id}`}
      className={`group block overflow-hidden rounded-[22px] bg-white shadow-[0_2px_14px_rgba(0,0,0,.08)] ring-1 ring-ink/6 transition ${far ? "cursor-not-allowed opacity-55 grayscale" : "hover:-translate-y-1 hover:shadow-[0_10px_28px_rgba(0,0,0,.14)]"}`}
    >
      <div className="relative h-[210px] overflow-hidden">
        <DishPhoto kind={kind} alt={`${r.name}: ${r.cuisine}`} className="h-full w-full transition duration-500 group-hover:scale-105" />
        <div className="absolute inset-x-0 bottom-0 h-28 bg-gradient-to-t from-black/80 to-transparent" />
        <div className="absolute inset-x-4 bottom-3 flex items-end justify-between gap-3">
          <h3 className="truncate text-[24px] leading-tight font-bold text-white">{r.name}</h3>
          <span className="flex shrink-0 items-center gap-1 text-[18px] font-bold text-white">
            <span className="flex h-5 w-5 items-center justify-center rounded-full bg-leaf text-[11px]">★</span>
            {r.rating.toFixed(1)}
          </span>
        </div>
      </div>
      <div className="p-4">
        <div className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-1 text-[15px] text-stone-600">
          <span className="truncate">{r.cuisine}</span>
          <span className="text-right whitespace-nowrap">₹{r.priceForTwo} for two</span>
          <span className="truncate">{r.area}, Bengaluru</span>
          <span className="text-right whitespace-nowrap">{(m / 1000).toFixed(1)} km</span>
        </div>
        <div className="mt-3 flex items-center gap-2 text-[14px] font-semibold text-ink">
          <ClockIcon /> {far ? "Too far to deliver here" : etaRange(eta)}
          {r.pureVeg && <span className="ml-auto rounded-md bg-green-50 px-2 py-0.5 text-xs font-bold text-leaf">Pure veg</span>}
        </div>
        {r.offer && !far && (
          <div className="mt-3 rounded-xl bg-gradient-to-r from-red-50 to-amber-50 px-3.5 py-2.5 text-[15px] font-semibold text-brand">
            {offerTitle(r.offer).replace(/(\w)(\w*)/g, (_m, a: string, b: string) => a + b.toLowerCase())} · code {r.offer.code}
          </div>
        )}
      </div>
    </a>
  );
}

function ClockIcon() {
  return (
    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" aria-hidden>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 2" />
    </svg>
  );
}
