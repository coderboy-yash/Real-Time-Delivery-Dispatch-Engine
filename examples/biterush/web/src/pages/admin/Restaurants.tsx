import { useCallback, useEffect, useState } from "react";
import { api, type Restaurant } from "../../lib/api";
import { AdminTitle, Card, input, type Zone } from "./common";
import { DISH_KINDS, dishKind, type DishKind } from "../../ui/DishArt";
import { DishPhoto } from "../../ui/Photo";

type AdminRestaurant = Restaurant & { open: boolean; zone: string; menu: NonNullable<Restaurant["menu"]> };

export function AdminRestaurants() {
  const [list, setList] = useState<AdminRestaurant[]>([]);
  const [zones, setZones] = useState<Zone[]>([]);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setList((await api<{ restaurants: AdminRestaurant[] }>("GET", "/api/admin/restaurants")).restaurants);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);
  useEffect(() => {
    void load();
    api<{ zones: Zone[] }>("GET", "/api/admin/zones").then((z) => setZones(z.zones));
  }, [load]);

  const act = async (method: string, path: string, body?: unknown, confirmText?: string) => {
    if (confirmText && !window.confirm(confirmText)) return;
    try {
      await api(method, path, body);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <>
      <AdminTitle title="Restaurants" sub="Your restaurant partners and their menus. Stored in BiteRush's backend — Dispatch Engine only sees a restaurant's location and name when an order is delivered from it." />
      {error && <p className="mb-3 text-sm text-red-700">{error}</p>}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[1fr_340px]">
        <Card title={`${list.length} restaurants`}>
          <table className="w-full text-left text-sm">
            <thead className="text-xs text-stone-500">
              <tr className="border-b border-stone-100">
                <th className="py-2 font-medium">Restaurant</th>
                <th className="py-2 font-medium">Zone</th>
                <th className="py-2 font-medium">Menu</th>
                <th className="py-2 font-medium">Status</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {list.map((r) => (
                <tr key={r.id} className="border-b border-stone-100">
                  <td className="py-2.5">
                    <div className="flex items-center gap-3">
                      <DishPhoto kind={dishKind(r)} alt="" className="h-11 w-14 shrink-0 rounded-xl" />
                      <div>
                        <div className="font-semibold">{r.name}</div>
                        <div className="text-xs text-stone-500">{r.cuisine}</div>
                      </div>
                    </div>
                  </td>
                  <td className="py-2.5 text-stone-600">{r.area}</td>
                  <td className="py-2.5">
                    <a href={`#/admin/restaurants/${r.id}`} className="font-medium text-brand hover:underline">
                      {r.menu.reduce((n, s) => n + s.items.length, 0)} items · edit
                    </a>
                  </td>
                  <td className="py-2.5">
                    <button
                      onClick={() => act("PATCH", `/api/admin/restaurants/${r.id}`, { open: !r.open })}
                      className={`rounded-full px-2.5 py-0.5 text-xs font-semibold ${r.open ? "bg-yellow-100 text-amber-800" : "bg-stone-100 text-stone-500"}`}
                    >
                      {r.open ? "Open" : "Closed"}
                    </button>
                  </td>
                  <td className="py-2.5 text-right">
                    <button
                      onClick={() => act("DELETE", `/api/admin/restaurants/${r.id}`, undefined, `Remove ${r.name} from BiteRush?`)}
                      className="text-xs text-stone-400 hover:text-red-700"
                    >
                      Remove
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
        <AddRestaurant zones={zones} onAdded={load} />
      </div>
    </>
  );
}

function AddRestaurant(props: { zones: Zone[]; onAdded: () => void }) {
  const [f, setF] = useState({ name: "", cuisine: "", zone: "", address: "", priceForTwo: "400", prepMin: "12", dish: "thali" });
  const [error, setError] = useState<string | null>(null);
  const set = (k: keyof typeof f) => (e: { target: { value: string } }) => setF({ ...f, [k]: e.target.value });

  const submit = async () => {
    setError(null);
    try {
      await api("POST", "/api/admin/restaurants", { ...f, priceForTwo: Number(f.priceForTwo), prepMin: Number(f.prepMin) });
      setF({ ...f, name: "", cuisine: "", address: "" });
      props.onAdded();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  return (
    <Card title="Add a restaurant" className="h-fit">
      <div className="space-y-3 text-sm">
        <label className="block font-medium">
          Name
          <input value={f.name} onChange={set("name")} placeholder="Momo Mahal" className={input} />
        </label>
        <label className="block font-medium">
          Cuisine
          <input value={f.cuisine} onChange={set("cuisine")} placeholder="Tibetan · Momos" className={input} />
        </label>
        <label className="block font-medium">
          Zone
          <select value={f.zone} onChange={set("zone")} className={input}>
            <option value="">Choose…</option>
            {props.zones.map((z) => (
              <option key={z.id} value={z.id}>
                {z.name}
              </option>
            ))}
          </select>
        </label>
        <div className="grid grid-cols-[minmax(0,1fr)_88px] items-end gap-3">
          <label className="block font-medium">
            Picture
            <select value={f.dish} onChange={set("dish")} className={input}>
              {DISH_KINDS.map((d) => (
                <option key={d.kind} value={d.kind}>
                  {d.label}
                </option>
              ))}
            </select>
          </label>
          <DishPhoto kind={f.dish as DishKind} alt="" className="h-[60px] w-[88px] rounded-xl" />
        </div>
        <label className="block font-medium">
          Address
          <input value={f.address} onChange={set("address")} placeholder="Shop 4, 5th Cross" className={input} />
        </label>
        <div className="grid grid-cols-2 gap-3">
          <label className="block font-medium">
            ₹ for two
            <input value={f.priceForTwo} onChange={set("priceForTwo")} inputMode="numeric" className={input} />
          </label>
          <label className="block font-medium">
            Prep (min)
            <input value={f.prepMin} onChange={set("prepMin")} inputMode="numeric" className={input} />
          </label>
        </div>
        <button
          disabled={!f.name.trim() || !f.cuisine.trim() || !f.zone}
          onClick={submit}
          className="w-full rounded-xl bg-brand py-2.5 font-bold text-white enabled:hover:bg-brand-dark disabled:opacity-40"
        >
          Add restaurant
        </button>
        {error && <p className="text-red-700">{error}</p>}
        <p className="text-xs text-stone-500">Then add dishes to its menu — it appears to customers right away.</p>
      </div>
    </Card>
  );
}
