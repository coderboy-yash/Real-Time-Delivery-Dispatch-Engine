import { useCallback, useEffect, useState } from "react";
import { api, rupees, type Restaurant } from "../../lib/api";
import { VegMark } from "../../ui/Art";
import { Card, input } from "./common";
import { dishKind } from "../../ui/DishArt";
import { DishPhoto } from "../../ui/Photo";

type AdminRestaurant = Restaurant & { open: boolean; menu: NonNullable<Restaurant["menu"]> };

export function AdminMenu(props: { id: string }) {
  const [r, setR] = useState<AdminRestaurant | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [f, setF] = useState({ section: "", name: "", price: "", veg: true, desc: "" });

  const load = useCallback(async () => {
    const all = await api<{ restaurants: AdminRestaurant[] }>("GET", "/api/admin/restaurants");
    setR(all.restaurants.find((x) => x.id === props.id) ?? null);
  }, [props.id]);
  useEffect(() => {
    void load();
  }, [load]);

  const add = async () => {
    setError(null);
    try {
      await api("POST", `/api/admin/restaurants/${props.id}/items`, { ...f, price: Number(f.price) });
      setF({ ...f, name: "", price: "", desc: "" });
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };
  const remove = async (itemId: string) => {
    await api("DELETE", `/api/admin/restaurants/${props.id}/items/${itemId}`);
    await load();
  };

  if (!r) return <p className="text-stone-500">Loading…</p>;
  const set = (k: "section" | "name" | "price" | "desc") => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });

  return (
    <>
      <a href="#/admin/restaurants" className="text-sm text-stone-500 hover:text-ink">
        ← Restaurants
      </a>
      <div className="mt-2 mb-6 flex items-center gap-4">
        <DishPhoto kind={dishKind(r)} alt="" className="h-16 w-24 shrink-0 rounded-2xl" />
        <div>
          <h1 className="text-[32px] font-extrabold">{r.name}</h1>
          <p className="text-stone-600">Menu · {r.cuisine} · {r.area}</p>
        </div>
      </div>
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[1fr_340px]">
        <div className="space-y-4">
          {r.menu.length === 0 && <Card>No dishes yet — add the first one.</Card>}
          {r.menu.map((s) => (
            <Card key={s.section} title={s.section}>
              <ul className="divide-y divide-stone-100 text-sm">
                {s.items.map((i) => (
                  <li key={i.id} className="flex items-center gap-3 py-2">
                    <VegMark veg={i.veg} />
                    <div className="flex-1">
                      <div className="font-medium">{i.name}</div>
                      {i.desc && <div className="text-xs text-stone-500">{i.desc}</div>}
                    </div>
                    <span className="font-medium">{rupees(i.price)}</span>
                    <button onClick={() => remove(i.id)} className="text-xs text-stone-400 hover:text-red-700">
                      Remove
                    </button>
                  </li>
                ))}
              </ul>
            </Card>
          ))}
        </div>
        <Card title="Add a dish" className="h-fit">
          <div className="space-y-3 text-sm">
            <label className="block font-medium">
              Section
              <input value={f.section} onChange={set("section")} list="sections" placeholder="Starters" className={input} />
              <datalist id="sections">
                {r.menu.map((s) => (
                  <option key={s.section} value={s.section} />
                ))}
              </datalist>
            </label>
            <label className="block font-medium">
              Dish
              <input value={f.name} onChange={set("name")} placeholder="Steamed veg momos (8)" className={input} />
            </label>
            <div className="grid grid-cols-2 gap-3">
              <label className="block font-medium">
                Price (₹)
                <input value={f.price} onChange={set("price")} inputMode="numeric" className={input} />
              </label>
              <label className="mt-6 flex items-center gap-2 font-medium">
                <input type="checkbox" checked={f.veg} onChange={(e) => setF({ ...f, veg: e.target.checked })} className="accent-green-700" />
                Vegetarian
              </label>
            </div>
            <label className="block font-medium">
              Description
              <input value={f.desc} onChange={set("desc")} className={input} />
            </label>
            <button
              disabled={!f.section.trim() || !f.name.trim() || !f.price}
              onClick={add}
              className="w-full rounded-xl bg-brand py-2.5 font-bold text-white enabled:hover:bg-brand-dark disabled:opacity-40"
            >
              Add dish
            </button>
            {error && <p className="text-red-700">{error}</p>}
          </div>
        </Card>
      </div>
    </>
  );
}
