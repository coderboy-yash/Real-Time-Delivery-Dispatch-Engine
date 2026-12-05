import { useEffect, useMemo, useState } from "react";
import { Wrap } from "../App";
import { api, type Restaurant } from "../lib/api";
import { DELIVERY_RADIUS_M, address, distanceM, promiseMin, useStore } from "../lib/store";
import { DishArt, HeroSpread, dishKind, type DishKind } from "../ui/DishArt";

const FILTERS: { label: string; kinds: DishKind[] | null }[] = [
  { label: "All", kinds: null },
  { label: "North Indian", kinds: ["thali", "kebab"] },
  { label: "Biryani", kinds: ["biryani"] },
  { label: "South Indian", kinds: ["dosa"] },
  { label: "Pizza", kinds: ["pizza"] },
  { label: "Chinese & momos", kinds: ["noodles", "momos"] },
  { label: "Street food", kinds: ["chaat"] },
  { label: "Healthy", kinds: ["bowl"] },
  { label: "Café", kinds: ["coffee"] },
];

export function Home() {
  const s = useStore();
  const here = address(s);
  const [list, setList] = useState<Restaurant[] | null>(null);
  const [filter, setFilter] = useState(0);
  const [q, setQ] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api<{ restaurants: Restaurant[] }>("GET", "/api/restaurants")
      .then((r) => setList(r.restaurants))
      .catch((e) => setError(String(e.message ?? e)));
  }, []);

  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const kinds = FILTERS[filter]!.kinds;
    return (list ?? [])
      .map((r) => ({ r, m: distanceM(here, r.location), kind: dishKind(r) }))
      .filter(({ kind }) => !kinds || kinds.includes(kind))
      .filter(({ r }) => !needle || `${r.name} ${r.cuisine} ${r.area}`.toLowerCase().includes(needle))
      .sort((a, b) => Number(a.m > DELIVERY_RADIUS_M) - Number(b.m > DELIVERY_RADIUS_M) || a.m - b.m);
  }, [list, filter, q, here]);
  const nearby = shown.filter(({ m }) => m <= DELIVERY_RADIUS_M).length;

  return (
    <>
      <section className="relative overflow-hidden bg-brand text-white">
        {/* The spread bleeds off the right edge of the screen. */}
        <HeroSpread className="absolute inset-y-0 right-0 hidden h-full w-[54vw] md:block" />
        <Wrap>
          <div className="relative py-10 md:max-w-[46%] md:py-16">
            <h1 className="max-w-[15ch] text-[clamp(34px,4.6vw,54px)] font-extrabold">Hot food from Bengaluru's best kitchens</h1>
            <p className="mt-3 text-lg text-red-50">
              At {here.label.toLowerCase()} in about half an hour · {here.text}
            </p>
            <label className="mt-6 flex max-w-[480px] items-center gap-3 rounded-2xl bg-paper px-4 py-3.5 text-ink shadow-[0_6px_0_#a8160f]">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="#d7261e" strokeWidth="2.6" strokeLinecap="round" aria-hidden>
                <circle cx="11" cy="11" r="7" />
                <path d="M20 20l-4-4" />
              </svg>
              <input
                value={q}
                onChange={(e) => setQ(e.target.value)}
                placeholder="Search dosa, biryani, pizza…"
                className="w-full bg-transparent text-base outline-none placeholder:text-stone-400"
              />
            </label>
          </div>
        </Wrap>
      </section>

      <Wrap className="py-8">
        <div className="-mx-4 flex gap-2 overflow-x-auto px-4 pb-1 sm:mx-0 sm:flex-wrap sm:px-0">
          {FILTERS.map((f, i) => (
            <button
              key={f.label}
              onClick={() => setFilter(i)}
              className={`shrink-0 rounded-full border-2 px-4 py-1.5 text-sm font-medium ${
                filter === i ? "border-ink bg-ink text-white" : "border-ink/15 bg-paper text-ink hover:border-ink/40"
              }`}
            >
              {f.label}
            </button>
          ))}
        </div>

        <div className="mt-7 mb-4 flex items-baseline justify-between gap-4">
          <h2 className="text-[28px] font-extrabold">Delivering to {here.label.toLowerCase()}</h2>
          {list && <span className="text-sm text-stone-600">{nearby} restaurants nearby</span>}
        </div>

        {error && <p className="text-brand">{error}</p>}
        {list && shown.length === 0 && <p className="rounded-2xl bg-paper p-6 text-stone-600">Nothing matches — try another dish or clear the search.</p>}
        <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-4">
          {shown.map(({ r, m, kind }) => (
            <Card key={r.id} r={r} m={m} kind={kind} />
          ))}
        </div>
      </Wrap>
    </>
  );
}

function Card(props: { r: Restaurant; m: number; kind: DishKind }) {
  const { r, m } = props;
  const far = m > DELIVERY_RADIUS_M;
  return (
    <a
      href={far ? undefined : `#/r/${r.id}`}
      aria-disabled={far}
      className={`group flex flex-col overflow-hidden rounded-[20px] bg-paper ring-1 ring-ink/8 transition ${far ? "cursor-not-allowed" : "hover:-translate-y-1 hover:ring-2 hover:ring-brand"}`}
    >
      <div className="relative">
        <DishArt kind={props.kind} className={`block h-40 w-full ${far ? "opacity-40 grayscale" : ""}`} />
        <span className="absolute bottom-3 left-3 rounded-full bg-paper px-2.5 py-1 text-xs font-bold whitespace-nowrap text-ink">
          {far ? "Too far to deliver" : `${promiseMin(r, m)} min`}
        </span>
      </div>
      <div className="flex flex-1 flex-col p-4">
        <div className="flex items-start justify-between gap-2">
          <h3 className={`text-lg font-bold ${far ? "text-stone-500" : ""}`}>{r.name}</h3>
          <span className="mt-0.5 shrink-0 rounded-md bg-leaf px-1.5 py-0.5 text-xs font-bold whitespace-nowrap text-white">{r.rating.toFixed(1)} ★</span>
        </div>
        <p className="mt-0.5 text-sm text-stone-600">{r.cuisine}</p>
        <p className="mt-auto pt-3 text-sm text-stone-500">
          {r.area} · {(m / 1000).toFixed(1)} km · ₹{r.priceForTwo} for two
        </p>
      </div>
    </a>
  );
}
