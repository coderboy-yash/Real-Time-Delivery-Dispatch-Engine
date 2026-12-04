import { useCallback, useEffect, useState } from "react";
import { api } from "../../lib/api";
import { AdminTitle, Card, DriverStatus, input, type Driver, type Zone } from "./common";

const VEHICLES = ["scooter", "bike", "bicycle", "car"] as const;

export function AdminDrivers() {
  const [drivers, setDrivers] = useState<Driver[]>([]);
  const [zones, setZones] = useState<Zone[]>([]);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      setDrivers((await api<{ drivers: Driver[] }>("GET", "/api/admin/drivers")).drivers);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  }, []);
  useEffect(() => {
    void load();
    api<{ zones: Zone[] }>("GET", "/api/admin/zones").then((z) => setZones(z.zones));
    const t = window.setInterval(load, 3000);
    return () => window.clearInterval(t);
  }, [load]);

  const act = async (method: string, path: string, body?: unknown, confirmText?: string) => {
    if (confirmText && !window.confirm(confirmText)) return;
    setError(null);
    try {
      await api(method, path, body);
      await load();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const zoneName = (id: string) => zones.find((z) => z.id === id)?.name ?? id;
  const onShift = drivers.filter((d) => d.onShift);
  const count = (s: string) => onShift.filter((d) => d.status === s).length;

  return (
    <>
      <AdminTitle
        title="Delivery partners"
        sub="Your drivers live here, in ForkFleet. When one starts a shift, ForkFleet's backend gets them a login token from Dispatch Engine (name and vehicle inside) and their app goes online — in this demo the simulator plays their phones."
      />
      <div className="mb-5 grid grid-cols-4 gap-4">
        {[
          ["On shift", onShift.length],
          ["Available", count("available")],
          ["On delivery", count("on_job") + count("offered")],
          ["Total drivers", drivers.length],
        ].map(([k, v]) => (
          <div key={k} className="rounded-2xl border border-stone-200 bg-white px-4 py-3">
            <div className="text-xs font-medium text-stone-500">{k}</div>
            <div className="text-2xl font-extrabold">{v}</div>
          </div>
        ))}
      </div>
      {error && <p className="mb-3 text-sm text-red-700">{error}</p>}
      <div className="grid grid-cols-1 gap-6 lg:grid-cols-[1fr_320px]">
        <Card title="Drivers">
          <table className="w-full text-left text-sm">
            <thead className="text-xs text-stone-500">
              <tr className="border-b border-stone-100">
                <th className="py-2 font-medium">Driver</th>
                <th className="py-2 font-medium">Vehicle</th>
                <th className="py-2 font-medium">Zone</th>
                <th className="py-2 font-medium">Now</th>
                <th className="py-2 font-medium">Shift</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {drivers.map((d) => (
                <tr key={d.id} className="border-b border-stone-100">
                  <td className="py-2.5">
                    <div className="font-semibold">{d.name}</div>
                    <div className="text-xs text-stone-500">
                      {d.id} · {d.phone || "no phone"}
                    </div>
                  </td>
                  <td className="py-2.5 capitalize text-stone-600">{d.vehicle}</td>
                  <td className="py-2.5 text-stone-600">{zoneName(d.zone)}</td>
                  <td className="py-2.5">
                    <DriverStatus status={d.status} onShift={d.onShift} />
                  </td>
                  <td className="py-2.5">
                    <button
                      onClick={() => act("POST", `/api/admin/drivers/${d.id}/shift`, { onShift: !d.onShift })}
                      className={`rounded-lg px-3 py-1 text-xs font-bold ${d.onShift ? "border border-stone-300 text-stone-700 hover:bg-stone-50" : "bg-brand text-white hover:bg-brand-dark"}`}
                    >
                      {d.onShift ? "End shift" : "Start shift"}
                    </button>
                  </td>
                  <td className="py-2.5 text-right">
                    {!d.onShift && (
                      <button onClick={() => act("DELETE", `/api/admin/drivers/${d.id}`, undefined, `Remove ${d.name}?`)} className="text-xs text-stone-400 hover:text-red-700">
                        Remove
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </Card>
        <AddDriver zones={zones} onAdded={load} />
      </div>
    </>
  );
}

function AddDriver(props: { zones: Zone[]; onAdded: () => void }) {
  const [f, setF] = useState({ name: "", phone: "", vehicle: "scooter", zone: "", onShift: true });
  const [error, setError] = useState<string | null>(null);
  const submit = async () => {
    setError(null);
    try {
      await api("POST", "/api/admin/drivers", f);
      setF({ ...f, name: "", phone: "" });
      props.onAdded();
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };
  return (
    <Card title="Add a delivery partner" className="h-fit">
      <div className="space-y-3 text-sm">
        <label className="block font-medium">
          Name
          <input value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} placeholder="Ravi Kumar" className={input} />
        </label>
        <label className="block font-medium">
          Phone
          <input value={f.phone} onChange={(e) => setF({ ...f, phone: e.target.value })} placeholder="+91 98450 00000" className={input} />
        </label>
        <div className="grid grid-cols-2 gap-3">
          <label className="block font-medium">
            Vehicle
            <select value={f.vehicle} onChange={(e) => setF({ ...f, vehicle: e.target.value })} className={`${input} capitalize`}>
              {VEHICLES.map((v) => (
                <option key={v}>{v}</option>
              ))}
            </select>
          </label>
          <label className="block font-medium">
            Zone
            <select value={f.zone} onChange={(e) => setF({ ...f, zone: e.target.value })} className={input}>
              <option value="">Choose…</option>
              {props.zones.map((z) => (
                <option key={z.id} value={z.id}>
                  {z.name}
                </option>
              ))}
            </select>
          </label>
        </div>
        <label className="flex items-center gap-2 font-medium">
          <input type="checkbox" checked={f.onShift} onChange={(e) => setF({ ...f, onShift: e.target.checked })} className="accent-teal-700" />
          Start shift now
        </label>
        <button
          disabled={!f.name.trim() || !f.zone}
          onClick={submit}
          className="w-full rounded-xl bg-brand py-2.5 font-bold text-white enabled:hover:bg-brand-dark disabled:opacity-40"
        >
          Add partner
        </button>
        {error && <p className="text-red-700">{error}</p>}
        <p className="text-xs text-stone-500">The phone number stays with ForkFleet; Dispatch Engine only gets the name and vehicle, inside the driver's token.</p>
      </div>
    </Card>
  );
}
