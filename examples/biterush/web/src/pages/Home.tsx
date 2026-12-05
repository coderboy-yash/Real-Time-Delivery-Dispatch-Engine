import { useEffect, useMemo, useState } from "react";
import { api, type Restaurant } from "../lib/api";
import { DELIVERY_RADIUS_M, address, distanceM, promiseMin, useStore } from "../lib/store";
import { Art } from "../ui/Art";

const FILTERS = ["All", "Indian", "Italian", "Chinese", "Healthy", "Café", "Street food"];

export function Home() {
  const s = useStore();
  const here = address(s);
  const [list, setList] = useState<Restaurant[]>([]);
  const [filter, setFilter] = useState("All");
  const [q, setQ] = useState("");
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api<{ restaurants: Restaurant[] }>("GET", "/api/restaurants")
      .then((r) => setList(r.restaurants))
      .catch((e) => setError(String(e.message ?? e)));
  }, []);

  const shown = useMemo(() => {
    const needle = q.trim().toLowerCase();
    return list
      .map((r) => ({ r, m: distanceM(here, r.location) }))
      .filter(({ r }) => filter === "All" || r.cuisine.toLowerCase().includes(filter.toLowerCase()) || (filter === "Indian" && /indian|biryani/i.test(r.cuisine)))
      .filter(({ r }) => !needle || `${r.name} ${r.cuisine} ${r.area}`.toLowerCase().includes(needle))
      .sort((a, b) => Number(a.m > DELIVERY_RADIUS_M) - Number(b.m > DELIVERY_RADIUS_M) || a.m - b.m);
  }, [list, filter, q, here]);

  return (
    <>
      <section className="mb-7 overflow-hidden rounded-3xl bg-brand px-8 py-9 text-white">
        <div className="max-w-xl">
          <h1 className="text-3xl leading-tight font-extrabold">
            Hungry? <span className="text-sun">Bengaluru's favourite kitchens</span>, at your door — in a rush.
          </h1>
          <p className="mt-2 text-red-50">
            Delivering to <b>{here.label}</b> · {here.text}
          </p>
          <input
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder="Search for dosa, biryani, pizza…"
            className="mt-5 w-full rounded-xl bg-white px-4 py-3 text-ink outline-none placeholder:text-stone-400"
          />
        </div>
      </section>

      <div className="mb-5 flex flex-wrap gap-2">
        {FILTERS.map((f) => (
          <button
            key={f}
            onClick={() => setFilter(f)}
            className={`rounded-full border px-4 py-1.5 text-sm font-medium ${
              filter === f ? "border-ink bg-ink text-white" : "border-stone-300 bg-white text-stone-700 hover:border-stone-400"
            }`}
          >
            {f}
          </button>
        ))}
      </div>

      {error && <p className="text-sm text-red-700">{error}</p>}
      <h2 className="mb-3 text-xl font-bold">Restaurants near {here.label.toLowerCase()}</h2>
      <div className="grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-4">
        {shown.map(({ r, m }) => {
          const far = m > DELIVERY_RADIUS_M;
          return (
            <a
              key={r.id}
              href={far ? undefined : `#/r/${r.id}`}
              className={`group overflow-hidden rounded-2xl border border-amber-200 bg-white transition ${far ? "opacity-50" : "hover:-translate-y-0.5 hover:shadow-lg"}`}
            >
              <Art r={r} className="h-36" />
              <div className="p-3.5">
                <div className="flex items-center justify-between gap-2">
                  <h3 className="truncate font-bold">{r.name}</h3>
                  <span className="shrink-0 rounded-md bg-green-700 px-1.5 py-0.5 text-xs font-bold text-white">★ {r.rating}</span>
                </div>
                <p className="truncate text-sm text-stone-500">{r.cuisine}</p>
                <p className="mt-1.5 text-sm font-medium text-stone-700">
                  {far ? "Too far to deliver" : `${promiseMin(r, m)} min · ${(m / 1000).toFixed(1)} km`}
                </p>
                <p className="text-xs text-stone-400">
                  {r.area} · ₹{r.priceForTwo} for two
                </p>
              </div>
            </a>
          );
        })}
      </div>
    </>
  );
}
